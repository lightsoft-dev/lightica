package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testInternalToken = "internal-token-for-tests-0123456789abcdef"
	aliceToken        = "github_pat_11ALICE_aliceaccountone"
	aliceAltToken     = "github_pat_11ALICE_aliceaccounttwo"
	taskID            = "99999999-9999-4999-8999-999999999999"
)

// fakeGitHub answers GET /user for the tokens the tests register.
type fakeGitHub struct{}

func (fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/user" {
		http.NotFound(w, r)
		return
	}
	switch r.Header.Get("Authorization") {
	case "Bearer " + aliceToken:
		w.Header().Set("github-authentication-token-expiration", "2027-01-31 00:00:00 UTC")
		writeJSON(w, 200, githubUser{ID: 1001, Login: "alice-gh", Name: "Alice Kim"})
	case "Bearer " + aliceAltToken:
		writeJSON(w, 200, githubUser{ID: 1002, Login: "alice-alt"})
	default:
		writeJSON(w, 401, map[string]string{"message": "Bad credentials"})
	}
}

type identityResponse struct {
	Identity *githubIdentityMeta `json:"identity"`
	Events   []auditEvent        `json:"events"`
}

func (h *harness) resolve(token string, req resolveRequest) resp {
	h.t.Helper()
	b, _ := json.Marshal(req)
	r, err := http.NewRequest(http.MethodPost, h.srv.URL+"/internal/github-identity/resolve", bytes.NewReader(b))
	if err != nil {
		h.t.Fatal(err)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return resp{res.StatusCode, body}
}

func resolveFor(user, runtimeID, runtimeOwner string) resolveRequest {
	return resolveRequest{WorkspaceID: wsID, UserID: user, RuntimeID: runtimeID, RuntimeOwnerID: runtimeOwner, AgentID: agentA, TaskID: taskID}
}

func (h *harness) connectAlice(extra map[string]any) identityResponse {
	h.t.Helper()
	body := map[string]any{"token": aliceToken}
	for k, v := range extra {
		body[k] = v
	}
	r := h.browser(alice, http.MethodPut, "/api/w/"+wsID+"/github-identity", body)
	if r.status != 200 {
		h.t.Fatalf("connect: %d %s", r.status, r.body)
	}
	var out identityResponse
	r.json(h.t, &out)
	return out
}

func TestGitHubIdentityConnectDefaultsAndNeverShowsToken(t *testing.T) {
	h := newHarness(t)
	out := h.connectAlice(nil)
	id := out.Identity
	if id == nil || id.GitHubLogin != "alice-gh" || id.GitHubID != 1001 {
		t.Fatalf("identity = %+v", id)
	}
	if id.AuthorName != "Alice Kim" || id.AuthorEmail != "1001+alice-gh@users.noreply.github.com" {
		t.Fatalf("default author = %q <%q>", id.AuthorName, id.AuthorEmail)
	}
	if id.TokenExpiresAt != "2027-01-31T00:00:00Z" {
		t.Fatalf("token expiry = %q", id.TokenExpiresAt)
	}
	if len(id.AllowedRuntimeIDs) != 0 {
		t.Fatalf("a new connection must allow only the person's own runtimes, got %v", id.AllowedRuntimeIDs)
	}

	get := h.browser(alice, http.MethodGet, "/api/w/"+wsID+"/github-identity", nil)
	if get.status != 200 || bytes.Contains(get.body, []byte(aliceToken)) {
		t.Fatalf("GET leaked the token or failed: %d %s", get.status, get.body)
	}
	var read identityResponse
	get.json(t, &read)
	if read.Identity == nil || len(read.Events) != 1 || read.Events[0].Action != actionGitHubConnect {
		t.Fatalf("GET = %+v", read)
	}

	raw, err := os.ReadFile(filepath.Join(h.dbDir, "secrets.db"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(aliceToken)) {
		t.Fatal("the token is stored in plaintext")
	}
}

func TestGitHubIdentityValidation(t *testing.T) {
	h := newHarness(t)
	path := "/api/w/" + wsID + "/github-identity"
	cases := []struct {
		name string
		body map[string]any
	}{
		{"no token on first connect", map[string]any{"author_name": "Alice"}},
		{"classic token", map[string]any{"token": "ghp_classic"}},
		{"token GitHub rejects", map[string]any{"token": "github_pat_revoked"}},
		{"token with whitespace", map[string]any{"token": "github_pat_a b"}},
		{"bad email", map[string]any{"token": aliceToken, "author_email": "not-an-email"}},
		{"name with newline", map[string]any{"token": aliceToken, "author_name": "Alice\nInjected: x"}},
		{"unknown runtime", map[string]any{"token": aliceToken, "allowed_runtime_ids": []string{"73000000-0000-4000-8000-000000000003"}}},
	}
	for _, c := range cases {
		if r := h.browser(alice, http.MethodPut, path, c.body); r.status != 400 {
			t.Errorf("%s: status %d %s", c.name, r.status, r.body)
		}
	}
	if r := h.browser(alice, http.MethodGet, path, nil); !bytes.Contains(r.body, []byte(`"identity":null`)) {
		t.Fatalf("a rejected request stored a connection: %s", r.body)
	}
}

func TestGitHubIdentityIsPerPerson(t *testing.T) {
	h := newHarness(t)
	h.connectAlice(nil)
	path := "/api/w/" + wsID + "/github-identity"

	var bobView identityResponse
	h.browser(bob, http.MethodGet, path, nil).json(t, &bobView)
	if bobView.Identity != nil || len(bobView.Events) != 0 {
		t.Fatalf("bob sees alice's connection: %+v", bobView)
	}
	// An admin cannot remove someone else's connection either: DELETE only
	// ever acts on the caller's own.
	if r := h.browser(carol, http.MethodDelete, path, nil); r.status != 204 {
		t.Fatalf("carol delete: %d", r.status)
	}
	var aliceView identityResponse
	h.browser(alice, http.MethodGet, path, nil).json(t, &aliceView)
	if aliceView.Identity == nil {
		t.Fatal("carol's DELETE removed alice's connection")
	}
	// Erin is not a member of the workspace.
	if r := h.browser(erin, http.MethodGet, path, nil); r.status != 403 {
		t.Fatalf("non-member GET: %d", r.status)
	}
}

func TestResolveRequiresInternalToken(t *testing.T) {
	h := newHarness(t)
	h.connectAlice(nil)
	req := resolveFor(alice, rtAlice, alice)
	if r := h.resolve("", req); r.status != 401 {
		t.Fatalf("no token: %d", r.status)
	}
	if r := h.resolve("wrong", req); r.status != 401 {
		t.Fatalf("wrong token: %d", r.status)
	}
	// Tailscale serve forwards only PathPrefix; the internal route is not
	// mounted there.
	if r := h.request(http.MethodPost, "/internal/github-identity/resolve", req, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+testInternalToken)
	}); r.status != 404 && r.status != 405 {
		t.Fatalf("internal route reachable under %s: %d", PathPrefix, r.status)
	}
	h.s.cfg.InternalToken = ""
	if r := h.resolve(testInternalToken, req); r.status != 404 {
		t.Fatalf("disabled internal routes: %d", r.status)
	}
}

