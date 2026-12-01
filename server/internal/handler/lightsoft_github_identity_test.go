package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const githubIdentityTestToken = "internal-test-token"

// fakeSecretsService records resolve requests and answers with reply.
type fakeSecretsService struct {
	mu       sync.Mutex
	requests []githubIdentityResolveRequest
	reply    func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse)
}

func (f *fakeSecretsService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != githubIdentityResolvePath || r.Header.Get("Authorization") != "Bearer "+githubIdentityTestToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var req githubIdentityResolveRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	reply := f.reply
	f.mu.Unlock()
	status, body := reply(req)
	writeJSON(w, status, body)
}

func (f *fakeSecretsService) calls() []githubIdentityResolveRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]githubIdentityResolveRequest(nil), f.requests...)
}

func injectedReply(githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
	return http.StatusOK, githubIdentityResolveResponse{Status: "injected", Login: "alice-gh", Env: map[string]string{
		"GH_TOKEN": "github_pat_alice", "GITHUB_TOKEN": "github_pat_alice",
		"GIT_AUTHOR_NAME": "Alice", "GIT_AUTHOR_EMAIL": "1+alice-gh@users.noreply.github.com",
		"GIT_COMMITTER_NAME": "Alice", "GIT_COMMITTER_EMAIL": "1+alice-gh@users.noreply.github.com",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "credential.https://github.com.helper", "GIT_CONFIG_VALUE_0": "",
		"LIGHTSOFT_GITHUB_LOGIN": "alice-gh",
	}}
}

func setLightsoftGitHubIdentityResolverForTest(t *testing.T, g *githubIdentityResolver) {
	t.Helper()
	githubIdentityResolverOnce.Do(func() {})
	prev := githubIdentityResolverInst
	githubIdentityResolverInst = g
	t.Cleanup(func() { githubIdentityResolverInst = prev })
}

func newFakeSecretsService(t *testing.T, reply func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse)) *fakeSecretsService {
	t.Helper()
	fake := &fakeSecretsService{reply: reply}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	setLightsoftGitHubIdentityResolverForTest(t, newGitHubIdentityResolver(srv.URL, githubIdentityTestToken))
	return fake
}

func identityTask(originator string) *db.AgentTaskQueue {
	task := &db.AgentTaskQueue{ID: parseUUID("99999999-9999-4999-8999-999999999999")}
	if originator != "" {
		task.OriginatorUserID = parseUUID(originator)
	}
	return task
}

func identityRuntime() db.AgentRuntime {
	return db.AgentRuntime{ID: parseUUID("71000000-0000-4000-8000-000000000001"), OwnerID: parseUUID("72000000-0000-4000-8000-000000000002")}
}

const identityOriginator = "a0000000-0000-4000-8000-000000000001"

func TestAgentSetsGitIdentity(t *testing.T) {
	for key, want := range map[string]bool{
		"GH_TOKEN": true, "GITHUB_TOKEN": true, "GIT_AUTHOR_EMAIL": true, "GIT_COMMITTER_NAME": true,
		"GIT_CONFIG_COUNT": true, "GIT_CONFIG_PARAMETERS": true, "GIT_CONFIG_GLOBAL": true,
		"GITHUB_PERSONAL_TOKEN": false, "OPENAI_API_KEY": false, "GIT_SSH_COMMAND": false,
	} {
		if got := agentSetsGitIdentity(map[string]string{key: "x"}); got != want {
			t.Errorf("%s: got %v, want %v", key, got, want)
		}
	}
	if agentSetsGitIdentity(nil) {
		t.Error("nil env")
	}
}

func TestApplyGitHubIdentityMergesOriginatorConnection(t *testing.T) {
	fake := newFakeSecretsService(t, injectedReply)
	agent := &TaskAgentData{ID: "aa000000-0000-4000-8000-00000000000a", CustomEnv: map[string]string{"OPENAI_API_KEY": "keep"}}
	(&Handler{}).applyGitHubIdentity(context.Background(), identityTask(identityOriginator), identityRuntime(), testWorkspaceID, agent)

	if agent.CustomEnv["GH_TOKEN"] != "github_pat_alice" || agent.CustomEnv["GIT_AUTHOR_NAME"] != "Alice" || agent.CustomEnv["OPENAI_API_KEY"] != "keep" {
		t.Fatalf("custom_env = %v", agent.CustomEnv)
	}
	calls := fake.calls()
	if len(calls) != 1 {
		t.Fatalf("calls = %d", len(calls))
	}
	got := calls[0]
	if got.UserID != identityOriginator || got.RuntimeID != "71000000-0000-4000-8000-000000000001" ||
		got.RuntimeOwnerID != "72000000-0000-4000-8000-000000000002" || got.AgentID != agent.ID ||
		got.TaskID != "99999999-9999-4999-8999-999999999999" || got.SkipReason != "" {
		t.Fatalf("request = %+v", got)
	}
}

func TestApplyGitHubIdentityKeepsAgentGitSettings(t *testing.T) {
	fake := newFakeSecretsService(t, func(req githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
		if req.SkipReason != "" {
			return http.StatusOK, githubIdentityResolveResponse{Status: "skipped", Reason: req.SkipReason}
		}
		return injectedReply(req)
	})
	agent := &TaskAgentData{ID: "aa000000-0000-4000-8000-00000000000a", CustomEnv: map[string]string{"GH_TOKEN": "agent-token"}}
	(&Handler{}).applyGitHubIdentity(context.Background(), identityTask(identityOriginator), identityRuntime(), testWorkspaceID, agent)
	if len(agent.CustomEnv) != 1 || agent.CustomEnv["GH_TOKEN"] != "agent-token" {
		t.Fatalf("agent git settings changed: %v", agent.CustomEnv)
	}
	if calls := fake.calls(); len(calls) != 1 || calls[0].SkipReason != githubIdentitySkipCustomEnv {
		t.Fatalf("the skip was not reported: %+v", calls)
	}
}

