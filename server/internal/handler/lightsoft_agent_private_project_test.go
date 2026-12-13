package handler

// Lightsoft fork (LIGH-1372): an agent run its owner started may create a
// private project for that owner alone; every other access change stays
// refused to agents.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/projectaccess"
	"github.com/multica-ai/multica/server/internal/testutil"
)

type agentPrivateProjectFixture struct {
	marker string
	owner  string // a regular member who owns agent
	other  string // another regular member
	agent  string // owned by owner, on the test runtime (owned by testUserID)
}

func newAgentPrivateProjectFixture(t *testing.T) agentPrivateProjectFixture {
	t.Helper()
	marker := fmt.Sprintf("lap%d", time.Now().UnixNano())
	f := agentPrivateProjectFixture{marker: marker}
	f.owner = createPlainMember(t, marker+"-owner@multica.test")
	f.other = createPlainMember(t, marker+"-other@multica.test")
	f.agent = dbfx.Agent(t, marker+" owner agent", testRuntimeID, testutil.Cols{"owner_id": f.owner})
	t.Cleanup(func() {
		ctx := context.Background()
		testPool.Exec(ctx, `DELETE FROM project_member WHERE project_id IN (SELECT id FROM project WHERE workspace_id = $1 AND title LIKE $2)`, testWorkspaceID, marker+"%")
		testPool.Exec(ctx, `DELETE FROM project WHERE workspace_id = $1 AND title LIKE $2`, testWorkspaceID, marker+"%")
	})
	return f
}

// run inserts a task of agent with the given originator and status. An empty
// originator leaves it NULL and records the agent owner as accountable, as an
// owner_fallback run does.
func (f agentPrivateProjectFixture) run(t *testing.T, agent, originator, status string) string {
	t.Helper()
	cols := testutil.Cols{"runtime_id": testRuntimeID, "status": status}
	if originator == "" {
		cols["accountable_user_id"] = f.owner
		cols["originator_source"] = "owner_fallback"
	} else {
		cols["originator_user_id"] = originator
		cols["accountable_user_id"] = originator
		cols["originator_source"] = "direct_human"
	}
	return dbfx.Task(t, agent, cols)
}

// asAgentRun makes req a task-token request of agent's task. The token
// authenticates as the runtime owner (testUserID), as in production.
func asAgentRun(req *http.Request, agent, task string) *http.Request {
	req.Header.Set("X-User-ID", testUserID)
	req.Header.Set("X-Actor-Source", "task_token")
	req.Header.Set("X-Agent-ID", agent)
	req.Header.Set("X-Task-ID", task)
	return req
}

func createProjectAsAgentRun(t *testing.T, agent, task string, body map[string]any) *testutil.Response {
	t.Helper()
	return testutil.Call(t, testHandler.CreateProject, asAgentRun(newRequest(http.MethodPost, "/api/projects", body), agent, task))
}

