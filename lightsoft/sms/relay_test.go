package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testSecret  = "whsec_test"
	testHookURL = "https://sms.example.com/sms/webhook"
	testToken   = "mul_test_token"
	testWS      = "ws-1"
	testProject = "proj-1"
	testAgent   = "agent-1"
	ourNumber   = "07012345678"
)

// fakeMultica is the part of the Multica API the relay uses.
type fakeMultica struct {
	t        *testing.T
	mu       sync.Mutex
	issues   map[string]map[string]any
	comments []comment
	seq      int
	clock    time.Time
}

func newFakeMultica(t *testing.T) (*fakeMultica, *httptest.Server) {
	f := &fakeMultica{t: t, issues: map[string]map[string]any{}, clock: time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeMultica) tick() string {
	f.clock = f.clock.Add(time.Second)
	return f.clock.Format(time.RFC3339)
}

func (f *fakeMultica) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("X-Workspace-ID") != testWS {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/issues":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.seq++
		id := fmt.Sprintf("issue-%d", f.seq)
		body["identifier"] = fmt.Sprintf("SMS-%d", f.seq)
		f.issues[id] = body
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "identifier": body["identifier"]})
	case len(parts) == 4 && parts[3] == "comments" && r.Method == http.MethodPost:
		if _, ok := f.issues[parts[2]]; !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.seq++
		c := comment{ID: fmt.Sprintf("c-%d", f.seq), IssueID: parts[2], AuthorType: "member", AuthorID: "relay-user",
			Content: body["content"].(string), Type: "comment", CreatedAt: f.tick()}
		f.comments = append(f.comments, c)
		_ = json.NewEncoder(w).Encode(c)
	case len(parts) == 4 && parts[3] == "comments" && r.Method == http.MethodGet:
		if _, ok := f.issues[parts[2]]; !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var since time.Time
		if s := r.URL.Query().Get("since"); s != "" {
			since, _ = time.Parse(time.RFC3339Nano, s)
		}
		out := []comment{}
		for _, c := range f.comments {
			ct, _ := time.Parse(time.RFC3339, c.CreatedAt)
			if c.IssueID == parts[2] && ct.After(since) {
				out = append(out, c)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
	}
}

// addComment simulates someone else commenting (the agent, a person).
func (f *fakeMultica) addComment(issueID, authorType, authorID, typ, parentID, content string) comment {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	c := comment{ID: fmt.Sprintf("c-%d", f.seq), IssueID: issueID, AuthorType: authorType, AuthorID: authorID,
		Content: content, Type: typ, CreatedAt: f.tick()}
	if parentID != "" {
		p := parentID
		c.ParentID = &p
	}
	f.comments = append(f.comments, c)
	return c
}

func (f *fakeMultica) commentsOn(issueID, authorType string) []comment {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []comment
	for _, c := range f.comments {
		if c.IssueID == issueID && c.AuthorType == authorType {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeMultica) issueIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for i := 1; i <= f.seq; i++ {
		if _, ok := f.issues[fmt.Sprintf("issue-%d", i)]; ok {
			out = append(out, fmt.Sprintf("issue-%d", i))
		}
	}
	return out
}

type sentMsg struct{ to, body, key string }

type fakeSender struct {
	mu   sync.Mutex
	sent []sentMsg
	err  error
}

func (f *fakeSender) Send(_ context.Context, to, body, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, sentMsg{to, body, key})
	return "MG" + key, nil
}

func (f *fakeSender) all() []sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentMsg(nil), f.sent...)
}

type harness struct {
	t      *testing.T
	relay  *Relay
	api    *fakeMultica
	sender *fakeSender
	srv    http.Handler
	now    time.Time
	seq    int
}

