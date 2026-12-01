package main

// LIGH-576: a person's own GitHub connection. The fork backend asks for it
// when it hands a task to a daemon, so git and gh in that run act as the
// person who started it instead of the runtime machine's account.

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	actionGitHubConnect    = "github.connect"
	actionGitHubUpdate     = "github.update"
	actionGitHubDisconnect = "github.disconnect"
	actionGitHubInject     = "github.inject"
	resultSkipped          = "skipped"

	// Only fine-grained personal access tokens: they are limited to chosen
	// repositories and permissions, which is what makes handing one to an
	// agent run acceptable.
	fineGrainedPATPrefix = "github_pat_"
	maxGitHubTokenLen    = 255
	maxAuthorNameRunes   = 100
	maxAuthorEmailLen    = 254
	maxAllowedRuntimes   = 100

	skipAgentCustomEnv    = "agent_custom_env"
	skipRuntimeNotAllowed = "runtime_not_allowed"
)

const githubIdentitySchema = `
CREATE TABLE IF NOT EXISTS github_identities (
  workspace_id        TEXT NOT NULL,
  user_id             TEXT NOT NULL,
  ciphertext          BLOB NOT NULL,
  version             INTEGER NOT NULL,
  github_login        TEXT NOT NULL,
  github_id           INTEGER NOT NULL,
  author_name         TEXT NOT NULL,
  author_email        TEXT NOT NULL,
  allowed_runtime_ids TEXT NOT NULL DEFAULT '[]',
  token_expires_at    TEXT NOT NULL DEFAULT '',
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL,
  last_used_at        TEXT,
  PRIMARY KEY (workspace_id, user_id)
);
`

var githubLoginPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// gitCredentialHelper answers git's credential requests for github.com from
// the run's own GH_TOKEN. The empty helper before it clears every helper set
// by system, global or repository config (osxkeychain, gh auth setup-git), so
// a fetch or push can never fall back to the machine's stored account.
const gitCredentialHelper = `!f() { cat >/dev/null; test "$1" = get || exit 0; echo username=x-access-token; echo "password=$GH_TOKEN"; }; f`

// gitConfigEntries are passed as GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n, which
// git reads after every config file. The insteadOf rewrites send SSH remotes
// for github.com through HTTPS too; over SSH they would push with the
// machine's key.
var gitConfigEntries = [][2]string{
	{"credential.https://github.com.helper", ""},
	{"credential.https://github.com.helper", gitCredentialHelper},
	{"url.https://github.com/.insteadOf", "git@github.com:"},
	{"url.https://github.com/.insteadOf", "ssh://git@github.com/"},
}

func githubAAD(workspaceID, userID string, version int) []byte {
	return []byte("lightsoft-secrets:github:v1:" + workspaceID + ":" + userID + ":" + strconv.Itoa(version))
}

func noreplyEmail(id int64, login string) string {
	return strconv.FormatInt(id, 10) + "+" + login + "@users.noreply.github.com"
}

// ── store ──────────────────────────────────────────────────────────────────

type githubIdentityRow struct {
	WorkspaceID       string
	UserID            string
	Ciphertext        []byte
	Version           int
	GitHubLogin       string
	GitHubID          int64
	AuthorName        string
	AuthorEmail       string
	AllowedRuntimeIDs []string
	TokenExpiresAt    string
	CreatedAt         string
	UpdatedAt         string
	LastUsedAt        *string
}

const githubIdentityCols = `workspace_id, user_id, ciphertext, version, github_login, github_id, author_name, author_email, allowed_runtime_ids, token_expires_at, created_at, updated_at, last_used_at`

func (s *store) getGitHubIdentity(ctx context.Context, workspaceID, userID string) (githubIdentityRow, error) {
	var r githubIdentityRow
	var allowed string
	err := s.db.QueryRowContext(ctx, `SELECT `+githubIdentityCols+` FROM github_identities WHERE workspace_id = ? AND user_id = ?`, workspaceID, userID).
		Scan(&r.WorkspaceID, &r.UserID, &r.Ciphertext, &r.Version, &r.GitHubLogin, &r.GitHubID, &r.AuthorName, &r.AuthorEmail,
			&allowed, &r.TokenExpiresAt, &r.CreatedAt, &r.UpdatedAt, &r.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, errNoRows
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(allowed), &r.AllowedRuntimeIDs); err != nil {
		return r, fmt.Errorf("decode allowed runtimes: %w", err)
	}
	return r, nil
}