func countProjectsTitled(t *testing.T, title string) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		`SELECT count(*) FROM project WHERE workspace_id = $1 AND title = $2`, testWorkspaceID, title).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLightsoftAgentCreatesPrivateProjectForItsOwner(t *testing.T) {
	f := newAgentPrivateProjectFixture(t)
	task := f.run(t, f.agent, f.owner, "running")

	for _, tc := range []struct {
		name  string
		extra map[string]any
	}{
		{"no members or lead named", nil},
		{"owner named as member and lead", map[string]any{"member_ids": []string{f.owner}, "lead_type": "member", "lead_id": f.owner}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			title := f.marker + " " + tc.name
			body := map[string]any{"title": title, "visibility": "private"}
			for k, v := range tc.extra {
				body[k] = v
			}
			var project ProjectResponse
			createProjectAsAgentRun(t, f.agent, task, body).Want(http.StatusCreated).JSON(&project)

			if project.Visibility != projectaccess.VisibilityPrivate {
				t.Fatalf("visibility = %q, want private", project.Visibility)
			}
			// The project names the agent as its creator; the member row names
			// the owner who started the run as the one who added it.
			if project.CreatorType == nil || *project.CreatorType != "agent" || project.CreatorID == nil || *project.CreatorID != f.agent {
				t.Fatalf("creator = %v/%v, want agent %s", project.CreatorType, project.CreatorID, f.agent)
			}
			members := projectMemberIDs(t, project.ID)
			if len(members) != 1 || !members[f.owner] {
				t.Fatalf("members = %v, want only the agent owner %s (not the runtime owner)", members, f.owner)
			}
			var addedBy string
			if err := testPool.QueryRow(context.Background(),
				`SELECT added_by::text FROM project_member WHERE project_id = $1 AND user_id = $2`, project.ID, f.owner).Scan(&addedBy); err != nil {
				t.Fatal(err)
			}
			if addedBy != f.owner {
				t.Fatalf("added_by = %s, want the run's originator %s", addedBy, f.owner)
			}

			// The owner manages its access, and nobody else sees it.
			var list struct {
				ManagerID *string `json:"manager_id"`
			}
			listReq := func(userID string) *http.Request {
				return withURLParam(asUser(newRequest(http.MethodGet, "/api/projects/"+project.ID+"/members", nil), userID), "id", project.ID)
			}
			testutil.Call(t, testHandler.ListProjectMembers, listReq(f.owner)).Want(http.StatusOK).JSON(&list)
			if list.ManagerID == nil || *list.ManagerID != f.owner {
				t.Fatalf("manager_id = %v, want the agent owner %s", list.ManagerID, f.owner)
			}
			testutil.Call(t, testHandler.ListProjectMembers, listReq(f.other)).Want(http.StatusNotFound)

			// The run that created it can go on working in it.
			getReq := asAgentRun(withURLParam(newRequest(http.MethodGet, "/api/projects/"+project.ID, nil), "id", project.ID), f.agent, task)
			testutil.Call(t, testHandler.GetProject, getReq).Want(http.StatusOK)
		})
	}
}

func TestLightsoftAgentPrivateProjectCreateRefusals(t *testing.T) {
	f := newAgentPrivateProjectFixture(t)
	ownerRun := f.run(t, f.agent, f.owner, "running")

	guest := createPlainMember(t, f.marker+"-guest@multica.test")
	dbfx.Exec(t, `UPDATE member SET role = 'guest' WHERE workspace_id = $1 AND user_id = $2`, testWorkspaceID, guest)
	guestAgent := dbfx.Agent(t, f.marker+" guest agent", testRuntimeID, testutil.Cols{"owner_id": guest})
	otherAgent := dbfx.Agent(t, f.marker+" other agent", testRuntimeID, testutil.Cols{"owner_id": f.other})
	const (
		notOwnersRun   = "only in a run its owner started"
		onlyOwnerLeads = "led by the agent's owner or nobody"
	)

	for _, tc := range []struct {
		name   string
		agent  string
		task   string
		extra  map[string]any
		reason string
	}{
		{"another member started the owner's agent", f.agent, f.run(t, f.agent, f.other, "running"), nil, notOwnersRun},
		{"the owner started another member's agent", otherAgent, f.run(t, otherAgent, f.owner, "running"), nil, notOwnersRun},
		{"run with no originator, only an accountable owner", f.agent, f.run(t, f.agent, "", "running"), nil, notOwnersRun},
		{"finished run", f.agent, f.run(t, f.agent, f.owner, "completed"), nil, notOwnersRun},
		{"owner who cannot create projects", guestAgent, f.run(t, guestAgent, guest, "running"), nil, "cannot create projects"},
		{"another member named", f.agent, ownerRun, map[string]any{"member_ids": []string{f.owner, f.other}}, "only member"},
		{"another member as lead", f.agent, ownerRun, map[string]any{"lead_type": "member", "lead_id": f.other}, onlyOwnerLeads},
		{"an agent as lead", f.agent, ownerRun, map[string]any{"lead_type": "agent", "lead_id": f.agent}, onlyOwnerLeads},
	} {
		t.Run(tc.name, func(t *testing.T) {
			title := f.marker + " refused " + tc.name
			body := map[string]any{"title": title, "visibility": "private"}
			for k, v := range tc.extra {
				body[k] = v
			}
			text := createProjectAsAgentRun(t, tc.agent, tc.task, body).Want(http.StatusForbidden).Text()
			if !strings.Contains(text, "agents cannot change project access") || !strings.Contains(text, tc.reason) {
				t.Fatalf("body = %s, want the agent access refusal for %q", text, tc.reason)
			}
			if n := countProjectsTitled(t, title); n != 0 {
				t.Fatalf("refused create still stored %d project(s)", n)
			}
		})
	}

	// Without visibility the request is an ordinary create, open to any run.
	title := f.marker + " workspace project by another member's run"
	createProjectAsAgentRun(t, f.agent, f.run(t, f.agent, f.other, "running"), map[string]any{"title": title}).Want(http.StatusCreated)
}

