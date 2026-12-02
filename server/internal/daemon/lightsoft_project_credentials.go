package daemon

// Lightsoft fork (LIGH-588): per-project CLI credentials for agent tasks.
//
// A project opts in by having a directory
// ~/.multica/project-credentials/<project-id>/ on the daemon host. Tasks of
// that project then get:
//
//   - LIGHTSOFT_PROJECT_CREDENTIALS_DIR=<dir>
//   - CLOUDSDK_CONFIG=<dir>/gcloud, so gcloud and Application Default
//     Credentials never fall back to the daemon user's own login;
//   - every KEY=VALUE line of <dir>/env (CLOUDFLARE_API_TOKEN, VERCEL_TOKEN, ...).
//
// HOME is untouched so provider logins (Claude, Codex) keep working. The
// project terminal gateway reads the same layout (lightsoft/terminal/
// credentials.go); keep the two in step.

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
	lightsoftProjectCredentialsEnvFile = "env"
	lightsoftProjectCredentialsDirEnv  = "LIGHTSOFT_PROJECT_CREDENTIALS_DIR"
)

var lightsoftEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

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
func applyLightsoftProjectCredentials(agentEnv map[string]string, projectID string, logger *slog.Logger) (map[string]string, error) {
	if projectID == "" {
		return nil, nil
	}
	root, err := lightsoftProjectCredentialsRoot()
	if err != nil {
		return nil, fmt.Errorf("project credentials: %w", err)
	}
	env, err := lightsoftProjectCredentialEnv(root, projectID)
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
func lightsoftProjectCredentialEnv(root, projectID string) (map[string]string, error) {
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
		"CLOUDSDK_CONFIG":                 filepath.Join(dir, "gcloud"),
	}
	if err := readLightsoftProjectEnvFile(filepath.Join(dir, lightsoftProjectCredentialsEnvFile), env); err != nil {
		return nil, err
	}
	return env, nil
}

// readLightsoftProjectEnvFile parses KEY=VALUE lines into env. Blank lines and
// # comments are skipped, a leading "export " is allowed, and one pair of
// matching quotes around the value is removed. Nothing is expanded.
func readLightsoftProjectEnvFile(path string, env map[string]string) error {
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
		env[key] = value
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