func (s *store) saveGitHubIdentity(ctx context.Context, r githubIdentityRow, ev auditEvent) error {
	allowed, err := json.Marshal(r.AllowedRuntimeIDs)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO github_identities (`+githubIdentityCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (workspace_id, user_id) DO UPDATE SET ciphertext = excluded.ciphertext, version = excluded.version,
			  github_login = excluded.github_login, github_id = excluded.github_id, author_name = excluded.author_name,
			  author_email = excluded.author_email, allowed_runtime_ids = excluded.allowed_runtime_ids,
			  token_expires_at = excluded.token_expires_at, updated_at = excluded.updated_at`,
			r.WorkspaceID, r.UserID, r.Ciphertext, r.Version, r.GitHubLogin, r.GitHubID, r.AuthorName, r.AuthorEmail,
			string(allowed), r.TokenExpiresAt, r.CreatedAt, r.UpdatedAt, r.LastUsedAt); err != nil {
			return err
		}
		return insertAudit(ctx, tx, ev)
	})
}

func (s *store) deleteGitHubIdentity(ctx context.Context, workspaceID, userID string, ev auditEvent) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM github_identities WHERE workspace_id = ? AND user_id = ?`, workspaceID, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errNoRows
		}
		return insertAudit(ctx, tx, ev)
	})
}

func (s *store) touchGitHubIdentity(ctx context.Context, workspaceID, userID string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE github_identities SET last_used_at = ? WHERE workspace_id = ? AND user_id = ?`, now(), workspaceID, userID)
}

// githubEvents lists the history of one person's connection: what they did
// to it and every run it was handed to or skipped for.
func (s *store) githubEvents(ctx context.Context, workspaceID, userID string, limit int) ([]auditEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, secret_id, secret_name, actor_type, actor_id, task_id, action, result, detail
		FROM audit WHERE workspace_id = ? AND secret_owner_id = ? AND action LIKE 'github.%' ORDER BY id DESC LIMIT ?`,
		workspaceID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []auditEvent{}
	for rows.Next() {
		var ev auditEvent
		var id int64
		var detail string
		if err := rows.Scan(&id, &ev.CreatedAt, &ev.SecretID, &ev.SecretName, &ev.ActorType, &ev.ActorID, &ev.TaskID, &ev.Action, &ev.Result, &detail); err != nil {
			return nil, err
		}
		ev.ID = strconv.FormatInt(id, 10)
		ev.Detail = map[string]any{}
		_ = json.Unmarshal([]byte(detail), &ev.Detail)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ── GitHub API ─────────────────────────────────────────────────────────────

type githubUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

var errGitHubTokenRejected = errors.New("github rejected the token")

type githubClient struct {
	base string
	http *http.Client
}

func newGitHubClient(base string) *githubClient {
	return &githubClient{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 10 * time.Second}}
}

// user returns the token's account and, for tokens with an expiry, the
// expiry GitHub reports in the github-authentication-token-expiration header.
func (c *githubClient) user(ctx context.Context, token string) (githubUser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/user", nil)
	if err != nil {
		return githubUser{}, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := c.http.Do(req)
	if err != nil {
		return githubUser{}, "", fmt.Errorf("GET /user: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return githubUser{}, "", errGitHubTokenRejected
	}
	if resp.StatusCode != http.StatusOK {
		return githubUser{}, "", fmt.Errorf("GET /user: status %d", resp.StatusCode)
	}
	var u githubUser
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return githubUser{}, "", fmt.Errorf("GET /user: %w", err)
	}
	if u.ID <= 0 || !githubLoginPattern.MatchString(u.Login) {
		return githubUser{}, "", fmt.Errorf("GET /user: unexpected account %q", u.Login)
	}
	return u, parseTokenExpiry(resp.Header.Get("github-authentication-token-expiration")), nil
}

// parseTokenExpiry turns GitHub's "2026-12-31 00:00:00 UTC" (or "+0900")
// into RFC 3339; an unparsable or missing value means no known expiry.
func parseTokenExpiry(v string) string {
	v = strings.TrimSpace(v)
	for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

// ── human API ──────────────────────────────────────────────────────────────

type githubIdentityMeta struct {
	GitHubLogin       string   `json:"github_login"`
	GitHubID          int64    `json:"github_id"`
	AuthorName        string   `json:"author_name"`
	AuthorEmail       string   `json:"author_email"`
	AllowedRuntimeIDs []string `json:"allowed_runtime_ids"`
	TokenExpiresAt    string   `json:"token_expires_at"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
	LastUsedAt        *string  `json:"last_used_at"`
}

