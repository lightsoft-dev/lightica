// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import type { Project } from "@multica/core/types";

vi.mock("expo-secure-store", () => ({
  AFTER_FIRST_UNLOCK: 0,
  getItemAsync: vi.fn(),
  setItemAsync: vi.fn(),
}));
vi.mock("@/data/queries/projects", () => ({ projectListOptions: vi.fn() }));
vi.mock("@/data/stores/new-issue-draft-store", () => ({ useNewIssueDraftStore: vi.fn() }));
vi.mock("@/data/workspace-store", () => ({ useWorkspaceStore: vi.fn() }));

const { presetAssignee, presetProject } = await import("./draft-preset");

const base = { projectId: null, status: "todo", assigneeType: null, assigneeId: null } as const;

describe("presetAssignee", () => {
  it("returns the stored assignee", () => {
    expect(presetAssignee({ ...base, assigneeType: "agent", assigneeId: "a1" })).toEqual({
      type: "agent",
      id: "a1",
    });
  });

  it("leaves the issue unassigned without one", () => {
    expect(presetAssignee(base)).toBeNull();
  });
});

describe("presetProject", () => {
  const projects = [{ id: "p1", title: "Todo" }, { id: "p2", title: "Other" }] as Project[];

  it("finds the stored project", () => {
    expect(presetProject({ ...base, projectId: "p2" }, projects)?.title).toBe("Other");
  });

  it("returns null for a project that no longer exists", () => {
    expect(presetProject({ ...base, projectId: "gone" }, projects)).toBeNull();
  });

  it("returns null when no project is set", () => {
    expect(presetProject(base, projects)).toBeNull();
  });
});
