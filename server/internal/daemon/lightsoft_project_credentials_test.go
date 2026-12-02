package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/daemon/execenv"
)

const lightsoftTestProjectID = "22222222-2222-2222-2222-222222222222"

func useLightsoftCredentialsRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	prev := lightsoftProjectCredentialsRoot
	lightsoftProjectCredentialsRoot = func() (string, error) { return root, nil }
	t.Cleanup(func() { lightsoftProjectCredentialsRoot = prev })
	return root
}

func writeLightsoftProjectCredentials(t *testing.T, root, envFile string) string {
	t.Helper()
	return writeLightsoftProjectCredentialFiles(t, root, map[string]string{lightsoftProjectCredentialsEnvFile: envFile})
}

func writeLightsoftProjectCredentialFiles(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, lightsoftTestProjectID)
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

func TestApplyLightsoftProjectCredentialsOptIn(t *testing.T) {
	useLightsoftCredentialsRoot(t)
	agentEnv := map[string]string{"CLOUDSDK_CONFIG": "/from/custom_env"}

	for _, projectID := range []string{"", lightsoftTestProjectID, "../escape"} {
		applied, err := applyLightsoftProjectCredentials(agentEnv, projectID, "Acme", nil)
		if err != nil || applied != nil {
			t.Fatalf("project %q without a directory: got (%v, %v)", projectID, applied, err)
		}
	}
	if agentEnv["CLOUDSDK_CONFIG"] != "/from/custom_env" || len(agentEnv) != 1 {
		t.Fatalf("agentEnv changed without opt-in: %v", agentEnv)
	}
}

func TestApplyLightsoftProjectCredentialsLayersOverCustomEnv(t *testing.T) {
	root := useLightsoftCredentialsRoot(t)
	dir := writeLightsoftProjectCredentials(t, root, strings.Join([]string{
		"# Cloudflare",
		"CLOUDFLARE_API_TOKEN=tok-123",
		`export CLOUDFLARE_ACCOUNT_ID="acc 1"`,
		"",
		"VERCEL_TOKEN='v=1'",
	}, "\n"))
	agentEnv := map[string]string{
		"CLOUDSDK_CONFIG":      "/from/custom_env",
		"CLOUDFLARE_API_TOKEN": "agent-token",
		"MULTICA_TOKEN":        "task-token",
	}

	applied, err := applyLightsoftProjectCredentials(agentEnv, strings.ToUpper(lightsoftTestProjectID), "Acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		lightsoftProjectCredentialsDirEnv: dir,
		lightsoftProjectTitleEnv:          "Acme",
		"CLOUDSDK_CONFIG":                 filepath.Join(dir, "gcloud"),
		"CLOUDFLARE_API_TOKEN":            "tok-123",
		"CLOUDFLARE_ACCOUNT_ID":           "acc 1",
		"VERCEL_TOKEN":                    "v=1",
	}
	if len(applied) != len(want) {
		t.Fatalf("applied = %v, want %v", applied, want)
	}
	for k, v := range want {
		if applied[k] != v || agentEnv[k] != v {
			t.Errorf("%s: applied %q, agentEnv %q, want %q", k, applied[k], agentEnv[k], v)
		}
	}
	if agentEnv["MULTICA_TOKEN"] != "task-token" {
		t.Fatalf("MULTICA_TOKEN = %q", agentEnv["MULTICA_TOKEN"])
	}
}

func TestApplyLightsoftProjectCredentialsRejectsBadEnvFile(t *testing.T) {
	for name, content := range map[string]string{
		"no equals":    "CLOUDFLARE_API_TOKEN",
		"bad key":      "1ABC=x",
		"home":         "HOME=/tmp",
		"multica":      "MULTICA_TOKEN=x",
		"own variable": "LIGHTSOFT_PROJECT_CREDENTIALS_DIR=/tmp",
	} {
		t.Run(name, func(t *testing.T) {
			root := useLightsoftCredentialsRoot(t)
			writeLightsoftProjectCredentials(t, root, "OK=1\n"+content+"\n")
			agentEnv := map[string]string{}
			_, err := applyLightsoftProjectCredentials(agentEnv, lightsoftTestProjectID, "Acme", nil)
			if err == nil || !strings.Contains(err.Error(), ":2:") {
				t.Fatalf("err = %v, want a line-2 error", err)
			}
			if len(agentEnv) != 0 {
				t.Fatalf("agentEnv changed on error: %v", agentEnv)
			}
		})
	}
}