func TestResolveInjectsOnlyOnAllowedRuntimes(t *testing.T) {
	h := newHarness(t)

	var none resolveResponse
	h.resolve(testInternalToken, resolveFor(bob, rtShared, carol)).json(t, &none)
	if none.Status != "none" || none.Env != nil {
		t.Fatalf("no connection: %+v", none)
	}

	h.connectAlice(nil)

	var own resolveResponse
	r := h.resolve(testInternalToken, resolveFor(alice, rtAlice, alice))
	r.json(t, &own)
	if own.Status != "injected" || own.Login != "alice-gh" {
		t.Fatalf("own runtime: %s", r.body)
	}
	want := map[string]string{
		"GH_TOKEN": aliceToken, "GITHUB_TOKEN": aliceToken,
		"GIT_AUTHOR_NAME": "Alice Kim", "GIT_COMMITTER_NAME": "Alice Kim",
		"GIT_AUTHOR_EMAIL": "1001+alice-gh@users.noreply.github.com", "GIT_COMMITTER_EMAIL": "1001+alice-gh@users.noreply.github.com",
		"GIT_CONFIG_COUNT": "4", "GIT_CONFIG_KEY_0": "credential.https://github.com.helper", "GIT_CONFIG_VALUE_0": "",
		"LIGHTSOFT_GITHUB_LOGIN": "alice-gh",
	}
	for k, v := range want {
		if own.Env[k] != v {
			t.Errorf("env[%s] = %q, want %q", k, own.Env[k], v)
		}
	}

	// The shared runtime is someone else's machine: closed until alice opts in.
	var shared resolveResponse
	h.resolve(testInternalToken, resolveFor(alice, rtShared, carol)).json(t, &shared)
	if shared.Status != "skipped" || shared.Reason != skipRuntimeNotAllowed || shared.Env != nil {
		t.Fatalf("shared runtime before opt-in: %+v", shared)
	}
	if r := h.browser(alice, http.MethodPut, "/api/w/"+wsID+"/github-identity", map[string]any{
		"allowed_runtime_ids": []string{rtShared, rtAlice, rtShared},
	}); r.status != 200 {
		t.Fatalf("allow shared: %d %s", r.status, r.body)
	}
	h.resolve(testInternalToken, resolveFor(alice, rtShared, carol)).json(t, &shared)
	if shared.Status != "injected" || shared.Env["GH_TOKEN"] != aliceToken {
		t.Fatalf("shared runtime after opt-in: %+v", shared.Status)
	}

	// The agent's own git credentials win; only the skip is recorded.
	skip := resolveFor(alice, rtAlice, alice)
	skip.SkipReason = skipAgentCustomEnv
	var skipped resolveResponse
	h.resolve(testInternalToken, skip).json(t, &skipped)
	if skipped.Status != "skipped" || skipped.Reason != skipAgentCustomEnv || skipped.Env != nil {
		t.Fatalf("agent custom_env skip: %+v", skipped)
	}

	var view identityResponse
	h.browser(alice, http.MethodGet, "/api/w/"+wsID+"/github-identity", nil).json(t, &view)
	if view.Identity.LastUsedAt == nil {
		t.Fatal("last_used_at not set after an injection")
	}
	if strings.Join(view.Identity.AllowedRuntimeIDs, ",") != rtShared {
		t.Fatalf("allowed runtimes = %v (own runtimes are implicit and deduplicated)", view.Identity.AllowedRuntimeIDs)
	}
	var results []string
	for _, ev := range view.Events {
		if ev.Action == actionGitHubInject {
			results = append(results, ev.Result+":"+stringDetail(ev.Detail, "reason"))
			if ev.TaskID == nil || *ev.TaskID != taskID || ev.ActorID != agentA {
				t.Errorf("inject event without task/agent: %+v", ev)
			}
		}
	}
	got := strings.Join(results, ",")
	if got != "skipped:agent_custom_env,ok:,skipped:runtime_not_allowed,ok:" {
		t.Fatalf("inject history = %s", got)
	}
	if bytes.Contains(h.browser(alice, http.MethodGet, "/api/w/"+wsID+"/audit", nil).body, []byte(aliceToken)) {
		t.Fatal("audit leaked the token")
	}
}

