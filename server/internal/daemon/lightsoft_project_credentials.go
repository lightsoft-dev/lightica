package daemon

// Lightsoft fork (LIGH-588): per-project CLI credentials for agent tasks.
//
// A project opts in by having a directory
// ~/.multica/project-credentials/<project-id>/ on the daemon host. Tasks of
// that project then get:
//
//   - LIGHTSOFT_PROJECT_CREDENTIALS_DIR=<dir>, LIGHTSOFT_PROJECT_TITLE=<title>
//   - CLOUDSDK_CONFIG=<dir>/gcloud, so gcloud never falls back to the daemon
//     user's own login;
//   - every non-secret KEY=VALUE line of <dir>/env (CLOUDFLARE_ACCOUNT_ID, ...);
//   - for every ENV=SECRET[.FIELD] line of <dir>/assentd, ENV set to a
//     placeholder. The value stays in the assentd vault: the agent runs
//     `lightsoft-cred run -- <command>`, which asks the vault owner to approve
//     and puts the value in that one command's environment. A CLI run without
//     the helper sees the placeholder and fails instead of using the daemon
//     user's login.
//
// HOME is untouched so provider logins (Claude, Codex) keep working. The
// project terminal gateway (lightsoft/terminal/credentials.go) and the helper
// (lightsoft/credentials/lightsoft-cred) read the same layout; keep the three
// in step.

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

const (
	lightsoftProjectCredentialsEnvFile     = "env"
	lightsoftProjectCredentialsAssentdFile = "assentd"
	lightsoftProjectCredentialsDirEnv      = "LIGHTSOFT_PROJECT_CREDENTIALS_DIR"
	lightsoftProjectTitleEnv               = "LIGHTSOFT_PROJECT_TITLE"
	lightsoftAssentdPlaceholder            = "lightsoft-cred-run-required"
	lightsoftAssentdPathPlaceholder        = "/nonexistent/lightsoft-cred-run-required"
)

var (
	lightsoftEnvKeyPattern       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	lightsoftVaultBindingPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\.([A-Za-z][A-Za-z0-9_]*))?$`)
)

// lightsoftProjectCredentialsRoot is a variable so tests can point it at a
// temporary directory.
var lightsoftProjectCredentialsRoot = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".multica", "project-credentials"), nil
}

// applyLightsoftProjectCredentials layers the task project's credentials over
// agentEnv, after custom_env, and returns what it set. A project without a
// credentials directory changes nothing. A directory that exists but cannot be
// read fails the task: running on the daemon user's own logins could deploy to
// the wrong account.
func applyLightsoftProjectCredentials(agentEnv map[string]string, projectID, projectTitle string, logger *slog.Logger) (map[string]string, error) {
	if projectID == "" {
		return nil, nil
	}
	root, err := lightsoftProjectCredentialsRoot()
	if err != nil {
		return nil, fmt.Errorf("project credentials: %w", err)
	}
	env, err := lightsoftProjectCredentialEnv(root, projectID, projectTitle)
	if err != nil {
		return nil, fmt.Errorf("project credentials: %w", err)
	}
	if env == nil {
		return nil, nil
	}
	keys := make([]string, 0, len(env))
	for k, v := range env {
		agentEnv[k] = v
		keys = append(keys, k)
	}
	if logger != nil {
		logger.Info("project credentials applied", "dir", env[lightsoftProjectCredentialsDirEnv], "keys", keys)
	}
	return env, nil
}

// lightsoftProjectCredentialEnv returns nil when <root>/<projectID> does not
// exist.
func lightsoftProjectCredentialEnv(root, projectID, projectTitle string) (map[string]string, error) {
	id, err := uuid.Parse(projectID)
	if err != nil {
		return nil, nil
	}
	dir := filepath.Join(root, id.String())
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	env := map[string]string{
		lightsoftProjectCredentialsDirEnv: dir,
		lightsoftProjectTitleEnv:          projectTitle,
		"CLOUDSDK_CONFIG":                 filepath.Join(dir, "gcloud"),
	}
	seen := map[string]bool{}
	envPath := filepath.Join(dir, lightsoftProjectCredentialsEnvFile)
	if err := readLightsoftKeyValueFile(envPath, func(_ int, key, value string) error {
		seen[key] = true
		env[key] = value
		return nil
	}); err != nil {
		return nil, err
	}
	vaultPath := filepath.Join(dir, lightsoftProjectCredentialsAssentdFile)
	if err := readLightsoftKeyValueFile(vaultPath, func(n int, key, value string) error {
		m := lightsoftVaultBindingPattern.FindStringSubmatch(value)
		if m == nil {
			return fmt.Errorf("%s:%d: assentd binding must be NAME or NAME.FIELD", vaultPath, n)
		}
		if seen[key] {
			return fmt.Errorf("%s:%d: %s is also set in env", vaultPath, n, key)
		}
		seen[key] = true
		env[key] = lightsoftVaultPlaceholder(m[2])
		return nil
	}); err != nil {
		return nil, err
	}
	return env, nil
}

// lightsoftVaultPlaceholder is what a vault-backed variable holds outside
// `lightsoft-cred run`. Fields that assentd delivers as files get a path.
func lightsoftVaultPlaceholder(field string) string {
	switch strings.ToUpper(field) {
	case "FILE", "NETRC", "IDENTITY":
		return lightsoftAssentdPathPlaceholder
	}
	return lightsoftAssentdPlaceholder
}

// readLightsoftKeyValueFile parses KEY=VALUE lines. Blank lines and # comments
// are skipped, a leading "export " is allowed, and one pair of matching quotes
// around the value is removed. Nothing is expanded. A missing file is empty.
func readLightsoftKeyValueFile(path string, add func(n int, key, value string) error) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !lightsoftEnvKeyPattern.MatchString(key) {
			return fmt.Errorf("%s:%d: not a KEY=VALUE line", path, n)
		}
		if isBlockedEnvKey(key) || strings.HasPrefix(strings.ToUpper(key), "LIGHTSOFT_PROJECT_") {
			return fmt.Errorf("%s:%d: %s cannot be set by project credentials", path, n, key)
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if err := add(n, key, value); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// withLightsoftProjectCredentialNames adds the project credential names to the
// agent custom_env names Codex's shell policy lets through, so a
// CLOUDFLARE_API_TOKEN from the project is not filtered out of Codex shells
// for containing "TOKEN".
func withLightsoftProjectCredentialNames(customEnv, projectEnv map[string]string) map[string]string {
	if len(projectEnv) == 0 {
		return customEnv
	}
	out := make(map[string]string, len(customEnv)+len(projectEnv))
	for k, v := range customEnv {
		out[k] = v
	}
	for k, v := range projectEnv {
		out[k] = v
	}
	return out
}