func newHarness(t *testing.T, mutate func(*Config)) *harness {
	t.Helper()
	api, apiSrv := newFakeMultica(t)
	dir := t.TempDir()
	cfg := Config{
		Addr: "127.0.0.1:0", DataDir: dir, DBPath: filepath.Join(dir, "sms.db"),
		APIURL: apiSrv.URL, Token: testToken, WorkspaceID: testWS, ProjectID: testProject, AgentID: testAgent,
		Provider: "log", WebhookURL: testHookURL, WebhookSecrets: []string{testSecret}, FromNumber: ourNumber,
		DailyPerSender: 20, DailyTotal: 200, DailySendCap: 300, MaxInboundRune: 1000, MaxReplyRunes: 500,
		ReplyTimeout: 20 * time.Minute, PollInterval: time.Second, MaxMessageAge: 48 * time.Hour,
		IntroText: defaultIntro, TimeoutText: defaultTimeout, IssueTitle: "문자 대화 %s",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	st, err := openStore(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	snd := &fakeSender{}
	h := &harness{t: t, api: api, sender: snd, now: time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)}
	h.relay = newRelay(cfg, st, newMulticaClient(cfg.APIURL, cfg.Token, cfg.WorkspaceID), snd, Pepper("test-pepper-0123456789"))
	h.relay.now = func() time.Time { return h.now }
	h.srv = h.relay.routes()
	return h
}

// text delivers one signed webhook and returns the HTTP status.
func (h *harness) text(from, body string, edit func(url.Values)) int {
	h.t.Helper()
	h.seq++
	form := url.Values{
		"MessageId": {fmt.Sprintf("MG%04d", h.seq)}, "AccountId": {"ACx"}, "From": {from}, "To": {"+827012345678"},
		"Direction": {"inbound"}, "Type": {"sms"}, "Subject": {""}, "Body": {body}, "Status": {"received"},
		"NumMedia": {"0"}, "Timestamp": {h.now.Format("2006-01-02T15:04:05.000Z")},
	}
	if edit != nil {
		edit(form)
	}
	return h.post(form, signWebhook(testSecret, testHookURL, form), nil)
}

func (h *harness) post(form url.Values, sig string, headers map[string]string) int {
	req := httptest.NewRequest(http.MethodPost, "/sms/webhook", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if sig != "" {
		req.Header.Set("X-Signature", sig)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	return rec.Code
}

func (h *harness) drain() { h.relay.drainQueue(context.Background()) }
func (h *harness) poll()  { h.relay.pollReplies(context.Background()) }

// agentReplies answers the newest relay comment on the issue as the agent.
func (h *harness) agentReplies(issueID, content string) comment {
	h.t.Helper()
	ins := h.api.commentsOn(issueID, "member")
	if len(ins) == 0 {
		h.t.Fatalf("no inbound comment on %s", issueID)
	}
	return h.api.addComment(issueID, "agent", testAgent, "comment", ins[len(ins)-1].ID, content)
}

func TestSignatureMatchesProviderReference(t *testing.T) {
	// Expected value computed with the provider's documented Python sample:
	// data = url + "".join(f"{k}{v}" for k, v in sorted(params)); base64(HMAC-SHA256).
	form := url.Values{
		"MessageId": {"MGabc123"}, "AccountId": {"ACxxx"}, "From": {"+821011112222"}, "To": {"+827012345678"},
		"Direction": {"inbound"}, "Type": {"sms"}, "Subject": {""}, "Body": {"안녕하세요 & 반가워요"},
		"Status": {"received"}, "NumMedia": {"0"}, "Timestamp": {"2026-04-23T09:12:44.123Z"},
	}
	const want = "M+R+0mypwYy5IJjNkgL1k/MVoVmCnXK1RkKeYtSAGrc="
	if got := signWebhook(testSecret, testHookURL, form); got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
	if !verifyWebhook([]string{"old", testSecret}, testHookURL, form, want) {
		t.Fatal("rotation: second secret should verify")
	}
	if verifyWebhook([]string{testSecret}, "https://other.example.com/sms/webhook", form, want) {
		t.Fatal("signature must bind the webhook URL")
	}
	form.Set("Body", "changed")
	if verifyWebhook([]string{testSecret}, testHookURL, form, want) {
		t.Fatal("signature must bind the body")
	}
}

func TestRejectsMissingOrBadSignature(t *testing.T) {
	h := newHarness(t, nil)
	form := url.Values{"MessageId": {"MG1"}, "From": {"+821011112222"}, "Body": {"hi"}, "Status": {"received"},
		"Timestamp": {h.now.Format(time.RFC3339)}}
	if code := h.post(form, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("no signature: %d", code)
	}
	if code := h.post(form, signWebhook("wrong", testHookURL, form), nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d", code)
	}
	h.drain()
	if n := len(h.api.issueIDs()); n != 0 {
		t.Fatalf("rejected webhooks created %d issues", n)
	}
}

func TestConversationFlow(t *testing.T) {
	h := newHarness(t, nil)

	// First message from a new number: a backlog issue assigned to the agent,
	// then the message as a comment.
	if code := h.text("+821011112222", "내일 서울 날씨 어때?", nil); code != http.StatusNoContent {
		t.Fatalf("webhook: %d", code)
	}
	h.drain()
	ids := h.api.issueIDs()
	if len(ids) != 1 {
		t.Fatalf("issues = %v", ids)
	}
	iss := h.api.issues[ids[0]]
	if iss["status"] != "backlog" || iss["assignee_type"] != "agent" || iss["assignee_id"] != testAgent || iss["project_id"] != testProject {
		t.Fatalf("issue fields: %v", iss)
	}
	if title := iss["title"].(string); title != "문자 대화 010-****-2222" {
		t.Fatalf("title = %q", title)
	}
	for _, v := range []any{iss["title"], iss["description"]} {
		if strings.Contains(v.(string), "1111") || strings.Contains(v.(string), "01011112222") {
			t.Fatalf("full number leaked into the issue: %v", v)
		}
	}
	in := h.api.commentsOn(ids[0], "member")
	if len(in) != 1 || !strings.Contains(in[0].Content, "내일 서울 날씨 어때?") {
		t.Fatalf("inbound comments: %+v", in)
	}

	// Nothing is sent before the agent answers.
	h.poll()
	if n := len(h.sender.all()); n != 0 {
		t.Fatalf("sent %d before any reply", n)
	}

	// The agent's reply goes out with the one-time intro.
	h.agentReplies(ids[0], "**맑고** 최고 5도예요.")
	h.poll()
	sent := h.sender.all()
	if len(sent) != 1 || sent[0].to != "01011112222" {
		t.Fatalf("sent = %+v", sent)
	}
	if !strings.HasPrefix(sent[0].body, defaultIntro) || !strings.HasSuffix(sent[0].body, "맑고 최고 5도예요.") {
		t.Fatalf("first reply body = %q", sent[0].body)
	}
	h.poll()
	if n := len(h.sender.all()); n != 1 {
		t.Fatalf("reply sent twice: %d", n)
	}
	// Answered: the number is no longer stored.
	snd, _, _ := h.relay.store.Sender(context.Background(), h.relay.pepper.hash("01011112222"))
	if snd.Phone != "" || !snd.AwaitingSince.IsZero() || !snd.IntroSent {
		t.Fatalf("sender after reply: %+v", snd)
	}

	// Second message from the same number: same issue, no intro.
	h.now = h.now.Add(time.Minute)
	h.text("010-1111-2222", "그럼 모레는?", nil)
	h.drain()
	if ids2 := h.api.issueIDs(); len(ids2) != 1 {
		t.Fatalf("second message opened a new issue: %v", ids2)
	}
	h.agentReplies(ids[0], "모레는 흐려요.")
	h.poll()
	sent = h.sender.all()
	if len(sent) != 2 || sent[1].body != "모레는 흐려요." {
		t.Fatalf("second reply = %+v", sent)
	}

	// A different number gets its own conversation.
	h.text("+821033334444", "안녕", nil)
	h.drain()
	if ids3 := h.api.issueIDs(); len(ids3) != 2 {
		t.Fatalf("other sender did not get its own issue: %v", ids3)
	}
}

func TestDuplicateDeliveryIsPostedOnce(t *testing.T) {
	h := newHarness(t, nil)
	same := func(f url.Values) { f.Set("MessageId", "MGsame") }
	h.text("+821011112222", "hello", same)
	h.text("+821011112222", "hello", same)
	h.drain()
	ids := h.api.issueIDs()
	if len(ids) != 1 || len(h.api.commentsOn(ids[0], "member")) != 1 {
		t.Fatalf("duplicate delivery posted twice")
	}
}

func TestIgnoredWebhooks(t *testing.T) {
	h := newHarness(t, nil)
	cases := map[string]func(url.Values){
		"old timestamp":   func(f url.Values) { f.Set("Timestamp", h.now.Add(-72*time.Hour).Format(time.RFC3339)) },
		"other number":    func(f url.Values) { f.Set("To", "+827099999999") },
		"delivery report": func(f url.Values) { f.Set("Status", "sent") },
		"foreign sender":  func(f url.Values) { f.Set("From", "+14155550100") },
	}
	for name, edit := range cases {
		if code := h.text("+821011112222", "hi", edit); code != http.StatusNoContent {
			t.Fatalf("%s: %d", name, code)
		}
	}
	h.drain()
	if n := len(h.api.issueIDs()); n != 0 {
		t.Fatalf("ignored webhooks created %d issues", n)
	}
}

func TestStopStartAndBlock(t *testing.T) {
	h := newHarness(t, nil)
	h.text("+821011112222", "질문 있어요", nil)
	h.drain()
	h.text("+821011112222", "중지", nil)
	h.drain()
	ids := h.api.issueIDs()
	// The stop word is not posted, and the pending reply is not sent.
	if got := len(h.api.commentsOn(ids[0], "member")); got != 1 {
		t.Fatalf("stop word was posted: %d inbound comments", got)
	}
	h.agentReplies(ids[0], "답변입니다")
	h.poll()
	if n := len(h.sender.all()); n != 0 {
		t.Fatalf("replied after opt-out: %d", n)
	}
	h.text("+821011112222", "아직 있나요?", nil)
	h.drain()
	if got := len(h.api.commentsOn(ids[0], "member")); got != 1 {
		t.Fatalf("opted-out sender was forwarded")
	}
	// "시작" opts back in and is answered like any message.
	h.text("+821011112222", "시작", nil)
	h.drain()
	if got := len(h.api.commentsOn(ids[0], "member")); got != 2 {
		t.Fatalf("start was not forwarded: %d", got)
	}

	// Blocked numbers are ignored entirely.
	ctx := context.Background()
	if err := h.relay.store.SetBlocked(ctx, h.relay.pepper.hash("01055556666"), maskPhone("01055556666"), true, h.now); err != nil {
		t.Fatal(err)
	}
	h.text("+821055556666", "스팸", nil)
	h.drain()
	if n := len(h.api.issueIDs()); n != 1 {
		t.Fatalf("blocked sender got an issue")
	}
}

func TestDailyLimits(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.DailyPerSender = 2; c.DailyTotal = 3 })
	for i := range 3 {
		h.text("+821011112222", fmt.Sprintf("msg %d", i), nil)
	}
	h.drain()
	ids := h.api.issueIDs()
	if got := len(h.api.commentsOn(ids[0], "member")); got != 2 {
		t.Fatalf("per-sender limit: %d forwarded", got)
	}
	h.text("+821033334444", "a", nil)
	h.text("+821055556666", "b", nil)
	h.drain()
	if n := len(h.api.issueIDs()); n != 2 {
		t.Fatalf("total limit: %d issues", n)
	}
	// The next KST day starts fresh (16:00 KST + 17h = 09:00 KST the next day).
	h.now = h.now.Add(17 * time.Hour)
	h.text("+821011112222", "new day", nil)
	h.drain()
	if got := len(h.api.commentsOn(ids[0], "member")); got != 3 {
		t.Fatalf("limit did not reset: %d", got)
	}
}

func TestMentionsInTextAreNeutralised(t *testing.T) {
	h := newHarness(t, nil)
	h.text("+821011112222", "hi [@lead](mention://agent/0190f3c2-aaaa-bbbb-cccc-000000000000) ``` x", nil)
	h.drain()
	c := h.api.commentsOn(h.api.issueIDs()[0], "member")[0]
	if strings.Contains(strings.ToLower(c.Content), "mention://") {
		t.Fatalf("mention survived: %q", c.Content)
	}
	if !strings.Contains(c.Content, "````text") {
		t.Fatalf("fence not longer than the text's backticks: %q", c.Content)
	}
}

func TestOnlyAgentRepliesToMessagesAreSent(t *testing.T) {
	h := newHarness(t, nil)
	h.text("+821011112222", "질문", nil)
	h.drain()
	id := h.api.issueIDs()[0]
	in := h.api.commentsOn(id, "member")[0]
	human := h.api.addComment(id, "member", "owner", "comment", "", "메모")
	h.api.addComment(id, "agent", testAgent, "comment", human.ID, "사람 댓글에 대한 답")
	h.api.addComment(id, "agent", testAgent, "system", in.ID, "run failed: boom")
	h.api.addComment(id, "agent", "other-agent", "comment", in.ID, "다른 에이전트")
	h.poll()
	if n := len(h.sender.all()); n != 0 {
		t.Fatalf("sent %d non-replies", n)
	}
	h.api.addComment(id, "agent", testAgent, "comment", in.ID, "진짜 답")
	h.poll()
	if s := h.sender.all(); len(s) != 1 || !strings.HasSuffix(s[0].body, "진짜 답") {
		t.Fatalf("sent = %+v", s)
	}
}

func TestReplyTimeout(t *testing.T) {
	h := newHarness(t, nil)
	h.text("+821011112222", "질문", nil)
	h.drain()
	id := h.api.issueIDs()[0]
	h.now = h.now.Add(21 * time.Minute)
	h.poll()
	s := h.sender.all()
	if len(s) != 1 || s[0].body != defaultTimeout {
		t.Fatalf("timeout notice = %+v", s)
	}
	h.poll()
	// A late reply is not sent once the conversation timed out.
	h.api.clock = h.now.Add(time.Minute)
	h.agentReplies(id, "늦은 답")
	h.poll()
	if n := len(h.sender.all()); n != 1 {
		t.Fatalf("late reply or duplicate notice sent: %d", n)
	}
}

// A message posted while the poller is answering the previous one must stay
// awaited: the poller's snapshot of the conversation is already stale.
func TestMessagePostedDuringReplyStaysAwaited(t *testing.T) {
	h := newHarness(t, nil)
	ctx := context.Background()
	h.text("+821011112222", "첫 질문", nil)
	h.drain()
	id := h.api.issueIDs()[0]
	h.agentReplies(id, "첫 답")
	stale, err := h.relay.store.AwaitingSenders(ctx)
	if err != nil || len(stale) != 1 {
		t.Fatalf("awaiting: %v %v", stale, err)
	}
	h.text("+821011112222", "두 번째 질문", nil)
	h.drain()
	h.relay.pollSender(ctx, stale[0])
	if n := len(h.sender.all()); n != 1 {
		t.Fatalf("first reply not sent: %d", n)
	}
	h.agentReplies(id, "두 번째 답")
	h.poll()
	s := h.sender.all()
	if len(s) != 2 || s[1].body != "두 번째 답" {
		t.Fatalf("second reply lost: %+v", s)
	}
}

func TestDeletedIssueStartsNewConversation(t *testing.T) {
	h := newHarness(t, nil)
	h.text("+821011112222", "1", nil)
	h.drain()
	first := h.api.issueIDs()[0]
	h.agentReplies(first, "ok")
	h.poll()
	h.api.mu.Lock()
	delete(h.api.issues, first)
	h.api.mu.Unlock()
	h.text("+821011112222", "2", nil)
	h.drain()
	ids := h.api.issueIDs()
	if len(ids) != 1 || ids[0] == first || len(h.api.commentsOn(ids[0], "member")) != 1 {
		t.Fatalf("no new conversation after delete: %v", ids)
	}
}

func TestMulticaOutageIsRetried(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.APIURL = "http://127.0.0.1:1" })
	h.text("+821011112222", "질문", nil)
	h.drain()
	q, ok, err := h.relay.store.NextQueued(context.Background(), h.now.Add(time.Hour))
	if err != nil || !ok || q.Attempts != 1 {
		t.Fatalf("message not kept for retry: %+v %v %v", q, ok, err)
	}
}

