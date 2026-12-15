// @vitest-environment node
import { readFileSync } from "node:fs";
import path from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";

const store = vi.hoisted(() => ({
  currentWorkspaceSlug: null as string | null,
  restoreSlug: vi.fn<() => Promise<string | null>>(),
}));

vi.mock("@/data/workspace-store", () => ({
  useWorkspaceStore: { getState: () => store },
}));
vi.mock("expo-secure-store", () => ({ AFTER_FIRST_UNLOCK: 0 }));
vi.mock("@/data/queries/projects", () => ({ projectListOptions: vi.fn() }));
vi.mock("@/data/stores/new-issue-draft-store", () => ({ useNewIssueDraftStore: vi.fn() }));

const { NEW_TASK_LINK_PATH, isNewTaskLink, newTaskRoute, redirectSystemPath } = await import(
  "./link"
);

describe("isNewTaskLink", () => {
  it("matches the widget link under any scheme", () => {
    expect(isNewTaskLink("dev.lightsoft.lightica.mobile://new-task")).toBe(true);
    expect(isNewTaskLink("multica://new-task/")).toBe(true);
    expect(isNewTaskLink("/new-task")).toBe(true);
    expect(isNewTaskLink("new-task?source=widget")).toBe(true);
  });

  it("leaves workspace routes alone", () => {
    expect(isNewTaskLink("dev.lightsoft.lightica.mobile://acme/new-issue?quick_add=1")).toBe(false);
    expect(isNewTaskLink("multica://new-task/inbox")).toBe(false);
    expect(isNewTaskLink("multica://acme/new-task")).toBe(false);
    expect(isNewTaskLink("/")).toBe(false);
  });
});

describe("newTaskRoute", () => {
  it("is the link the Add Task shortcut opens", () => {
    expect(newTaskRoute("acme")).toBe("/acme/new-issue?quick_add=1");
  });

  it("falls back to the entry route without a workspace", () => {
    expect(newTaskRoute(null)).toBe("/");
    expect(newTaskRoute("")).toBe("/");
  });
});

describe("redirectSystemPath", () => {
  beforeEach(() => {
    store.currentWorkspaceSlug = null;
    store.restoreSlug.mockReset();
  });

  it("passes other links through", async () => {
    const path = "multica://acme/issue/ACME-1";
    await expect(redirectSystemPath({ path, initial: true })).resolves.toBe(path);
    expect(store.restoreSlug).not.toHaveBeenCalled();
  });

  it("uses the open workspace while the app is running", async () => {
    store.currentWorkspaceSlug = "acme";
    await expect(redirectSystemPath({ path: "x://new-task", initial: false })).resolves.toBe(
      "/acme/new-issue?quick_add=1",
    );
    expect(store.restoreSlug).not.toHaveBeenCalled();
  });

  it("reads the stored workspace on a cold start", async () => {
    store.restoreSlug.mockResolvedValue("acme");
    await expect(redirectSystemPath({ path: "x://new-task", initial: true })).resolves.toBe(
      "/acme/new-issue?quick_add=1",
    );
  });

  it("opens the entry route when the workspace cannot be read", async () => {
    store.restoreSlug.mockRejectedValue(new Error("keychain locked"));
    await expect(redirectSystemPath({ path: "x://new-task", initial: true })).resolves.toBe("/");
  });
});

describe("widget source", () => {
  it("opens the path this module recognises", () => {
    const swift = readFileSync(path.join(__dirname, "native", "LighticaControlIntent.swift"), "utf8");
    expect(swift).toContain(`static let path = "${NEW_TASK_LINK_PATH}"`);
  });
});
