package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Per-project CLI credentials (LIGH-588). A project opts in by having a
// directory <root>/<project-id>/; terminals opened in that project then use it
// instead of the Mac account's default logins:
//
//   - CLOUDSDK_CONFIG points gcloud (and Application Default Credentials) at
//     <dir>/gcloud, so a project without its own gcloud login reports "not
//     logged in" instead of silently using the Mac account.
//   - <dir>/env holds KEY=VALUE lines (CLOUDFLARE_API_TOKEN, VERCEL_TOKEN, ...)
//     exported into the shell.
//
// The forked daemon reads the same layout for agent tasks
// (server/internal/daemon/lightsoft_project_credentials.go); keep the two in
// step.
const (
	projectCredentialsEnvFile = "env"
	projectCredentialsDirEnv  = "LIGHTSOFT_PROJECT_CREDENTIALS_DIR"
	projectIDEnv              = "LIGHTSOFT_PROJECT_ID"
)

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type projectCredentials struct {
	dir string
	// env is applied over the shell's inherited environment.
	env []string
	// keys names what the env file set, for the banner and audit log. Values
	// never leave the shell environment.
	keys []string
}

// loadProjectCredentials returns nil when the project has no credentials
// directory. A malformed env file is an error; the caller still gets the
// directory-only credentials so gcloud stays scoped to the project.
func loadProjectCredentials(root, projectID string) (*projectCredentials, error) {
	if root == "" || !uuidPattern.MatchString(projectID) {
		return nil, nil
	}
	dir := filepath.Join(root, strings.ToLower(projectID))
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
	pc := &projectCredentials{
		dir: dir,
		env: []string{
			projectCredentialsDirEnv + "=" + dir,
			"CLOUDSDK_CONFIG=" + filepath.Join(dir, "gcloud"),
		},
	}
	pairs, err := readProjectEnvFile(filepath.Join(dir, projectCredentialsEnvFile))
	if err != nil {
		return pc, err
	}
	for _, kv := range pairs {
		pc.env = append(pc.env, kv[0]+"="+kv[1])
		pc.keys = append(pc.keys, kv[0])
	}
	return pc, nil
}

// readProjectEnvFile parses KEY=VALUE lines. Blank lines and # comments are
// skipped, a leading "export " is allowed, and one pair of matching quotes
// around the value is removed. Nothing is expanded.
func readProjectEnvFile(path string) ([][2]string, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out [][2]string
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !envKeyPattern.MatchString(key) {
			return nil, fmt.Errorf("%s:%d: KEY=VALUE 형식이 아닙니다", path, n)
		}
		if blockedProjectEnvKey(key) {
			return nil, fmt.Errorf("%s:%d: %s는 프로젝트 자격증명에서 바꿀 수 없습니다", path, n, key)
		}
		out = append(out, [2]string{key, unquote(strings.TrimSpace(value))})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// blockedProjectEnvKey keeps the env file from replacing variables the shell
// or the gateway owns.
func blockedProjectEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, p := range []string{"MULTICA_", "LIGHTSOFT_TERM", "LIGHTSOFT_PROJECT_"} {
		if strings.HasPrefix(upper, p) {
			return true
		}
	}
	switch upper {
	case "HOME", "PATH", "USER", "LOGNAME", "SHELL", "TERM", "COLORTERM", "PWD", "OLDPWD", "SHLVL", "TMPDIR":
		return true
	}
	return false
}