func TestIPAllowList(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.AllowedIPs = append(c.AllowedIPs, netip.MustParsePrefix("34.64.147.48/32"))
	})
	form := url.Values{"MessageId": {"MG1"}, "From": {"+821011112222"}, "To": {"+827012345678"}, "Body": {"hi"},
		"Status": {"received"}, "Timestamp": {h.now.Format(time.RFC3339)}}
	sig := signWebhook(testSecret, testHookURL, form)
	if code := h.post(form, sig, map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}); code != http.StatusForbidden {
		t.Fatalf("foreign source: %d", code)
	}
	if code := h.post(form, sig, map[string]string{"Cf-Connecting-Ip": "34.64.147.48"}); code != http.StatusNoContent {
		t.Fatalf("provider source: %d", code)
	}
}

func TestPlainReply(t *testing.T) {
	got := plainReply("## 제목\n\n**굵게** [링크](https://example.com) `code`\n- 항목\n\n\n\n끝", 500)
	want := "제목\n\n굵게 링크 code\n- 항목\n\n끝"
	if got != want {
		t.Fatalf("plainReply = %q, want %q", got, want)
	}
	long := strings.Repeat("가", 30)
	if got := plainReply(long, 20); len([]rune(got)) != 20 || !strings.HasSuffix(got, "…") {
		t.Fatalf("truncate = %q", got)
	}
}