func TestApplyLightsoftProjectCredentialsMapsAssentdSecrets(t *testing.T) {
	root := useLightsoftCredentialsRoot(t)
	writeLightsoftProjectCredentialFiles(t, root, map[string]string{
		lightsoftProjectCredentialsEnvFile: "CLOUDFLARE_ACCOUNT_ID=acc-1\n",
		lightsoftProjectCredentialsAssentdFile: strings.Join([]string{
			"# vault names only",
			"CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN",
			"GOOGLE_APPLICATION_CREDENTIALS=ACME_GCP_SA.FILE",
			"PGPASSWORD=ACME_DB.password",
		}, "\n"),
	})
	agentEnv := map[string]string{"CLOUDFLARE_API_TOKEN": "agent-token"}
	if _, err := applyLightsoftProjectCredentials(agentEnv, lightsoftTestProjectID, "Acme", nil); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"CLOUDFLARE_ACCOUNT_ID":          "acc-1",
		"CLOUDFLARE_API_TOKEN":           lightsoftAssentdPlaceholder,
		"GOOGLE_APPLICATION_CREDENTIALS": lightsoftAssentdPathPlaceholder,
		"PGPASSWORD":                     lightsoftAssentdPlaceholder,
	} {
		if agentEnv[k] != v {
			t.Errorf("%s = %q, want %q", k, agentEnv[k], v)
		}
	}
}

func TestApplyLightsoftProjectCredentialsRejectsBadAssentdFile(t *testing.T) {
	for name, content := range map[string]string{
		"value with spaces": "CLOUDFLARE_API_TOKEN=not a name",
		"secret value":      "CLOUDFLARE_API_TOKEN=abc-123",
		"also in env":       "SHARED=ACME_SHARED",
		"blocked key":       "PATH=ACME_PATH",
	} {
		t.Run(name, func(t *testing.T) {
			root := useLightsoftCredentialsRoot(t)
			writeLightsoftProjectCredentialFiles(t, root, map[string]string{
				lightsoftProjectCredentialsEnvFile:     "SHARED=1\n",
				lightsoftProjectCredentialsAssentdFile: "OK=ACME_OK\n" + content + "\n",
			})
			agentEnv := map[string]string{}
			_, err := applyLightsoftProjectCredentials(agentEnv, lightsoftTestProjectID, "Acme", nil)
			if err == nil || !strings.Contains(err.Error(), ":2:") {
				t.Fatalf("err = %v, want a line-2 error", err)
			}
			if len(agentEnv) != 0 {
				t.Fatalf("agentEnv changed on error: %v", agentEnv)
			}
		})
	}
}

// Codex filters *TOKEN* variables out of its shells unless they are
// authorized like custom_env; project credentials must be authorized too.
func TestLightsoftProjectCredentialsReachCodexShellAllowlist(t *testing.T) {
	projectEnv := map[string]string{"CLOUDFLARE_API_TOKEN": "tok-123", "CLOUDSDK_CONFIG": "/c/gcloud"}
	customEnv := map[string]string{"OPENAI_API_KEY": "k"}
	agentEnv := map[string]string{"CLOUDFLARE_API_TOKEN": "tok-123", "CLOUDSDK_CONFIG": "/c/gcloud", "OPENAI_API_KEY": "k"}

	allowed := execenv.CodexShellEnvAllowlist(nil, agentEnv,
		codexShellAuthorizedCustomEnvNames(withLightsoftProjectCredentialNames(customEnv, projectEnv)))
	joined := "," + strings.Join(allowed, ",") + ","
	for _, k := range []string{"CLOUDFLARE_API_TOKEN", "CLOUDSDK_CONFIG", "OPENAI_API_KEY"} {
		if !strings.Contains(joined, ","+k+",") {
			t.Errorf("%s missing from Codex shell allowlist %v", k, allowed)
		}
	}
	if got := withLightsoftProjectCredentialNames(customEnv, nil); len(got) != 1 || got["OPENAI_API_KEY"] != "k" {
		t.Fatalf("no project credentials must leave custom_env as is, got %v", got)
	}
}
