package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// Reuse a cached installation token only while it has this much life left,
	// so a push that starts right before expiry still finishes.
	tokenMinRemaining = 10 * time.Minute
	installationTTL   = 24 * time.Hour
	notInstalledTTL   = 10 * time.Minute
)

// App mints installation tokens for one GitHub App. Tokens and the
// owner→installation map are cached under dir/cache (0700) so the many git and
// gh calls of one agent run share a token instead of minting one each.
type App struct {
	cfg  Config
	dir  string
	key  *rsa.PrivateKey
	http *http.Client
	now  func() time.Time
}

func newApp(cfg Config, dir string) (*App, error) {
	if cfg.AppID == "" || cfg.PrivateKeyPath == "" {
		return nil, errNotConfigured
	}
	key, err := loadPrivateKey(cfg.PrivateKeyPath)
	if err != nil {
		return nil, err
	}
	return &App{cfg: cfg, dir: dir, key: key, http: &http.Client{Timeout: 15 * time.Second}, now: time.Now}, nil
}

func loadPrivateKey(path string) (*rsa.PrivateKey, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("private key %s is readable by group or others; run chmod 600", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, errors.New("private key: no PEM block")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	k, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key: not an RSA key")
	}
	return k, nil
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// jwt signs the short-lived App JWT GitHub requires for /app endpoints.
func (a *App) jwt() (string, error) {
	now := a.now()
	var iss any = a.cfg.AppID
	if n, err := strconv.ParseInt(a.cfg.AppID, 10, 64); err == nil {
		iss = n
	}
	claims, err := json.Marshal(map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(), // tolerate clock drift
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": iss,
	})
	if err != nil {
		return "", err
	}
	signing := b64url([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + b64url(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + b64url(sig), nil
}

type apiError struct {
	Status int
	Path   string
}

func (e *apiError) Error() string { return fmt.Sprintf("github %s: HTTP %d", e.Path, e.Status) }

func isStatus(err error, code int) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Status == code
}

// call sends one request authenticated with the App JWT (bearer=="") or the
// given bearer and decodes a 2xx JSON body into out.
func (a *App) call(ctx context.Context, method, path, bearer string, out any) error {
	if bearer == "" {
		j, err := a.jwt()
		if err != nil {
			return err
		}
		bearer = j
	}
	req, err := http.NewRequestWithContext(ctx, method, a.cfg.APIBase+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		io.Copy(io.Discard, resp.Body)
		return &apiError{Status: resp.StatusCode, Path: path}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type installEntry struct {
	ID        int64     `json:"id"` // 0 = not installed
	CheckedAt time.Time `json:"checked_at"`
}

// installationID returns the App's installation on owner, or 0 when the App
// is not installed there. Results are cached; misses for a shorter time so a
// fresh install is picked up quickly.
func (a *App) installationID(ctx context.Context, owner string) (int64, error) {
	key := strings.ToLower(owner)
	cache := map[string]installEntry{}
	readJSON(a.cachePath("installations.json"), &cache)
	if e, ok := cache[key]; ok {
		ttl := installationTTL
		if e.ID == 0 {
			ttl = notInstalledTTL
		}
		if a.now().Sub(e.CheckedAt) < ttl {
			return e.ID, nil
		}
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	esc := url.PathEscape(key) // GitHub logins are case-insensitive
	err := a.call(ctx, http.MethodGet, "/orgs/"+esc+"/installation", "", &inst)
	if isStatus(err, http.StatusNotFound) {
		err = a.call(ctx, http.MethodGet, "/users/"+esc+"/installation", "", &inst)
	}
	if isStatus(err, http.StatusNotFound) {
		inst.ID, err = 0, nil
	}
	if err != nil {
		return 0, err
	}
	cache[key] = installEntry{ID: inst.ID, CheckedAt: a.now()}
	if err := writeJSON(a.cachePath("installations.json"), cache); err != nil {
		return 0, err
	}
	return inst.ID, nil
}

type cachedToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (a *App) tokenPath(instID int64) string {
	return a.cachePath(fmt.Sprintf("token-%d.json", instID))
}

// token returns an installation token with at least tokenMinRemaining left,
// minting a new one when the cached token is missing or close to expiry.
func (a *App) token(ctx context.Context, instID int64) (cachedToken, error) {
	var t cachedToken
	if readJSON(a.tokenPath(instID), &t) == nil && t.Token != "" && t.ExpiresAt.Sub(a.now()) > tokenMinRemaining {
		return t, nil
	}
	err := a.call(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", instID), "", &t)
	if isStatus(err, http.StatusNotFound) {
		a.forgetInstallations()
	}
	if err != nil {
		return cachedToken{}, err
	}
	if t.Token == "" {
		return cachedToken{}, errors.New("github returned an empty installation token")
	}
	if err := writeJSON(a.tokenPath(instID), t); err != nil {
		return cachedToken{}, err
	}
	return t, nil
}

// tokenForOwner is the one entry point callers use. ok=false means the App
// does not cover owner and the caller should leave credentials alone.
func (a *App) tokenForOwner(ctx context.Context, owner string) (t cachedToken, instID int64, ok bool, err error) {
	if owner == "" || !a.cfg.allowed(owner) {
		return t, 0, false, nil
	}
	instID, err = a.installationID(ctx, owner)
	if err != nil || instID == 0 {
		return t, 0, false, err
	}
	t, err = a.token(ctx, instID)
	if err != nil {
		return t, instID, false, err
	}
	return t, instID, true, nil
}

// dropToken removes a cached token that GitHub rejected.
func (a *App) dropToken(instID int64, token string) {
	var t cachedToken
	if readJSON(a.tokenPath(instID), &t) == nil && t.Token == token {
		os.Remove(a.tokenPath(instID))
	}
}

func (a *App) forgetInstallations() { os.Remove(a.cachePath("installations.json")) }

type botIdentity struct {
	Slug  string
	Name  string
	Email string
}

// identity resolves the commit author GitHub links to the App's bot user.
func (a *App) identity(ctx context.Context) (botIdentity, error) {
	var app struct {
		Slug string `json:"slug"`
	}
	if err := a.call(ctx, http.MethodGet, "/app", "", &app); err != nil {
		return botIdentity{}, err
	}
	login := app.Slug + "[bot]"
	var user struct {
		ID int64 `json:"id"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.APIBase+"/users/"+url.PathEscape(login), nil)
	if err != nil {
		return botIdentity{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := a.http.Do(req)
	if err != nil {
		return botIdentity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return botIdentity{}, &apiError{Status: resp.StatusCode, Path: "/users/" + login}
	}
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return botIdentity{}, err
	}
	return botIdentity{
		Slug:  app.Slug,
		Name:  login,
		Email: fmt.Sprintf("%d+%s@users.noreply.github.com", user.ID, login),
	}, nil
}

func (a *App) cachePath(name string) string { return filepath.Join(a.dir, "cache", name) }

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically with owner-only permissions; token files hold
// live credentials.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
