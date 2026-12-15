package handler

// Lightsoft fork (LIGH-1372): an agent may create a private project for its
// owner, in a run its owner started.
//
// Upstream refuses every agent request that changes who can see a project
// (requireHumanProjectAccessActor): agents never grant access. This fork
// relaxes that for one operation, creating a private project, and only when
// the new project grants nobody anything they did not ask for:
//
//   - the request is a live agent run (task token) with a recorded
//     originator. The accountable user does not count: it names a human for
//     audit on runs no human authorized (owner_fallback, rule_owner), and
//     authorization reads only the originator;
//   - the originator owns the agent, so a member who triggers someone else's
//     agent gets the upstream refusal, whatever that agent's owner could do;
//   - the originator is a workspace member who could create the project
//     themselves (not a guest); the paid-feature and guest checks that follow
//     in CreateProject run for them as they do for a person;
//   - the originator is the only member, and the lead is nobody or the
//     originator.
//
// The project is then created for the originator: they are its only member,
// its access manager, and the member row's added_by. creator_type/creator_id
// still name the agent, so the stored project keeps both.
//
// Changing visibility, adding or removing members, and changing a private
// project's lead stay refused to every agent run, as upstream.

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/logger"
	"github.com/multica-ai/multica/server/internal/projectaccess"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const lightsoftAgentPrivateProjectDenied = "agents cannot change project access: "

// lightsoftPrivateProjectCreator returns the user a private project is created
// for. A person's request keeps userID. An agent run gets its originator when
// the rules above hold; otherwise it answers 403 (or 400 for a malformed
// member_ids) and returns false.
func (h *Handler) lightsoftPrivateProjectCreator(w http.ResponseWriter, r *http.Request, workspaceID, userID string, rawMemberIDs []string, leadType pgtype.Text, leadID pgtype.UUID) (string, bool) {
	actorType, agentID := h.resolveActor(r, userID, workspaceID)
	if actorType != "agent" {
		return userID, true
	}
	deny := func(reason string) (string, bool) {
		writeError(w, http.StatusForbidden, lightsoftAgentPrivateProjectDenied+reason)
		return "", false
	}
	const notOwnersRun = "an agent may create a private project only in a run its owner started"

	run, ok := h.taskRun(r)
	if !ok || !run.OriginatorID.Valid || !run.AgentOwnerID.Valid || run.AgentOwnerID != run.OriginatorID {
		return deny(notOwnersRun)
	}
	originator := run.OriginatorID
	ctx := r.Context()

	task, err := h.Queries.GetAgentTask(ctx, parseUUIDOrInvalid(r.Header.Get("X-Task-ID")))
	if errors.Is(err, pgx.ErrNoRows) {
		return deny(notOwnersRun)
	}
	if err != nil {
		if writeQueryCancellation(w, r, err) {
			return "", false
		}
		writeError(w, http.StatusInternalServerError, "failed to resolve agent run")
		return "", false
	}
	if isTerminalTaskStatus(task.Status) || uuidToString(task.AgentID) != agentID {
		return deny(notOwnersRun)
	}

	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{
		UserID:      originator,
		WorkspaceID: parseUUIDOrInvalid(workspaceID),
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && projectaccess.IsGuestRole(member.Role)) {
		return deny("the agent's owner cannot create projects in this workspace")
	}
	if err != nil {
		if writeQueryCancellation(w, r, err) {
			return "", false
		}
		writeError(w, http.StatusInternalServerError, "failed to resolve workspace member")
		return "", false
	}

	ids, ok := parseProjectMemberIDs(w, rawMemberIDs, "member_ids")
	if !ok {
		return "", false
	}
	for _, id := range ids {
		if id != originator {
			return deny("a private project an agent creates has the agent's owner as its only member")
		}
	}
	if leadType.Valid || leadID.Valid {
		if !leadType.Valid || leadType.String != "member" || leadID != originator {
			return deny("a private project an agent creates is led by the agent's owner or nobody")
		}
	}

	slog.Info("lightsoft: agent run creates a private project for its owner", append(logger.RequestAttrs(r),
		"agent_id", agentID, "task_id", uuidToString(task.ID), "originator_id", uuidToString(originator))...)
	return uuidToString(originator), true
}
