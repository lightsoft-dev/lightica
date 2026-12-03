package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGitHub serves the handful of App endpoints the tool uses. It verifies
// the JWT signature, so a wrong key or claim layout fails the tests.
type fakeGitHub struct {
	t      *testing.T
	pub    *rsa.PublicKey
	appID  int64
	mu     sync.Mutex
	mints  int
	expiry time.Duration
}

func (f *fakeGitHub) checkJWT(r *http.Request) bool {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(f.pub, crypto.SHA256, sum[:], sig) != nil {
		return false
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Iss json.Number `json:"iss"`
		Iat int64       `json:"iat"`
		Exp int64       `json:"exp"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return false
	}
	return claims.Iss.String() == fmt.Sprint(f.appID) && claims.Exp-claims.Iat <= 600
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/users/lightica-bot[bot]" {
		json.NewEncoder(w).Encode(map[string]any{"id": 777})
		return
	}
	if !f.checkJWT(r) {
		http.Error(w, "bad jwt", http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/app":
		json.NewEncoder(w).Encode(map[string]any{"slug": "lightica-bot"})
	case r.URL.Path == "/orgs/lightsoft-dev/installation":
		json.NewEncoder(w).Encode(map[string]any{"id": 42})
	case r.URL.Path == "/app/installations/42/access_tokens" && r.Method == http.MethodPost:
		f.mu.Lock()
		f.mints++
		n := f.mints
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{
			"token":      fmt.Sprintf("ghs_fake_%d", n),
			"expires_at": time.Now().Add(f.expiry).UTC().Format(time.RFC3339),
		})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeGitHub) mintCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mints
}

type fixture struct {
	dir  string
	cfg  Config
	fake *fakeGitHub
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "private-key.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	fake := &fakeGitHub{t: t, pub: &key.PublicKey, appID: 1234, expiry: time.Hour}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg := Config{AppID: "1234", PrivateKeyPath: keyPath, AllowedOwners: []string{"lightsoft-dev", "not-installed"}, APIBase: srv.URL, GHPath: "/bin/false"}
	return &fixture{dir: dir, cfg: cfg, fake: fake}
}

func (fx *fixture) app(t *testing.T) *App {
	t.Helper()
	a, err := newApp(fx.cfg, fx.dir)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTokenForOwnerScopesAndCaches(t *testing.T) {
	fx := newFixture(t)
	a := fx.app(t)
	ctx := context.Background()

	tok, inst, ok, err := a.tokenForOwner(ctx, "LightSoft-Dev")
	if err != nil || !ok || inst != 42 || tok.Token != "ghs_fake_1" {
		t.Fatalf("allowed owner: tok=%q inst=%d ok=%v err=%v", tok.Token, inst, ok, err)
	}
	// A second process reuses the cached token instead of minting.
	if tok2, _, _, _ := fx.app(t).tokenForOwner(ctx, "lightsoft-dev"); tok2.Token != "ghs_fake_1" || fx.fake.mintCount() != 1 {
		t.Fatalf("cache not reused: %q mints=%d", tok2.Token, fx.fake.mintCount())
	}
	if st, err := os.Stat(a.tokenPath(42)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("token cache file mode: %v %v", st.Mode(), err)
	}

	for _, owner := range []string{"someone-else", "not-installed", ""} {
		if _, _, ok, err := a.tokenForOwner(ctx, owner); ok || err != nil {
			t.Fatalf("owner %q: ok=%v err=%v", owner, ok, err)
		}
	}
}

func TestTokenReMintedNearExpiry(t *testing.T) {
	fx := newFixture(t)
	a := fx.app(t)
	ctx := context.Background()
	if _, _, ok, err := a.tokenForOwner(ctx, "lightsoft-dev"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	a.now = func() time.Time { return time.Now().Add(55 * time.Minute) }
	tok, _, ok, err := a.tokenForOwner(ctx, "lightsoft-dev")
	if !ok || err != nil || tok.Token != "ghs_fake_2" {
		t.Fatalf("expected a fresh token, got %q ok=%v err=%v", tok.Token, ok, err)
	}
}

func TestPrivateKeyMustBeOwnerOnly(t *testing.T) {
	fx := newFixture(t)
	if err := os.Chmod(fx.cfg.PrivateKeyPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newApp(fx.cfg, fx.dir); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("expected a permission error, got %v", err)
	}
}

func TestCredentialHelper(t *testing.T) {
	fx := newFixture(t)
	a := fx.app(t)
	ctx := context.Background()
	get := func(input string) string {
		var out bytes.Buffer
		if _, _, err := runCredential(ctx, a, "get", strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	out := get("protocol=https\nhost=github.com\npath=lightsoft-dev/lightica.git\n\n")
	if !strings.Contains(out, "username=x-access-token\npassword=ghs_fake_1\npassword_expiry_utc=") {
		t.Fatalf("unexpected output %q", out)
	}
	for _, in := range []string{
		"protocol=https\nhost=github.com\npath=someone/repo.git\n",
		"protocol=https\nhost=github.com\n", // no path: useHttpPath missing
		"protocol=https\nhost=gitlab.com\npath=lightsoft-dev/x.git\n",
		"protocol=http\nhost=github.com\npath=lightsoft-dev/x.git\n",
	} {
		if out := get(in); out != "" {
			t.Fatalf("input %q should fall through, got %q", in, out)
		}
	}

	// A rejected token is erased; the next get mints a new one.
	var sink bytes.Buffer
	runCredential(ctx, a, "erase", strings.NewReader("protocol=https\nhost=github.com\npath=lightsoft-dev/lightica.git\nusername=x-access-token\npassword=ghs_fake_1\n"), &sink)
	if out := get("protocol=https\nhost=github.com\npath=lightsoft-dev/lightica.git\n"); !strings.Contains(out, "password=ghs_fake_2") {
		t.Fatalf("expected a re-minted token after erase, got %q", out)
	}
}

func TestShouldUseApp(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name string
		args []string
		env  func(string) string
		want bool
	}{
		{"agent run", []string{"pr", "create"}, env("MULTICA_AGENT_ID", "a"), true},
		{"human shell", []string{"pr", "create"}, env(), false},
		{"agent has its own token", []string{"pr", "create"}, env("MULTICA_AGENT_ID", "a", "GH_TOKEN", "x"), false},
		{"disabled", []string{"pr", "create"}, env("MULTICA_AGENT_ID", "a", "LIGHTSOFT_GH_APP", "off"), false},
		{"auth status", []string{"auth", "status"}, env("MULTICA_AGENT_ID", "a"), false},
		{"no args", nil, env("MULTICA_AGENT_ID", "a"), false},
	}
	for _, c := range cases {
		if got := shouldUseApp(c.args, c.env); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestGHTargetOwner(t *testing.T) {
	noEnv := func(string) string { return "" }
	remote := func(u string) func() string { return func() string { return u } }
	cases := []struct {
		args   []string
		env    func(string) string
		remote string
		want   string
	}{
		{[]string{"pr", "create", "--repo", "lightsoft-dev/lightica"}, noEnv, "", "lightsoft-dev"},
		{[]string{"pr", "create", "--repo=lightsoft-dev/lightica"}, noEnv, "", "lightsoft-dev"},
		{[]string{"pr", "list", "-R", "github.com/lightsoft-dev/lightica"}, noEnv, "", "lightsoft-dev"},
		{[]string{"pr", "list", "-R", "ghe.example.com/lightsoft-dev/lightica"}, noEnv, "", ""},
		{[]string{"pr", "view", "https://github.com/lightsoft-dev/lightica/pull/3"}, noEnv, "", "lightsoft-dev"},
		{[]string{"api", "-X", "POST", "repos/lightsoft-dev/lightica/pulls"}, noEnv, "", "lightsoft-dev"},
		{[]string{"api", "/orgs/lightsoft-dev/repos"}, noEnv, "", "lightsoft-dev"},
		{[]string{"api", "repos/{owner}/{repo}/pulls"}, noEnv, "https://github.com/lightsoft-dev/lightica", "lightsoft-dev"},
		{[]string{"repo", "clone", "lightsoft-dev/lightica"}, noEnv, "", "lightsoft-dev"},
		{[]string{"pr", "create"}, func(k string) string {
			if k == "GH_REPO" {
				return "lightsoft-dev/lightica"
			}
			return ""
		}, "", "lightsoft-dev"},
		{[]string{"pr", "create"}, noEnv, "git@github.com:lightsoft-dev/lightica.git", "lightsoft-dev"},
		{[]string{"pr", "create"}, noEnv, "https://github.com/someone/else", "someone"},
		{[]string{"pr", "create"}, noEnv, "", ""},
	}
	for _, c := range cases {
		if got := ghTargetOwner(c.args, c.env, remote(c.remote)); got != c.want {
			t.Errorf("%v (remote %q): got %q want %q", c.args, c.remote, got, c.want)
		}
	}
}

// TestInstallEndToEnd runs the real install.sh into a temporary HOME against
// the fake API, then checks what git and gh see inside and outside an agent
// workspace.
func TestInstallEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary and runs git")
	}
	for _, bin := range []string{"bash", "git", "python3", "go"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not found", bin)
		}
	}
	fx := newFixture(t)
	// git matches includeIf.gitdir against the resolved path; macOS temp dirs
	// sit behind the /var -> /private/var symlink.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srcDir, _ := os.Getwd()

	// A fake gh that reports whether it received a token.
	realGH := filepath.Join(home, "real-gh")
	os.WriteFile(realGH, []byte("#!/bin/sh\necho \"gh token=${GH_TOKEN:-none} args=$*\"\n"), 0o755)
	keyCopy := filepath.Join(home, "Downloads", "app.private-key.pem")
	os.MkdirAll(filepath.Dir(keyCopy), 0o700)
	keyBytes, _ := os.ReadFile(fx.cfg.PrivateKeyPath)
	os.WriteFile(keyCopy, keyBytes, 0o600)

	goEnv := func(k string) string {
		out, _ := exec.Command("go", "env", k).Output()
		return strings.TrimSpace(string(out))
	}
	baseEnv := []string{
		"HOME=" + home,
		"PATH=" + filepath.Join(home, ".local", "bin") + ":" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GOCACHE=" + goEnv("GOCACHE"), "GOMODCACHE=" + goEnv("GOMODCACHE"), "GOPATH=" + goEnv("GOPATH"),
		"GOTOOLCHAIN=local",
	}
	run := func(dir string, extra []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(append([]string{}, baseEnv...), extra...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}

	// The machine owner's identity exists before install, as on a real Mac;
	// the include appended after it must win inside agent workspaces.
	run(home, nil, "git", "config", "--global", "user.name", "Machine Owner")
	run(srcDir, []string{
		"GH_APP_ID=1234", "GH_APP_KEY=" + keyCopy, "GH_APP_API_BASE=" + fx.cfg.APIBase, "GH_APP_REAL_GH=" + realGH,
	}, "bash", "install.sh")
	if _, err := os.Stat(keyCopy); !os.IsNotExist(err) {
		t.Fatalf("downloaded key should be moved away, stat err=%v", err)
	}

	ws := filepath.Join(home, "multica_workspaces_test", ".repos")
	inside := filepath.Join(ws, "lightica")
	other := filepath.Join(ws, "other")
	outside := filepath.Join(home, "projects", "lightica")
	for dir, url := range map[string]string{
		inside:  "https://github.com/lightsoft-dev/lightica",
		other:   "https://github.com/someone/else",
		outside: "https://github.com/lightsoft-dev/lightica",
	} {
		os.MkdirAll(dir, 0o755)
		run(dir, nil, "git", "init", "-q")
		run(dir, nil, "git", "remote", "add", "origin", url)
	}

	fill := func(dir, path string) string {
		cmd := exec.Command("git", "credential", "fill")
		cmd.Dir = dir
		cmd.Env = append(append([]string{}, baseEnv...), "GIT_TERMINAL_PROMPT=0")
		cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\npath=" + path + "\n\n")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	// Inside an agent workspace with an allowed remote: the App token and bot.
	if out := fill(inside, "lightsoft-dev/lightica.git"); !strings.Contains(out, "password=ghs_fake_") {
		t.Fatalf("inside: expected the App token, got %q", out)
	}
	if name := strings.TrimSpace(run(inside, nil, "git", "config", "user.name")); name != "lightica-bot[bot]" {
		t.Fatalf("inside: user.name=%q", name)
	}
	if email := strings.TrimSpace(run(inside, nil, "git", "config", "user.email")); email != "777+lightica-bot[bot]@users.noreply.github.com" {
		t.Fatalf("inside: user.email=%q", email)
	}
	// Other owners and the human's own clones keep the machine identity.
	for _, dir := range []string{other, outside} {
		if out := fill(dir, "lightsoft-dev/lightica.git"); strings.Contains(out, "ghs_fake_") {
			t.Fatalf("%s: App token leaked: %q", dir, out)
		}
		if name := strings.TrimSpace(run(dir, nil, "git", "config", "user.name")); name != "Machine Owner" {
			t.Fatalf("%s: user.name=%q", dir, name)
		}
	}

	gh := filepath.Join(home, ".local", "bin", "gh")
	agent := []string{"MULTICA_AGENT_ID=agent-1"}
	if out := run(inside, agent, gh, "pr", "create", "--repo", "lightsoft-dev/lightica"); !strings.Contains(out, "token=ghs_fake_") {
		t.Fatalf("agent gh: %q", out)
	}
	if out := run(inside, nil, gh, "pr", "create", "--repo", "lightsoft-dev/lightica"); !strings.Contains(out, "token=none") {
		t.Fatalf("human gh got a token: %q", out)
	}
	if out := run(other, agent, gh, "pr", "list"); !strings.Contains(out, "token=none") {
		t.Fatalf("other owner got a token: %q", out)
	}
	if out := run(inside, agent, gh, "auth", "status"); !strings.Contains(out, "token=none") {
		t.Fatalf("gh auth got a token: %q", out)
	}
	logBytes, _ := os.ReadFile(filepath.Join(home, ".multica", "gh-app", "logs", "use.log"))
	if strings.Contains(string(logBytes), "ghs_fake_") || !strings.Contains(string(logBytes), "gh pr create owner=lightsoft-dev") {
		t.Fatalf("use.log: %q", logBytes)
	}

	// uninstall restores the machine identity inside workspaces too.
	run(srcDir, nil, "bash", "uninstall.sh")
	if name := strings.TrimSpace(run(inside, nil, "git", "config", "user.name")); name != "Machine Owner" {
		t.Fatalf("after uninstall: user.name=%q", name)
	}
	if _, err := os.Stat(gh); !os.IsNotExist(err) {
		t.Fatalf("wrapper should be removed: %v", err)
	}
}