func TestApplyGitHubIdentityLeavesEnvOnMisses(t *testing.T) {
	cases := map[string]func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse){
		"no connection": func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
			return http.StatusOK, githubIdentityResolveResponse{Status: "none"}
		},
		"runtime not allowed": func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
			return http.StatusOK, githubIdentityResolveResponse{Status: "skipped", Reason: "runtime_not_allowed"}
		},
		"service error": func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
			return http.StatusInternalServerError, githubIdentityResolveResponse{}
		},
		"unexpected key": func(req githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
			_, res := injectedReply(req)
			res.Env["PATH"] = "/evil"
			return http.StatusOK, res
		},
		"no token": func(githubIdentityResolveRequest) (int, githubIdentityResolveResponse) {
			return http.StatusOK, githubIdentityResolveResponse{Status: "injected", Env: map[string]string{"GIT_AUTHOR_NAME": "x"}}
		},
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			newFakeSecretsService(t, reply)
			agent := &TaskAgentData{ID: "aa000000-0000-4000-8000-00000000000a", CustomEnv: map[string]string{"A": "1"}}
			(&Handler{}).applyGitHubIdentity(context.Background(), identityTask(identityOriginator), identityRuntime(), testWorkspaceID, agent)
			if len(agent.CustomEnv) != 1 || agent.CustomEnv["A"] != "1" {
				t.Fatalf("custom_env = %v", agent.CustomEnv)
			}
		})
	}
}

func TestApplyGitHubIdentitySkipsRunsWithoutHumanOriginator(t *testing.T) {
	fake := newFakeSecretsService(t, injectedReply)
	agent := &TaskAgentData{ID: "aa000000-0000-4000-8000-00000000000a"}
	(&Handler{}).applyGitHubIdentity(context.Background(), identityTask(""), identityRuntime(), testWorkspaceID, agent)
	if agent.CustomEnv != nil || len(fake.calls()) != 0 {
		t.Fatalf("autopilot/system run asked for an identity: env=%v calls=%d", agent.CustomEnv, len(fake.calls()))
	}
}

func TestApplyGitHubIdentityPausesAfterUnreachableService(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	g := newGitHubIdentityResolver(url, githubIdentityTestToken)
	setLightsoftGitHubIdentityResolverForTest(t, g)
	agent := &TaskAgentData{ID: "aa000000-0000-4000-8000-00000000000a"}
	(&Handler{}).applyGitHubIdentity(context.Background(), identityTask(identityOriginator), identityRuntime(), testWorkspaceID, agent)
	if agent.CustomEnv != nil || !g.paused() {
		t.Fatalf("env=%v paused=%v", agent.CustomEnv, g.paused())
	}
}

func TestGitHubIdentityResolverOffWithoutConfig(t *testing.T) {
	if newGitHubIdentityResolver("", "x") != nil || newGitHubIdentityResolver("http://x", " ") != nil {
		t.Fatal("resolver must be off unless both URL and token are set")
	}
}

// TestClaimResponseCarriesOriginatorGitHubIdentity goes through the real claim
// payload builder with a stored task whose originator is the fixture user.
func TestClaimResponseCarriesOriginatorGitHubIdentity(t *testing.T) {
	if testHandler == nil {
		t.Skip("PostgreSQL is required")
	}
	fake := newFakeSecretsService(t, injectedReply)
	ctx := context.Background()
	agentID := dbfx.Agent(t, "github identity agent", testRuntimeID, testutil.Cols{
		"custom_env": testutil.Raw(`'{"OPENAI_API_KEY":"keep"}'::jsonb`),
	})
	issueID := dbfx.Issue(t, "github identity claim")
	taskID := dbfx.Task(t, agentID, testutil.Cols{
		"issue_id": issueID, "runtime_id": testRuntimeID, "status": "dispatched",
		"originator_user_id": testUserID, "accountable_user_id": testUserID,
	})
	task, err := testHandler.Queries.GetAgentTask(ctx, parseUUID(taskID))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := testHandler.Queries.GetAgentRuntime(ctx, parseUUID(testRuntimeID))
	if err != nil {
		t.Fatal(err)
	}
	resp, _, _, _, _, failure := testHandler.buildClaimedTaskResponse(newOwnerDaemonRequest(http.MethodPost, "/claim", nil), &task, runtime, testRuntimeID, testWorkspaceID)
	if failure != nil {
		t.Fatalf("build claim: %+v", failure)
	}
	if resp.Agent == nil || resp.Agent.CustomEnv["GH_TOKEN"] != "github_pat_alice" || resp.Agent.CustomEnv["OPENAI_API_KEY"] != "keep" {
		t.Fatalf("claim custom_env = %v", resp.Agent.CustomEnv)
	}
	calls := fake.calls()
	if len(calls) != 1 || calls[0].UserID != testUserID || calls[0].WorkspaceID != testWorkspaceID || calls[0].TaskID != taskID ||
		calls[0].RuntimeID != testRuntimeID || calls[0].RuntimeOwnerID != uuidToString(runtime.OwnerID) {
		t.Fatalf("resolve requests = %+v", calls)
	}
	// The agent row keeps only its own env: nothing is written back.
	var stored string
	dbfx.QueryRow(t, `SELECT custom_env::text FROM agent WHERE id = $1`, agentID).Scan(&stored)
	if stored != `{"OPENAI_API_KEY": "keep"}` {
		t.Fatalf("agent custom_env changed in the database: %s", stored)
	}
}
