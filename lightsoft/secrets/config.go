package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PathPrefix is the URL prefix the service answers under. Tailscale serve
// maps the same path on the team client origin (:3444) to this process, so
// the secrets page shares the team client's login cookie.
const PathPrefix = "/lightsoft-secrets"

type Config struct {
	Addr           string
	APIURL         string
	AllowedOrigins map[string]bool
	DataDir        string
	DBPath         string
	KeyPath        string
	// PublicURL is written into an enrolled agent's custom_env as
	// LIGHTSOFT_SECRETS_URL; agents on any tailnet machine reach the service
	// through it.
	PublicURL string
	// InternalToken authenticates the fork backend on the internal routes
	// (LIGH-576). Empty turns those routes off.
	InternalToken string
	GitHubAPIURL  string
}

func loadConfig() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("resolve home: %w", err)
	}
	dataDir := env("LIGHTSOFT_SECRETS_DATA_DIR", filepath.Join(home, ".multica", "secrets"))
	cfg := Config{
		Addr:   env("LIGHTSOFT_SECRETS_ADDR", "127.0.0.1:13300"),
		APIURL: strings.TrimRight(env("LIGHTSOFT_SECRETS_API_URL", "http://127.0.0.1:8080"), "/"),
		AllowedOrigins: csvSet(env("LIGHTSOFT_SECRETS_ALLOWED_ORIGINS",
			"https://mac-studio.taile83671.ts.net:3444,http://localhost:13100")),
		DataDir:      dataDir,
		DBPath:       env("LIGHTSOFT_SECRETS_DB", filepath.Join(dataDir, "secrets.db")),
		KeyPath:      env("LIGHTSOFT_SECRETS_KEY_FILE", filepath.Join(dataDir, "master.key")),
		PublicURL:    strings.TrimRight(env("LIGHTSOFT_SECRETS_PUBLIC_URL", "https://mac-studio.taile83671.ts.net:3444"+PathPrefix), "/"),
		GitHubAPIURL: strings.TrimRight(env("LIGHTSOFT_SECRETS_GITHUB_API_URL", "https://api.github.com"), "/"),
	}
	token, err := readInternalToken(env("LIGHTSOFT_SECRETS_INTERNAL_TOKEN_FILE", filepath.Join(dataDir, "internal.token")))
	if err != nil {
		return Config{}, err
	}
	cfg.InternalToken = token
	return cfg, nil
}

// readInternalToken reads the token install.sh creates. A missing file leaves
// the internal routes off; a file others can read is refused like the key.
func readInternalToken(path string) (string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("internal token: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("internal token %s must not be readable by group or others (mode %v); run chmod 600", path, info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("internal token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if len(token) < 32 {
		return "", fmt.Errorf("internal token %s is shorter than 32 characters", path)
	}
	return token, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func csvSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out[p] = true
		}
	}
	return out
}