func stringDetail(d map[string]any, key string) string {
	v, _ := d[key].(string)
	return v
}

func TestReplacingTokenWithAnotherAccountResetsAuthor(t *testing.T) {
	h := newHarness(t)
	h.connectAlice(map[string]any{"author_name": "Alice (work)", "author_email": "alice@example.com"})
	path := "/api/w/" + wsID + "/github-identity"

	// Keeping the token keeps the author.
	if r := h.browser(alice, http.MethodPut, path, map[string]any{"allowed_runtime_ids": []string{}}); r.status != 200 ||
		!bytes.Contains(r.body, []byte("alice@example.com")) {
		t.Fatalf("update without token: %d %s", r.status, r.body)
	}
	var out identityResponse
	h.browser(alice, http.MethodPut, path, map[string]any{"token": aliceAltToken}).json(t, &out)
	if out.Identity.GitHubLogin != "alice-alt" || out.Identity.AuthorName != "alice-alt" ||
		out.Identity.AuthorEmail != "1002+alice-alt@users.noreply.github.com" || out.Identity.TokenExpiresAt != "" {
		t.Fatalf("after account change: %+v", out.Identity)
	}
	var res resolveResponse
	h.resolve(testInternalToken, resolveFor(alice, rtAlice, alice)).json(t, &res)
	if res.Env["GH_TOKEN"] != aliceAltToken {
		t.Fatal("resolve still hands out the replaced token")
	}
}

