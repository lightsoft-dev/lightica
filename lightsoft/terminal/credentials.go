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
//   - CLOUDSDK_CONFIG points gcloud at <dir>/gcloud, so a project without its
//     own gcloud credentials reports "not logged in" instead of silently using
//     the Mac account.
//   - <dir>/env holds non-secret KEY=VALUE settings (CLOUDFLARE_ACCOUNT_ID, ...)
//     exported into the shell.
//   - <dir>/assentd maps variables to assentd vault secrets
//     (CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN, GOOGLE_APPLICATION_CREDENTIALS=
//     ACME_GCP_SA.FILE). Values never enter the shell: `lightsoft-cred run`
//     fetches them per command with the owner's approval. Until then each
//     mapped variable holds a placeholder, so a CLI run without the helper
//     fails rather than falling back to the Mac account's login.
//
// The forked daemon reads the same layout for agent tasks
// (server/internal/daemon/lightsoft_project_credentials.go) and the helper is
// lightsoft/credentials/lightsoft-cred; keep the three in step.
const (
	projectCredentialsEnvFile     = "env"
	projectCredentialsAssentdFile = "assentd"
	projectCredentialsDirEnv      = "LIGHTSOFT_PROJECT_CREDENTIALS_DIR"
	projectIDEnv                  = "LIGHTSOFT_PROJECT_ID"
	projectTitleEnv               = "LIGHTSOFT_PROJECT_TITLE"
	assentdPlaceholder            = "lightsoft-cred-run-required"
	assentdPathPlaceholder        = "/nonexistent/lightsoft-cred-run-required"
)

var (
	envKeyPattern       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	vaultBindingPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\.([A-Za-z][A-Za-z0-9_]*))?$`)
)

type projectCredentials struct {
	dir string
	// env is applied over the shell's inherited environment.
	env []string
	// keys names what the env file set, and vault what the assentd file maps
	// ("ENV=SECRET[.FIELD]"), for the banner and audit log. Values never leave
	// the shell environment.
	keys  []string
	vault []string
}

// loadProjectCredentials returns nil when the project has no credentials
// directory. A malformed env or assentd file is an error; the caller still
// gets the directory-only credentials so gcloud stays scoped to the project.
func loadProjectCredentials(root, projectID, projectTitle string) (*projectCredentials, error) {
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
	base := []string{
		projectCredentialsDirEnv + "=" + dir,
		projectTitleEnv + "=" + projectTitle,
		"CLOUDSDK_CONFIG=" + filepath.Join(dir, "gcloud"),
	}
	pc := &projectCredentials{dir: dir, env: base}

	seen := map[string]bool{}
	envPath := filepath.Join(dir, projectCredentialsEnvFile)
	err = readKeyValueFile(envPath, func(n int, key, value string) error {
		seen[key] = true
		pc.env = append(pc.env, key+"="+value)
		pc.keys = append(pc.keys, key)
		return nil
	})
	if err == nil {
		vaultPath := filepath.Join(dir, projectCredentialsAssentdFile)
		err = readKeyValueFile(vaultPath, func(n int, key, value string) error {
			m := vaultBindingPattern.FindStringSubmatch(value)
			if m == nil {
				return fmt.Errorf("%s:%d: assentd 이름은 NAME 또는 NAME.FIELD 형식이어야 합니다", vaultPath, n)
			}
			if seen[key] {
				return fmt.Errorf("%s:%d: %s는 env와 assentd 중 한 곳에만 둡니다", vaultPath, n, key)
			}
			seen[key] = true
			pc.env = append(pc.env, key+"="+vaultPlaceholder(m[2]))
			pc.vault = append(pc.vault, key+"="+value)
			return nil
		})
	}
	if err != nil {
		return &projectCredentials{dir: dir, env: base}, err
	}
	return pc, nil
}

// vaultPlaceholder is what a vault-backed variable holds outside
// `lightsoft-cred run`. Fields that assentd delivers as files get a path.
func vaultPlaceholder(field string) string {
	switch strings.ToUpper(field) {
	case "FILE", "NETRC", "IDENTITY":
		return assentdPathPlaceholder
	}
	return assentdPlaceholder
}

// readKeyValueFile parses KEY=VALUE lines. Blank lines and # comments are
// skipped, a leading "export " is allowed, and one pair of matching quotes
// around the value is removed. Nothing is expanded. A missing file is empty.
func readKeyValueFile(path string, add func(n int, key, value string) error) error {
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
		if !ok || !envKeyPattern.MatchString(key) {
			return fmt.Errorf("%s:%d: KEY=VALUE 형식이 아닙니다", path, n)
		}
		if blockedProjectEnvKey(key) {
			return fmt.Errorf("%s:%d: %s는 프로젝트 자격증명에서 바꿀 수 없습니다", path, n, key)
		}
		if err := add(n, key, unquote(strings.TrimSpace(value))); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// blockedProjectEnvKey keeps the credential files from replacing variables the
// shell or the gateway owns.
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
