package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeProjectCreds(t *testing.T, root, envFile string) string {
	t.Helper()
	return writeProjectCredFiles(t, root, map[string]string{projectCredentialsEnvFile: envFile})
}

func writeProjectCredFiles(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, testProject)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if content == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadProjectCredentials(t *testing.T) {
	root := t.TempDir()
	if pc, err := loadProjectCredentials(root, testProject, "Acme"); pc != nil || err != nil {
		t.Fatalf("no directory: got (%v, %v), want opt-out", pc, err)
	}

	dir := writeProjectCreds(t, root, strings.Join([]string{
		"# Cloudflare",
		"CLOUDFLARE_API_TOKEN=tok-123",
		`export CLOUDFLARE_ACCOUNT_ID="acc 1"`,
		"",
		"VERCEL_TOKEN='v=1'",
		"EMPTY=",
	}, "\n"))
	pc, err := loadProjectCredentials(root, testProject, "Acme")
	if err != nil || pc == nil {
		t.Fatalf("got (%v, %v)", pc, err)
	}
	want := []string{
		projectCredentialsDirEnv + "=" + dir,
		projectTitleEnv + "=Acme",
		"CLOUDSDK_CONFIG=" + filepath.Join(dir, "gcloud"),
		"CLOUDFLARE_API_TOKEN=tok-123",
		"CLOUDFLARE_ACCOUNT_ID=acc 1",
		"VERCEL_TOKEN=v=1",
		"EMPTY=",
	}
	if strings.Join(pc.env, "\n") != strings.Join(want, "\n") {
		t.Fatalf("env = %q, want %q", pc.env, want)
	}
	if strings.Join(pc.keys, ",") != "CLOUDFLARE_API_TOKEN,CLOUDFLARE_ACCOUNT_ID,VERCEL_TOKEN,EMPTY" {
		t.Fatalf("keys = %v", pc.keys)
	}
}

func TestLoadProjectCredentialsRejectsBadEnvFile(t *testing.T) {
	for name, content := range map[string]string{
		"no equals":    "CLOUDFLARE_API_TOKEN",
		"bad key":      "1ABC=x",
		"home":         "HOME=/tmp",
		"multica":      "MULTICA_TOKEN=x",
		"own variable": "LIGHTSOFT_PROJECT_CREDENTIALS_DIR=/tmp",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := writeProjectCreds(t, root, "OK=1\n"+content+"\n")
			pc, err := loadProjectCredentials(root, testProject, "Acme")
			if err == nil || !strings.Contains(err.Error(), ":2:") {
				t.Fatalf("err = %v, want a line-2 error", err)
			}
			// gcloud stays scoped to the project even when the env file is broken.
			if pc == nil || len(pc.keys) != 0 || pc.env[2] != "CLOUDSDK_CONFIG="+filepath.Join(dir, "gcloud") {
				t.Fatalf("pc = %+v", pc)
			}
		})
	}
}

func TestLoadProjectCredentialsMapsAssentdSecrets(t *testing.T) {
	root := t.TempDir()
	dir := writeProjectCredFiles(t, root, map[string]string{
		projectCredentialsEnvFile: "CLOUDFLARE_ACCOUNT_ID=acc-1\n",
		projectCredentialsAssentdFile: strings.Join([]string{
			"# vault names only",
			"CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN",
			"GOOGLE_APPLICATION_CREDENTIALS=ACME_GCP_SA.FILE",
			"PGPASSWORD=ACME_DB.password",
		}, "\n"),
	})
	pc, err := loadProjectCredentials(root, testProject, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		projectCredentialsDirEnv + "=" + dir,
		projectTitleEnv + "=Acme",
		"CLOUDSDK_CONFIG=" + filepath.Join(dir, "gcloud"),
		"CLOUDFLARE_ACCOUNT_ID=acc-1",
		"CLOUDFLARE_API_TOKEN=" + assentdPlaceholder,
		"GOOGLE_APPLICATION_CREDENTIALS=" + assentdPathPlaceholder,
		"PGPASSWORD=" + assentdPlaceholder,
	}
	if strings.Join(pc.env, "\n") != strings.Join(want, "\n") {
		t.Fatalf("env = %q, want %q", pc.env, want)
	}
	if strings.Join(pc.vault, ",") != "CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN,GOOGLE_APPLICATION_CREDENTIALS=ACME_GCP_SA.FILE,PGPASSWORD=ACME_DB.password" {
		t.Fatalf("vault = %v", pc.vault)
	}
}

