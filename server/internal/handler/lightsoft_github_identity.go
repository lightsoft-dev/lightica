package handler

// Lightsoft fork (LIGH-576): run git and gh as the person who started a task.
// People keep their GitHub connection in the Lightsoft secrets service
// (lightsoft/secrets). When a task is claimed, the backend asks the service
// for the originator's connection and merges what it returns into the agent's
// custom_env in the claim response, which the daemon already exports into the
// run. Nothing is stored in this database, and the daemon is unchanged.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	lightsoftSecretsInternalURLEnv   = "LIGHTSOFT_SECRETS_INTERNAL_URL"
	lightsoftSecretsInternalTokenEnv = "LIGHTSOFT_SECRETS_INTERNAL_TOKEN"
	githubIdentityResolvePath        = "/internal/github-identity/resolve"
	// A claim waits at most this long for the secrets service. Past it the
	// run starts on the runtime machine's account.
	githubIdentityResolveTimeout = 2 * time.Second
	// After a failed call, claims stop asking for this long so an unreachable
	// service does not add the timeout to every claim.
	githubIdentityRetryAfter    = 30 * time.Second
	githubIdentitySkipCustomEnv = "agent_custom_env"
)

// githubIdentityEnvKey matches every key a connection may set. An agent whose
// own custom_env sets any of them keeps its configuration as is, and the
// service's answer may not set anything else.
var githubIdentityEnvKey = regexp.MustCompile(`^(GH_TOKEN|GITHUB_TOKEN|GIT_AUTHOR_(NAME|EMAIL)|GIT_COMMITTER_(NAME|EMAIL)|GIT_CONFIG_(COUNT|KEY_[0-9]+|VALUE_[0-9]+)|LIGHTSOFT_GITHUB_LOGIN)$`)

// agentSetsGitIdentity reports whether the agent's custom_env already carries
// git or gh credentials or identity. The prefix rule for GIT_CONFIG_ also
// covers GIT_CONFIG_PARAMETERS, GIT_CONFIG_GLOBAL and similar.
func agentSetsGitIdentity(env map[string]string) bool {
	for k := range env {
		if githubIdentityEnvKey.MatchString(k) || strings.HasPrefix(k, "GIT_CONFIG_") {
			return true
		}
	}
	return false
}

type githubIdentityResolveRequest struct {
	WorkspaceID    string `json:"workspace_id"`
	UserID         string `json:"user_id"`
	RuntimeID      string `json:"runtime_id"`
	RuntimeOwnerID string `json:"runtime_owner_id"`
	AgentID        string `json:"agent_id"`
	TaskID         string `json:"task_id"`
	SkipReason     string `json:"skip_reason,omitempty"`
}

type githubIdentityResolveResponse struct {
	Status string            `json:"status"`
	Reason string            `json:"reason"`
	Login  string            `json:"login"`
	Env    map[string]string `json:"env"`
}

type githubIdentityResolver struct {
	url    string
	token  string
	client *http.Client

	mu        sync.Mutex
	pauseTill time.Time
}

var (
	githubIdentityResolverOnce sync.Once
	githubIdentityResolverInst *githubIdentityResolver
)

// lightsoftGitHubIdentityResolver is configured from the environment once;
// nil (the feature off) unless both the URL and the token are set. Tests
// replace it with setLightsoftGitHubIdentityResolverForTest.
func lightsoftGitHubIdentityResolver() *githubIdentityResolver {
	githubIdentityResolverOnce.Do(func() {
		githubIdentityResolverInst = newGitHubIdentityResolver(
			os.Getenv(lightsoftSecretsInternalURLEnv), os.Getenv(lightsoftSecretsInternalTokenEnv))
	})
	return githubIdentityResolverInst
}

func newGitHubIdentityResolver(baseURL, token string) *githubIdentityResolver {
	baseURL, token = strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(token)
	if baseURL == "" || token == "" {
		return nil
	}
	return &githubIdentityResolver{url: baseURL + githubIdentityResolvePath, token: token, client: &http.Client{}}
}

func (g *githubIdentityResolver) paused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.pauseTill)
}

func (g *githubIdentityResolver) pause() {
	g.mu.Lock()
	g.pauseTill = time.Now().Add(githubIdentityRetryAfter)
	g.mu.Unlock()
}

func (g *githubIdentityResolver) resolve(ctx context.Context, req githubIdentityResolveRequest) (githubIdentityResolveResponse, error) {
	var out githubIdentityResolveResponse
	body, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, githubIdentityResolveTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+g.token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(httpReq)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("secrets service answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, fmt.Errorf("decode secrets service answer: %w", err)
	}
	return out, nil
}

// applyGitHubIdentity merges the task originator's GitHub connection into the
// claimed agent's custom_env. Every miss (feature off, no human originator,
// the agent's own git settings, a runtime the person did not allow, a failed
// call) leaves the env as it is: the run uses the runtime machine's account,
// as it does without this feature.
func (h *Handler) applyGitHubIdentity(ctx context.Context, task *db.AgentTaskQueue, runtime db.AgentRuntime, workspaceID string, agentData *TaskAgentData) {
	g := lightsoftGitHubIdentityResolver()
	if g == nil || task == nil || agentData == nil || !task.OriginatorUserID.Valid {
		return
	}
	logAttrs := []any{"task_id", uuidToString(task.ID), "agent_id", agentData.ID, "runtime_id", uuidToString(runtime.ID)}
	if g.paused() {
		slog.Warn("daemon claim: secrets service recently unreachable; running on the runtime's git account", logAttrs...)
		return
	}
	req := githubIdentityResolveRequest{
		WorkspaceID: workspaceID,
		UserID:      uuidToString(task.OriginatorUserID),
		RuntimeID:   uuidToString(runtime.ID),
		AgentID:     agentData.ID,
		TaskID:      uuidToString(task.ID),
	}
	if runtime.OwnerID.Valid {
		req.RuntimeOwnerID = uuidToString(runtime.OwnerID)
	}
	if agentSetsGitIdentity(agentData.CustomEnv) {
		req.SkipReason = githubIdentitySkipCustomEnv
	}
	res, err := g.resolve(ctx, req)
	if err != nil {
		g.pause()
		slog.Warn("daemon claim: resolve github identity failed; running on the runtime's git account",
			append(logAttrs, "error", err)...)
		return
	}
	if res.Status != "injected" {
		if res.Status == "skipped" {
			slog.Info("daemon claim: github identity skipped", append(logAttrs, "reason", res.Reason, "login", res.Login)...)
		}
		return
	}
	if res.Env["GH_TOKEN"] == "" {
		slog.Warn("daemon claim: github identity answer has no token; ignoring it", logAttrs...)
		return
	}
	for k := range res.Env {
		if !githubIdentityEnvKey.MatchString(k) {
			slog.Warn("daemon claim: github identity answer sets an unexpected key; ignoring it", append(logAttrs, "key", k)...)
			return
		}
	}
	env := make(map[string]string, len(agentData.CustomEnv)+len(res.Env))
	maps.Copy(env, agentData.CustomEnv)
	maps.Copy(env, res.Env)
	agentData.CustomEnv = env
	slog.Info("daemon claim: applied github identity", append(logAttrs, "login", res.Login)...)
}