// The exception covers creation only. On the project the owner's own run just
// created, and on a workspace-visible one, that run still cannot change access.
func TestLightsoftAgentStillCannotChangeProjectAccess(t *testing.T) {
	f := newAgentPrivateProjectFixture(t)
	task := f.run(t, f.agent, f.owner, "running")

	var private ProjectResponse
	createProjectAsAgentRun(t, f.agent, task, map[string]any{"title": f.marker + " private", "visibility": "private"}).
		Want(http.StatusCreated).JSON(&private)
	var public ProjectResponse
	createProjectAsAgentRun(t, f.agent, task, map[string]any{"title": f.marker + " public"}).
		Want(http.StatusCreated).JSON(&public)

	update := func(projectID string, body map[string]any) *testutil.Response {
		req := asAgentRun(withURLParam(newRequest(http.MethodPut, "/api/projects/"+projectID, body), "id", projectID), f.agent, task)
		return testutil.Call(t, testHandler.UpdateProject, req)
	}
	visibility := func(projectID string) string {
		var v string
		if err := testPool.QueryRow(context.Background(), `SELECT visibility FROM project WHERE id = $1`, projectID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	t.Run("make a workspace project private", func(t *testing.T) {
		update(public.ID, map[string]any{"visibility": "private"}).Want(http.StatusForbidden)
		if visibility(public.ID) != projectaccess.VisibilityWorkspace {
			t.Fatal("refused update changed visibility")
		}
	})
	t.Run("make the private project workspace-visible", func(t *testing.T) {
		update(private.ID, map[string]any{"visibility": "workspace"}).Want(http.StatusForbidden)
		if visibility(private.ID) != projectaccess.VisibilityPrivate {
			t.Fatal("refused update changed visibility")
		}
	})
	t.Run("change the private project's lead", func(t *testing.T) {
		update(private.ID, map[string]any{"lead_type": "member", "lead_id": f.owner}).Want(http.StatusForbidden)
	})
	t.Run("add a member", func(t *testing.T) {
		req := asAgentRun(withURLParam(newRequest(http.MethodPost, "/api/projects/"+private.ID+"/members",
			map[string]any{"user_ids": []string{f.other}}), "id", private.ID), f.agent, task)
		testutil.Call(t, testHandler.AddProjectMembers, req).Want(http.StatusForbidden)
		if projectMemberIDs(t, private.ID)[f.other] {
			t.Fatal("refused add still added the member")
		}
	})
	t.Run("remove a member", func(t *testing.T) {
		addProjectMemberRow(t, private.ID, f.other)
		req := asAgentRun(withURLParams(newRequest(http.MethodDelete, "/api/projects/"+private.ID+"/members/"+f.other, nil),
			"id", private.ID, "userId", f.other), f.agent, task)
		testutil.Call(t, testHandler.RemoveProjectMember, req).Want(http.StatusForbidden)
		if !projectMemberIDs(t, private.ID)[f.other] {
			t.Fatal("refused remove still removed the member")
		}
	})
}

// A person creating a private project is unaffected: the members they name
// and they themselves are added, as upstream.
func TestLightsoftHumanPrivateProjectCreateUnchanged(t *testing.T) {
	f := newAgentPrivateProjectFixture(t)
	var project ProjectResponse
	testutil.Call(t, testHandler.CreateProject, asUser(newRequest(http.MethodPost, "/api/projects", map[string]any{
		"title":      f.marker + " human private",
		"visibility": "private",
		"member_ids": []string{f.other},
	}), f.owner)).Want(http.StatusCreated).JSON(&project)
	members := projectMemberIDs(t, project.ID)
	if len(members) != 2 || !members[f.owner] || !members[f.other] {
		t.Fatalf("members = %v, want the creator and the named member", members)
	}
	if project.CreatorType == nil || *project.CreatorType != "member" || project.CreatorID == nil || *project.CreatorID != f.owner {
		t.Fatalf("creator = %v/%v, want member %s", project.CreatorType, project.CreatorID, f.owner)
	}
}