func TestDisconnectStopsInjection(t *testing.T) {
	h := newHarness(t)
	h.connectAlice(nil)
	path := "/api/w/" + wsID + "/github-identity"
	if r := h.browser(alice, http.MethodDelete, path, nil); r.status != 204 {
		t.Fatalf("delete: %d", r.status)
	}
	var res resolveResponse
	h.resolve(testInternalToken, resolveFor(alice, rtAlice, alice)).json(t, &res)
	if res.Status != "none" {
		t.Fatalf("after disconnect: %+v", res)
	}
	var view identityResponse
	h.browser(alice, http.MethodGet, path, nil).json(t, &view)
	if view.Identity != nil || len(view.Events) == 0 || view.Events[0].Action != actionGitHubDisconnect {
		t.Fatalf("after disconnect: %+v", view)
	}
}

func TestOpenStoreAddsGitHubTableToExistingDB(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.db")
	st, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = openStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	if _, err := st.getGitHubIdentity(context.Background(), wsID, alice); err != errNoRows {
		t.Fatalf("empty table lookup: %v", err)
	}
}

// TestInjectedGitConfigUsesRunTokenOverMachineHelpers runs real git with the
// injected env against a HOME whose global config holds a machine helper and
// checks which credential git would send to github.com.
func TestInjectedGitConfigUsesRunTokenOverMachineHelpers(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	global := "[credential]\n\thelper = \"!f() { echo username=machine; echo password=machine-token; }; f\"\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "PATH=" + os.Getenv("PATH"), "GIT_TERMINAL_PROMPT=0"}
	for k, v := range identityEnv(githubIdentityRow{AuthorName: "Alice", AuthorEmail: "a@example.com", GitHubLogin: "alice-gh"}, aliceToken) {
		env = append(env, k+"="+v)
	}
	run := func(stdin string, args ...string) string {
		cmd := exec.Command(gitPath, args...)
		cmd.Dir = home
		cmd.Env = env
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	got := run("protocol=https\nhost=github.com\npath=o/r.git\n\n", "credential", "fill")
	if !strings.Contains(got, "password="+aliceToken) || strings.Contains(got, "machine-token") {
		t.Fatalf("github.com credential = %q", got)
	}
	// Other hosts keep the machine's helpers.
	if got := run("protocol=https\nhost=gitlab.example.com\n\n", "credential", "fill"); !strings.Contains(got, "machine-token") {
		t.Fatalf("other host credential = %q", got)
	}
	if got := strings.TrimSpace(run("", "ls-remote", "--get-url", "git@github.com:o/r.git")); got != "https://github.com/o/r.git" {
		t.Fatalf("scp-style remote = %q", got)
	}
	if got := strings.TrimSpace(run("", "ls-remote", "--get-url", "ssh://git@github.com/o/r.git")); got != "https://github.com/o/r.git" {
		t.Fatalf("ssh remote = %q", got)
	}
	if got := strings.TrimSpace(run("", "var", "GIT_AUTHOR_IDENT")); !strings.HasPrefix(got, "Alice <a@example.com>") {
		t.Fatalf("author = %q", got)
	}
}