func TestPhoneHelpers(t *testing.T) {
	for in, want := range map[string]string{"+821011112222": "01011112222", "010-1111-2222": "01011112222", "+82 2-123-4567": "021234567"} {
		got, err := normalizePhone(in)
		if err != nil || got != want {
			t.Fatalf("normalizePhone(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := normalizePhone("+14155550100"); err == nil {
		t.Fatal("foreign number accepted")
	}
	if got := maskPhone("01011112222"); got != "010-****-2222" {
		t.Fatalf("mask = %q", got)
	}
	if got := maskPhone("021234567"); got != "02-****-4567" {
		t.Fatalf("mask = %q", got)
	}
	for in, want := range map[string]string{"중지": "stop", " STOP! ": "stop", "시작": "start", "중지해 주세요": ""} {
		if got := keyword(in); got != want {
			t.Fatalf("keyword(%q) = %q", in, got)
		}
	}
}

func TestKoreaAITelClient(t *testing.T) {
	var got struct {
		path, auth string
		body       map[string]string
	}
	status := http.StatusCreated
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got.body)
		w.WriteHeader(status)
		if status == http.StatusCreated {
			_, _ = w.Write([]byte(`{"messageId":"MG123","status":"queued"}`))
		} else {
			_, _ = w.Write([]byte(`{"error":"x","code":"invalid_phone"}`))
		}
	}))
	defer srv.Close()
	k := newKoreaAITel(srv.URL, "AC1", "sk_test", ourNumber)
	id, err := k.Send(context.Background(), "01011112222", "안녕", "lightica-sms-reply:c-1")
	if err != nil || id != "MG123" {
		t.Fatalf("send: %q %v", id, err)
	}
	if got.path != "/v1/accounts/AC1/messages" || got.auth != "Bearer sk_test" {
		t.Fatalf("request: %+v", got)
	}
	if got.body["To"] != "01011112222" || got.body["From"] != ourNumber || got.body["Body"] != "안녕" ||
		got.body["IdempotencyKey"] != "lightica-sms-reply:c-1" || got.body["Type"] != "" {
		t.Fatalf("body: %+v", got.body)
	}
	status = http.StatusBadRequest
	if _, err := k.Send(context.Background(), "x", "y", "k"); !isPermanent(err) {
		t.Fatalf("400 should be permanent: %v", err)
	}
	status = http.StatusServiceUnavailable
	if _, err := k.Send(context.Background(), "x", "y", "k"); err == nil || isPermanent(err) {
		t.Fatalf("503 should be retryable: %v", err)
	}
}

func TestEnvFileMustBePrivate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sms.env")
	if err := os.WriteFile(p, []byte("LIGHTSOFT_SMS_AGENT_ID=a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readEnvFile(p); err == nil {
		t.Fatal("group/world-readable env file accepted")
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	vals, err := readEnvFile(p)
	if err != nil || vals["LIGHTSOFT_SMS_AGENT_ID"] != "a" {
		t.Fatalf("readEnvFile: %v %v", vals, err)
	}
}
