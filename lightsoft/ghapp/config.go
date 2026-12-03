package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config lives in $LIGHTSOFT_GH_APP_HOME/config.json (default
// ~/.multica/gh-app/config.json). install.sh writes it; nothing in it is
// secret — the private key stays in its own 0600 file.
type Config struct {
	// AppID is the GitHub App's ID or Client ID; it becomes the JWT "iss".
	AppID string `json:"app_id"`
	// PrivateKeyPath points at the App's PEM key. Must not be readable by
	// group or others.
	PrivateKeyPath string `json:"private_key_path"`
	// AllowedOwners limits which accounts the App token is used for, even if
	// the App happens to be installed elsewhere. Case-insensitive.
	AllowedOwners []string `json:"allowed_owners"`
	// GHPath is the real gh binary the wrapper hands off to.
	GHPath string `json:"gh_path"`
	// APIBase defaults to https://api.github.com. Tests point it at a fake.
	APIBase string `json:"api_base,omitempty"`
}

var errNotConfigured = errors.New("lightsoft-gh-app is not configured")

func homeDir() string {
	if v := os.Getenv("LIGHTSOFT_GH_APP_HOME"); v != "" {
		return v
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, ".multica", "gh-app")
}

func loadConfig(dir string) (Config, error) {
	var cfg Config
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, errNotConfigured
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config.json: %w", err)
	}
	if cfg.APIBase == "" {
		cfg.APIBase = "https://api.github.com"
	}
	cfg.APIBase = strings.TrimRight(cfg.APIBase, "/")
	if cfg.GHPath == "" {
		cfg.GHPath = "/opt/homebrew/bin/gh"
	}
	return cfg, nil
}

func (c Config) allowed(owner string) bool {
	for _, o := range c.AllowedOwners {
		if strings.EqualFold(o, owner) {
			return true
		}
	}
	return false
}