func TestLoadProjectCredentialsRejectsBadAssentdFile(t *testing.T) {
	for name, content := range map[string]string{
		"value with spaces": "CLOUDFLARE_API_TOKEN=not a name",
		"secret value":      "CLOUDFLARE_API_TOKEN=abc-123",
		"also in env":       "SHARED=ACME_SHARED",
		"blocked key":       "PATH=ACME_PATH",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeProjectCredFiles(t, root, map[string]string{
				projectCredentialsEnvFile:     "SHARED=1\n",
				projectCredentialsAssentdFile: "OK=ACME_OK\n" + content + "\n",
			})
			pc, err := loadProjectCredentials(root, testProject, "Acme")
			if err == nil || !strings.Contains(err.Error(), ":2:") {
				t.Fatalf("err = %v, want a line-2 error", err)
			}
			if pc == nil || len(pc.vault) != 0 || len(pc.keys) != 0 || len(pc.env) != 3 {
				t.Fatalf("pc = %+v, want directory-only credentials", pc)
			}
		})
	}
}

func TestLoadProjectCredentialsIgnoresInvalidProjectID(t *testing.T) {
	if pc, err := loadProjectCredentials(t.TempDir(), "../escape", ""); pc != nil || err != nil {
		t.Fatalf("got (%v, %v)", pc, err)
	}
}

func TestSessionUsesProjectCredentials(t *testing.T) {
	root := t.TempDir()
	dir := writeProjectCreds(t, root, "CLOUDFLARE_API_TOKEN=tok-123\n")
	h := newHarness(t, func(c *Config) { c.CredentialsRoot = root })

	req, _ := http.NewRequest(http.MethodGet, h.url("http", "/api/info"), nil)
	req.Header.Set("Cookie", authCookieName+"=admin-token")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Credentials struct {
			Enabled bool     `json:"enabled"`
			Keys    []string `json:"keys"`
		} `json:"credentials"`
	}
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !info.Credentials.Enabled || strings.Join(info.Credentials.Keys, ",") != "CLOUDFLARE_API_TOKEN" {
		t.Fatalf("info.credentials = %+v", info.Credentials)
	}

	conn, _, err := h.dial(t, "admin-token")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r := newReader(t, conn)
	r.waitControl("ready")
	send(t, conn, `echo "cfg=$CLOUDSDK_CONFIG tok=$CLOUDFLARE_API_TOKEN pid=$LIGHTSOFT_PROJECT_ID end"`+"\n")
	// The tty echoes the typed command too; only the expanded line has tok-123.
	out := r.waitOutput(regexp.MustCompile(`tok=tok-123 pid=\S+ end`))
	want := "cfg=" + filepath.Join(dir, "gcloud") + " tok=tok-123 pid=" + testProject + " end"
	if !strings.Contains(out, want) {
		t.Fatalf("output %q does not contain %q", out, want)
	}

	waitFor(t, func() bool { return len(readAudit(t, h.auditPath)) >= 1 })
	open := readAudit(t, h.auditPath)[0]
	creds, _ := open["credentials"].(map[string]any)
	if creds["enabled"] != true {
		t.Fatalf("audit credentials = %v", open["credentials"])
	}
	if raw, _ := json.Marshal(open); strings.Contains(string(raw), "tok-123") {
		t.Fatalf("audit log contains a credential value: %s", raw)
	}
}
