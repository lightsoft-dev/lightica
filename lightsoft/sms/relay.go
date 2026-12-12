package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// Relay connects the text-message number to Multica:
//
//	provider webhook → verify, dedup, limits → queue (SQLite)
//	queue worker     → per-sender issue + one comment per message
//	reply poller     → agent's reply comment → message to the sender
type Relay struct {
	cfg    Config
	store  *Store
	api    *multicaClient
	sender MessageSender
	pepper Pepper
	now    func() time.Time
	wake   chan struct{}
}

func newRelay(cfg Config, store *Store, api *multicaClient, sender MessageSender, pepper Pepper) *Relay {
	return &Relay{cfg: cfg, store: store, api: api, sender: sender, pepper: pepper, now: time.Now, wake: make(chan struct{}, 1)}
}

func (r *Relay) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathPrefix+"/webhook", r.handleWebhook)
	mux.HandleFunc(PathPrefix+"/health", r.handleHealth)
	// Marks answers that come from the relay itself, so tunnel-install.sh can
	// tell a refusal by the relay from one by Cloudflare.
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("X-Lightsoft-Sms", "1")
		mux.ServeHTTP(w, req)
	})
}

func (r *Relay) handleHealth(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "provider": r.cfg.Provider})
}

// handleWebhook answers fast: everything after the database insert happens
// in the queue worker, so a slow Multica never makes the provider retry.
func (r *Relay) handleWebhook(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !r.ipAllowed(req) {
		log.Printf("webhook rejected: source %s not allowed", req.Header.Get("Cf-Connecting-Ip"))
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 64<<10)
	if err := req.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	form := req.PostForm
	if !verifyWebhook(r.cfg.WebhookSecrets, r.cfg.WebhookURL, form, req.Header.Get("X-Signature")) {
		log.Printf("webhook rejected: bad or missing signature")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	msgID := form.Get("MessageId")
	ignore := func(why string) {
		log.Printf("webhook %s ignored: %s", shortID(msgID), why)
		w.WriteHeader(http.StatusNoContent)
	}
	if form.Get("Status") != "received" || (form.Get("Direction") != "" && form.Get("Direction") != "inbound") {
		ignore("not an inbound message")
		return
	}
	if msgID == "" {
		ignore("no MessageId")
		return
	}
	if to := normalizeLoose(form.Get("To")); to != "" && to != r.cfg.FromNumber {
		ignore("addressed to another number on the account")
		return
	}
	now := r.now()
	sent, err := time.Parse(time.RFC3339Nano, form.Get("Timestamp"))
	if err != nil {
		ignore("no valid Timestamp")
		return
	}
	if now.Sub(sent) > r.cfg.MaxMessageAge || sent.Sub(now) > 5*time.Minute {
		ignore("Timestamp outside the replay window")
		return
	}
	phone, err := normalizePhone(form.Get("From"))
	if err != nil {
		ignore("sender is not a domestic number")
		return
	}
	numMedia, _ := strconv.Atoi(form.Get("NumMedia"))
	body := form.Get("Body")
	in := Inbound{
		MessageID:  msgID,
		SenderHash: r.pepper.hash(phone),
		Masked:     maskPhone(phone),
		Phone:      phone,
		Body:       inboundComment(body, r.cfg.MaxInboundRune, numMedia),
		Keyword:    keyword(body),
	}
	state, err := r.store.AcceptInbound(req.Context(), in, Limits{PerSender: r.cfg.DailyPerSender, Total: r.cfg.DailyTotal}, now)
	if err != nil {
		log.Printf("webhook %s: store: %v", shortID(msgID), err)
		http.Error(w, "temporary failure", http.StatusInternalServerError)
		return
	}
	log.Printf("webhook %s from %s: %s", shortID(msgID), in.Masked, state)
	switch state {
	case stateQueued:
		select {
		case r.wake <- struct{}{}:
		default:
		}
	case stateStop:
		if r.cfg.StopConfirm != "" {
			go r.send(context.Background(), in.SenderHash, phone, r.cfg.StopConfirm, "stop:"+msgID, "stop")
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ipAllowed applies the optional source allow-list. cloudflared sets
// Cf-Connecting-Ip on every request it forwards; a request without it came
// from this Mac directly (the listener is loopback-only).
func (r *Relay) ipAllowed(req *http.Request) bool {
	if len(r.cfg.AllowedIPs) == 0 {
		return true
	}
	src := strings.TrimSpace(req.Header.Get("Cf-Connecting-Ip"))
	if src == "" {
		host, _, err := net.SplitHostPort(req.RemoteAddr)
		if err != nil {
			return false
		}
		addr, err := netip.ParseAddr(host)
		return err == nil && addr.IsLoopback()
	}
	addr, err := netip.ParseAddr(src)
	if err != nil {
		return false
	}
	for _, p := range r.cfg.AllowedIPs {
		if p.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

// runQueue posts queued messages to Multica until ctx ends.
func (r *Relay) runQueue(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		r.drainQueue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-t.C:
		}
	}
}

func (r *Relay) drainQueue(ctx context.Context) {
	for ctx.Err() == nil {
		q, ok, err := r.store.NextQueued(ctx, r.now())
		if err != nil {
			log.Printf("queue: %v", err)
			return
		}
		if !ok || !r.postQueued(ctx, q) {
			return
		}
	}
}

const maxPostAttempts = 12

// postQueued handles one queued message. It returns false when the local
// database failed, so the drain loop stops instead of picking the same row
// again; the next tick retries.
func (r *Relay) postQueued(ctx context.Context, q QueuedInbound) bool {
	snd, _, err := r.store.Sender(ctx, q.SenderHash)
	if err != nil {
		log.Printf("queue %s: %v", shortID(q.MessageID), err)
		return false
	}
	if snd.Blocked || snd.OptedOut {
		state := stateBlocked
		if snd.OptedOut {
			state = stateOptedOut
		}
		return r.store.MarkDropped(ctx, q.MessageID, state) == nil
	}
	c, err := r.postComment(ctx, snd, q.Body)
	if err != nil {
		attempts := q.Attempts + 1
		backoff := time.Duration(1<<min(attempts, 7)) * 5 * time.Second
		giveUp := attempts >= maxPostAttempts
		log.Printf("queue %s from %s: attempt %d failed: %v", shortID(q.MessageID), snd.Masked, attempts, err)
		return r.store.MarkRetry(ctx, q.MessageID, attempts, r.now().Add(backoff), truncate(err.Error(), 300), giveUp) == nil
	}
	if err := r.store.MarkPosted(ctx, q, c.ID, c.CreatedAt, r.now()); err != nil {
		log.Printf("queue %s: record posted comment: %v", shortID(q.MessageID), err)
		return false
	}
	return true
}

// postComment adds the message to the sender's conversation, creating the
// conversation issue first if there is none (or it was deleted).
func (r *Relay) postComment(ctx context.Context, snd Sender, content string) (comment, error) {
	for range 2 {
		if snd.IssueID == "" {
			iss, err := r.api.CreateConversation(ctx, fmt.Sprintf(r.cfg.IssueTitle, snd.Masked),
				conversationDescription(snd.Masked, snd.CreatedAt), r.cfg.ProjectID, r.cfg.AgentID)
			if err != nil {
				return comment{}, fmt.Errorf("create conversation: %w", err)
			}
			if err := r.store.SetSenderIssue(ctx, snd.Hash, iss.ID, iss.Identifier); err != nil {
				return comment{}, err
			}
			log.Printf("new conversation %s for %s", iss.Identifier, snd.Masked)
			snd.IssueID, snd.IssueIdentifier = iss.ID, iss.Identifier
		}
		c, err := r.api.AddComment(ctx, snd.IssueID, content)
		if errors.Is(err, errIssueGone) {
			log.Printf("conversation %s for %s is gone; starting a new one", snd.IssueIdentifier, snd.Masked)
			if err := r.store.ClearIssue(ctx, snd.Hash); err != nil {
				return comment{}, err
			}
			snd.IssueID, snd.IssueIdentifier = "", ""
			continue
		}
		return c, err
	}
	return comment{}, errIssueGone
}

func conversationDescription(masked string, first time.Time) string {
	return fmt.Sprintf(`문자 번호로 들어온 대화입니다. 발신 번호: %s (첫 문자 %s KST)

- 문자 중계 서버(`+"`lightsoft/sms`"+`)가 만들고 관리하는 이슈입니다. 받은 문자가 댓글로 올라오고, 그 댓글에 대한 담당 에이전트의 답이 같은 번호로 문자 발송됩니다.
- 여기에 직접 댓글을 달면 에이전트가 실행되지만, 그 답은 문자로 나가지 않습니다.
- 전체 전화번호는 Multica에 저장하지 않습니다.`, masked, first.In(kst).Format("2006-01-02 15:04"))
}

// runReplies delivers agent replies until ctx ends.
func (r *Relay) runReplies(ctx context.Context) {
	t := time.NewTicker(r.cfg.PollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.pollReplies(ctx)
		}
	}
}

func (r *Relay) pollReplies(ctx context.Context) {
	senders, err := r.store.AwaitingSenders(ctx)
	if err != nil {
		log.Printf("replies: %v", err)
		return
	}
	for _, snd := range senders {
		if ctx.Err() != nil {
			return
		}
		r.pollSender(ctx, snd)
	}
}

// pollSender reads the comments added since the cursor and sends every reply
// the agent wrote to one of this sender's messages. Replies to anything else
// (a person commenting on the issue) are not sent. The conversation is
// answered once the agent replied to the newest message.
func (r *Relay) pollSender(ctx context.Context, snd Sender) {
	now := r.now()
	comments, err := r.api.CommentsSince(ctx, snd.IssueID, snd.ReplyCursor)
	if errors.Is(err, errIssueGone) {
		log.Printf("replies: conversation %s for %s is gone", snd.IssueIdentifier, snd.Masked)
		_ = r.store.ClearIssue(ctx, snd.Hash)
		return
	}
	if err != nil {
		log.Printf("replies: %s: %v", snd.IssueIdentifier, err)
		return
	}
	cursor := snd.ReplyCursor
	introSent, delivered, done := snd.IntroSent, false, false
	for _, c := range comments {
		if r.isReply(ctx, snd, c) {
			key := "reply:" + c.ID
			text := plainReply(c.Content, r.cfg.MaxReplyRunes)
			withIntro := !introSent && r.cfg.IntroText != ""
			if withIntro {
				text = r.cfg.IntroText + "\n\n" + text
			}
			ok, retry := r.send(ctx, snd.Hash, snd.Phone, text, key, "reply")
			if retry {
				break // keep the cursor before this reply and try again next poll
			}
			if ok && withIntro {
				introSent = true
			}
			delivered = true
			if *c.ParentID == snd.LastInboundCommentID {
				done = true
			}
		}
		cursor = c.CreatedAt
	}
	if !done && now.Sub(snd.AwaitingSince) > r.cfg.ReplyTimeout {
		log.Printf("replies: %s for %s timed out", snd.IssueIdentifier, snd.Masked)
		if r.cfg.TimeoutText != "" {
			r.send(ctx, snd.Hash, snd.Phone, r.cfg.TimeoutText, "timeout:"+snd.LastInboundCommentID, "timeout")
		}
		done = true
		// A reply that arrives after the timeout is not sent later.
		cursor = now.UTC().Format(time.RFC3339Nano)
	}
	if cursor != snd.ReplyCursor || done || delivered || introSent != snd.IntroSent {
		if err := r.store.AdvanceReply(ctx, snd.Hash, cursor, introSent, delivered && !done, done, snd.LastInboundCommentID, now); err != nil {
			log.Printf("replies: %s: %v", snd.IssueIdentifier, err)
		}
	}
}

func (r *Relay) isReply(ctx context.Context, snd Sender, c comment) bool {
	if c.AuthorType != "agent" || c.AuthorID != r.cfg.AgentID || c.Type != "comment" || c.ParentID == nil {
		return false
	}
	ours, err := r.store.IsInboundComment(ctx, snd.Hash, *c.ParentID)
	return err == nil && ours
}

// send delivers one message at most once per key. It returns ok when the
// message went out (or already had), and retry when a temporary failure
// should be tried again later.
func (r *Relay) send(ctx context.Context, hash, phone, text, key, kind string) (ok, retry bool) {
	if exists, err := r.store.OutboundExists(ctx, key); err != nil {
		return false, true
	} else if exists {
		return true, false
	}
	now := r.now()
	out := Outbound{Key: key, SenderHash: hash, Kind: kind, Chars: len([]rune(text))}
	sentToday, err := r.store.SentSince(ctx, dayStart(now))
	if err != nil {
		return false, true
	}
	if sentToday >= r.cfg.DailySendCap {
		log.Printf("send %s to %s skipped: daily send cap %d reached", kind, maskPhone(phone), r.cfg.DailySendCap)
		out.State = "capped"
		_ = r.store.RecordOutbound(ctx, out, now)
		return false, false
	}
	var lastErr error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false, true
			case <-time.After(time.Duration(attempt) * 2 * time.Second):
			}
		}
		id, err := r.sender.Send(ctx, phone, text, "lightica-sms-"+key)
		if err == nil {
			out.State, out.ProviderID = "sent", id
			_ = r.store.RecordOutbound(ctx, out, r.now())
			log.Printf("sent %s to %s: %d chars, ~%d bytes", kind, maskPhone(phone), out.Chars, eucKRBytes(text))
			return true, false
		}
		lastErr = err
		if isPermanent(err) {
			break
		}
	}
	log.Printf("send %s to %s failed: %v", kind, maskPhone(phone), lastErr)
	if isPermanent(lastErr) {
		out.State, out.Error = "failed", truncate(lastErr.Error(), 300)
		_ = r.store.RecordOutbound(ctx, out, r.now())
		return false, false
	}
	return false, true
}

// runPrune drops expired dedup and send records once an hour.
func (r *Relay) runPrune(ctx context.Context) {
	keep := max(7*24*time.Hour, 2*r.cfg.MaxMessageAge)
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if err := r.store.Prune(ctx, keep, 40*24*time.Hour, r.now()); err != nil {
			log.Printf("prune: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func shortID(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
