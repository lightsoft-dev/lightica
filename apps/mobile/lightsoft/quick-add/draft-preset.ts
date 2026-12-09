/**
 * Lightsoft fork (LIGH-834): the "Add Task" shortcut opens the new-issue
 * screen with `?quick_add=1` (`native/LighticaQuickAddIntent.swift`). The
 * screen then starts from this workspace's quick-add defaults instead of its
 * usual empty draft; every value stays editable.
 */
import { useEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import type { Project } from "@multica/core/types";
import type { AssigneeValue } from "@/components/issue/pickers/assignee-picker-body";
import { projectListOptions } from "@/data/queries/projects";
import { useNewIssueDraftStore } from "@/data/stores/new-issue-draft-store";
import { useWorkspaceStore } from "@/data/workspace-store";
import type { QuickAddDefaults } from "./config";
import { useQuickAddDefaults, useQuickAddStore } from "./store";

export const QUICK_ADD_PARAM = "quick_add";

/** The assignee the defaults name, or null when they leave it unassigned. */
export function presetAssignee(defaults: QuickAddDefaults): AssigneeValue {
  return defaults.assigneeType && defaults.assigneeId
    ? { type: defaults.assigneeType, id: defaults.assigneeId }
    : null;
}

/** The default project, or null when unset or no longer in the list. */
export function presetProject(defaults: QuickAddDefaults, projects: Project[]): Project | null {
  return projects.find((p) => p.id === defaults.projectId) ?? null;
}

/**
 * Applies the defaults to the new-issue draft once. Call it after the
 * screen's own draft reset so the reset does not wipe them. It also waits for
 * the workspace id: on a cold start the workspace layout resets the draft when
 * the id first resolves, after this screen has mounted. The project then waits
 * for the project list.
 */
export function useQuickAddDraftPreset(enabled: boolean) {
  const wsId = useWorkspaceStore((s) => s.currentWorkspaceId);
  const slug = useWorkspaceStore((s) => s.currentWorkspaceSlug);
  const defaults = useQuickAddDefaults(enabled && wsId ? slug : null);
  const needsProject = !!defaults?.projectId;
  const { data: projects } = useQuery({ ...projectListOptions(wsId), enabled: needsProject });
  const applied = useRef({ fields: false, project: false });

  useEffect(() => {
    if (enabled) void useQuickAddStore.getState().load();
  }, [enabled]);

  useEffect(() => {
    if (!defaults || applied.current.fields) return;
    applied.current.fields = true;
    const draft = useNewIssueDraftStore.getState();
    draft.setStatus(defaults.status);
    draft.setAssignee(presetAssignee(defaults));
  }, [defaults]);

  useEffect(() => {
    if (!defaults || !needsProject || !projects || applied.current.project) return;
    applied.current.project = true;
    useNewIssueDraftStore.getState().setProject(presetProject(defaults, projects));
  }, [defaults, needsProject, projects]);
}