func identityMeta(r githubIdentityRow) *githubIdentityMeta {
	allowed := r.AllowedRuntimeIDs
	if allowed == nil {
		allowed = []string{}
	}
	return &githubIdentityMeta{
		GitHubLogin: r.GitHubLogin, GitHubID: r.GitHubID, AuthorName: r.AuthorName, AuthorEmail: r.AuthorEmail,
		AllowedRuntimeIDs: allowed, TokenExpiresAt: r.TokenExpiresAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, LastUsedAt: r.LastUsedAt,
	}
}

func githubEvent(workspaceID, ownerID, login, actorType, actorID, action, result string, detail map[string]any) auditEvent {
	ev := auditEvent{
		WorkspaceID: workspaceID, SecretOwnerID: strPtr(ownerID), ActorType: actorType, ActorID: actorID,
		Action: action, Result: result, Detail: detail,
	}
	if login != "" {
		ev.SecretName = strPtr("GitHub @" + login)
	}
	return ev
}

func (s *server) handleGetGitHubIdentity(w http.ResponseWriter, r *http.Request, v *viewer) {
	ctx := r.Context()
	var meta *githubIdentityMeta
	row, err := s.store.getGitHubIdentity(ctx, v.workspaceID, v.user.ID)
	switch {
	case err == nil:
		meta = identityMeta(row)
	case !errors.Is(err, errNoRows):
		writeError(w, internalError("get github identity", err))
		return
	}
	events, err := s.store.githubEvents(ctx, v.workspaceID, v.user.ID, 20)
	if err != nil {
		writeError(w, internalError("github events", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identity": meta, "events": events})
}

func validGitHubToken(token string) *apiError {
	if !strings.HasPrefix(token, fineGrainedPATPrefix) {
		return &apiError{http.StatusBadRequest, "fine-grained personal access token(github_pat_로 시작)만 쓸 수 있습니다."}
	}
	if len(token) > maxGitHubTokenLen || strings.IndexFunc(token, func(r rune) bool {
		return r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0 {
		return &apiError{http.StatusBadRequest, "토큰 형식이 올바르지 않습니다."}
	}
	return nil
}

func validAuthor(name, email string) *apiError {
	if name == "" || len([]rune(name)) > maxAuthorNameRunes || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		strings.ContainsAny(name, "<>") {
		return &apiError{http.StatusBadRequest, "커밋 작성자 이름이 올바르지 않습니다."}
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > maxAuthorEmailLen {
		return &apiError{http.StatusBadRequest, "커밋 작성자 이메일이 올바르지 않습니다."}
	}
	return nil
}

// validateAllowedRuntimes keeps only runtimes of this workspace the person
// can see. The person's own runtimes are always allowed and need no entry.
func (s *server) validateAllowedRuntimes(ctx context.Context, v *viewer, in []string) ([]string, *apiError) {
	if len(in) == 0 {
		return []string{}, nil
	}
	if len(in) > maxAllowedRuntimes {
		return nil, &apiError{http.StatusBadRequest, "허용할 runtime이 너무 많습니다."}
	}
	runtimes, err := s.api.runtimes(ctx, v.token, v.workspaceID)
	if err != nil {
		return nil, apiFailure("runtimes", err)
	}
	known := map[string]apiRuntime{}
	for _, rt := range runtimes {
		known[rt.ID] = rt
	}
	out := []string{}
	for _, id := range in {
		rt, ok := known[id]
		if !ok {
			return nil, &apiError{http.StatusBadRequest, "워크스페이스에 없는 runtime이 있습니다."}
		}
		if rt.OwnerID != nil && *rt.OwnerID == v.user.ID {
			continue
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *server) handlePutGitHubIdentity(w http.ResponseWriter, r *http.Request, v *viewer) {
	var req struct {
		Token             *string   `json:"token"`
		AuthorName        *string   `json:"author_name"`
		AuthorEmail       *string   `json:"author_email"`
		AllowedRuntimeIDs *[]string `json:"allowed_runtime_ids"`
	}
	if e := decodeBody(r, &req); e != nil {
		writeError(w, e)
		return
	}
	ctx := r.Context()
	row, err := s.store.getGitHubIdentity(ctx, v.workspaceID, v.user.ID)
	exists := err == nil
	if err != nil && !errors.Is(err, errNoRows) {
		writeError(w, internalError("get github identity", err))
		return
	}
	token := ""
	if req.Token != nil {
		token = strings.TrimSpace(*req.Token)
	}
	if !exists && token == "" {
		writeError(w, &apiError{http.StatusBadRequest, "GitHub 토큰을 입력해 주세요."})
		return
	}
	ts := now()
	detail := map[string]any{"token_changed": false}
	if !exists {
		row = githubIdentityRow{WorkspaceID: v.workspaceID, UserID: v.user.ID, CreatedAt: ts, AllowedRuntimeIDs: []string{}}
	}
	if token != "" {
		if e := validGitHubToken(token); e != nil {
			writeError(w, e)
			return
		}
		gu, expires, err := s.gh.user(ctx, token)
		if errors.Is(err, errGitHubTokenRejected) {
			writeError(w, &apiError{http.StatusBadRequest, "GitHub가 이 토큰을 거부했습니다. 만료되지 않았는지 확인해 주세요."})
			return
		}
		if err != nil {
			log.Printf("github user: %v", err)
			writeError(w, &apiError{http.StatusBadGateway, "GitHub에 연결하지 못했습니다. 잠시 후 다시 시도해 주세요."})
			return
		}
		accountChanged := exists && gu.ID != row.GitHubID
		if !exists || accountChanged {
			// A new account brings its own default author; an author the person
			// set for the old account would put the old name on new commits.
			row.AuthorName = strings.TrimSpace(gu.Name)
			if row.AuthorName == "" {
				row.AuthorName = gu.Login
			}
			row.AuthorEmail = noreplyEmail(gu.ID, gu.Login)
		}
		row.Version++
		ct, err := s.box.seal([]byte(token), githubAAD(row.WorkspaceID, row.UserID, row.Version))
		if err != nil {
			writeError(w, internalError("seal", err))
			return
		}
		row.Ciphertext, row.GitHubLogin, row.GitHubID, row.TokenExpiresAt = ct, gu.Login, gu.ID, expires
		detail["token_changed"] = true
		detail["account_changed"] = accountChanged
	}
	if req.AuthorName != nil {
		row.AuthorName = strings.TrimSpace(*req.AuthorName)
	}
	if req.AuthorEmail != nil {
		row.AuthorEmail = strings.TrimSpace(*req.AuthorEmail)
	}
	if e := validAuthor(row.AuthorName, row.AuthorEmail); e != nil {
		writeError(w, e)
		return
	}
	if req.AllowedRuntimeIDs != nil {
		allowed, e := s.validateAllowedRuntimes(ctx, v, *req.AllowedRuntimeIDs)
		if e != nil {
			writeError(w, e)
			return
		}
		detail["allowed_runtime_ids"] = allowed
		row.AllowedRuntimeIDs = allowed
	}
	row.UpdatedAt = ts
	action := actionGitHubUpdate
	if !exists {
		action = actionGitHubConnect
	}
	tsLogin, remote := clientMeta(r)
	ev := githubEvent(v.workspaceID, v.user.ID, row.GitHubLogin, actorTypeMember, v.user.ID, action, resultOK, detail)
	ev.TailscaleLogin, ev.RemoteAddr = tsLogin, remote
	if err := s.store.saveGitHubIdentity(ctx, row, ev); err != nil {
		writeError(w, internalError("save github identity", err))
		return
	}
	saved, err := s.store.getGitHubIdentity(ctx, v.workspaceID, v.user.ID)
	if err != nil {
		writeError(w, internalError("get github identity", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identity": identityMeta(saved)})
}

func (s *server) handleDeleteGitHubIdentity(w http.ResponseWriter, r *http.Request, v *viewer) {
	ctx := r.Context()
	row, err := s.store.getGitHubIdentity(ctx, v.workspaceID, v.user.ID)
	if errors.Is(err, errNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeError(w, internalError("get github identity", err))
		return
	}
	tsLogin, remote := clientMeta(r)
	ev := githubEvent(v.workspaceID, v.user.ID, row.GitHubLogin, actorTypeMember, v.user.ID, actionGitHubDisconnect, resultOK, nil)
	ev.TailscaleLogin, ev.RemoteAddr = tsLogin, remote
	if err := s.store.deleteGitHubIdentity(ctx, v.workspaceID, v.user.ID, ev); err != nil && !errors.Is(err, errNoRows) {
		writeError(w, internalError("delete github identity", err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── internal API (fork backend) ────────────────────────────────────────────

// internalOnly admits the fork backend, which presents the shared internal
// token. The route lives outside PathPrefix, so Tailscale serve and the
// Cloudflare tunnel, which only forward PathPrefix, never reach it.
func (s *server) internalOnly(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.InternalToken == "" {
			writeError(w, &apiError{http.StatusNotFound, "not found"})
			return
		}
		auth := r.Header.Get("Authorization")
		token := strings.TrimPrefix(auth, "Bearer ")
		if !strings.HasPrefix(auth, "Bearer ") || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.InternalToken)) != 1 {
			writeError(w, &apiError{http.StatusUnauthorized, "unauthorized"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		fn(w, r)
	}
}

type resolveRequest struct {
	WorkspaceID    string `json:"workspace_id"`
	UserID         string `json:"user_id"`
	RuntimeID      string `json:"runtime_id"`
	RuntimeOwnerID string `json:"runtime_owner_id"`
	AgentID        string `json:"agent_id"`
	TaskID         string `json:"task_id"`
	// SkipReason asks only for the skip to be recorded: the run keeps the
	// agent's own git credentials.
	SkipReason string `json:"skip_reason"`
}

type resolveResponse struct {
	// Status is "none" (no connection), "skipped" or "injected".
	Status string            `json:"status"`
	Reason string            `json:"reason,omitempty"`
	Login  string            `json:"login,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
}

func identityEnv(row githubIdentityRow, token string) map[string]string {
	env := map[string]string{
		"GH_TOKEN":               token,
		"GITHUB_TOKEN":           token,
		"GIT_AUTHOR_NAME":        row.AuthorName,
		"GIT_AUTHOR_EMAIL":       row.AuthorEmail,
		"GIT_COMMITTER_NAME":     row.AuthorName,
		"GIT_COMMITTER_EMAIL":    row.AuthorEmail,
		"GIT_CONFIG_COUNT":       strconv.Itoa(len(gitConfigEntries)),
		"LIGHTSOFT_GITHUB_LOGIN": row.GitHubLogin,
	}
	for i, kv := range gitConfigEntries {
		env["GIT_CONFIG_KEY_"+strconv.Itoa(i)] = kv[0]
		env["GIT_CONFIG_VALUE_"+strconv.Itoa(i)] = kv[1]
	}
	return env
}

func runtimeAllowed(row githubIdentityRow, runtimeID, runtimeOwnerID string) bool {
	return runtimeOwnerID == row.UserID || slices.Contains(row.AllowedRuntimeIDs, runtimeID)
}

// handleResolve returns the env for one run. The audit row is written before
// the token leaves the process; if it cannot be written, nothing is handed out.
func (s *server) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req resolveRequest
	if e := decodeBody(r, &req); e != nil {
		writeError(w, e)
		return
	}
	for _, id := range []string{req.WorkspaceID, req.UserID, req.RuntimeID, req.AgentID, req.TaskID} {
		if !uuidPattern.MatchString(id) {
			writeError(w, &apiError{http.StatusBadRequest, "invalid id"})
			return
		}
	}
	ctx := r.Context()
	row, err := s.store.getGitHubIdentity(ctx, req.WorkspaceID, req.UserID)
	if errors.Is(err, errNoRows) {
		writeJSON(w, http.StatusOK, resolveResponse{Status: "none"})
		return
	}
	if err != nil {
		writeError(w, internalError("get github identity", err))
		return
	}
	detail := map[string]any{"runtime_id": req.RuntimeID, "agent_id": req.AgentID}
	skip := req.SkipReason
	if skip == "" && !runtimeAllowed(row, req.RuntimeID, req.RuntimeOwnerID) {
		skip = skipRuntimeNotAllowed
	}
	ev := githubEvent(req.WorkspaceID, req.UserID, row.GitHubLogin, actorTypeAgent, req.AgentID, actionGitHubInject, resultOK, detail)
	ev.TaskID = strPtr(req.TaskID)
	if skip != "" {
		detail["reason"] = skip
		ev.Result = resultSkipped
		if err := s.store.audit(ctx, ev); err != nil {
			log.Printf("audit github skip: %v", err)
		}
		writeJSON(w, http.StatusOK, resolveResponse{Status: "skipped", Reason: skip, Login: row.GitHubLogin})
		return
	}
	plain, err := s.box.open(row.Ciphertext, githubAAD(row.WorkspaceID, row.UserID, row.Version))
	if err != nil {
		writeError(w, internalError("open github token", err))
		return
	}
	detail["version"] = row.Version
	if err := s.store.audit(ctx, ev); err != nil {
		writeError(w, internalError("audit github inject", err))
		return
	}
	s.store.touchGitHubIdentity(ctx, row.WorkspaceID, row.UserID)
	writeJSON(w, http.StatusOK, resolveResponse{Status: "injected", Login: row.GitHubLogin, Env: identityEnv(row, string(plain))})
}
