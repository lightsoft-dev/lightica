/**
 * Lightsoft fork (LIGH-834): what the "Add task" Shortcuts action attaches to
 * the issue it creates.
 *
 * The action is native Swift (`native/LighticaQuickAddCore.swift`) and runs
 * without the JS runtime, so everything it needs is persisted here as one JSON
 * document in the Keychain under QUICK_ADD_STORAGE_KEY. The Swift side decodes
 * the same shape; `config.test.ts` and `native/test.sh` pin the two together.
 *
 * Defaults are per workspace because project and assignee ids only resolve in
 * the workspace they came from. The action targets the workspace the app last
 * had open (the slug `data/workspace-store.ts` persists).
 */
import type { IssueAssigneeType, IssueStatus } from "@multica/core/types";

export const QUICK_ADD_STORAGE_KEY = "lightica_quick_add";

export interface QuickAddDefaults {
  projectId: string | null;
  status: IssueStatus;
  assigneeType: IssueAssigneeType | null;
  assigneeId: string | null;
}

export interface QuickAddConfig {
  version: 1;
  apiUrl: string;
  /** Extra request headers the server's access proxy requires, if any. */
  headers: Record<string, string>;
  workspaces: Record<string, QuickAddDefaults>;
}

export const FALLBACK_DEFAULTS: QuickAddDefaults = {
  projectId: null,
  status: "todo",
  assigneeType: null,
  assigneeId: null,
};

const ASSIGNEE_TYPES: readonly string[] = ["member", "agent", "squad"];

function parseDefaults(value: unknown): QuickAddDefaults | null {
  if (typeof value !== "object" || value === null) return null;
  const raw = value as Record<string, unknown>;
  const assigneeType =
    typeof raw.assigneeType === "string" && ASSIGNEE_TYPES.includes(raw.assigneeType)
      ? (raw.assigneeType as IssueAssigneeType)
      : null;
  const assigneeId = typeof raw.assigneeId === "string" ? raw.assigneeId : null;
  const assigned = assigneeType !== null && assigneeId !== null;
  return {
    projectId: typeof raw.projectId === "string" ? raw.projectId : null,
    status:
      typeof raw.status === "string" && raw.status
        ? (raw.status as IssueStatus)
        : FALLBACK_DEFAULTS.status,
    assigneeType: assigned ? assigneeType : null,
    assigneeId: assigned ? assigneeId : null,
  };
}

/** Decodes the stored document; anything unreadable starts over empty. */
export function parseQuickAddConfig(
  json: string | null,
  apiUrl: string,
  headers: Record<string, string> = {},
): QuickAddConfig {
  const empty: QuickAddConfig = { version: 1, apiUrl, headers, workspaces: {} };
  if (!json) return empty;
  let raw: unknown;
  try {
    raw = JSON.parse(json);
  } catch {
    return empty;
  }
  if (typeof raw !== "object" || raw === null) return empty;
  const doc = raw as Record<string, unknown>;
  if (doc.version !== 1 || typeof doc.workspaces !== "object" || doc.workspaces === null) {
    return empty;
  }
  const workspaces: Record<string, QuickAddDefaults> = {};
  for (const [slug, value] of Object.entries(doc.workspaces)) {
    const defaults = parseDefaults(value);
    if (defaults) workspaces[slug] = defaults;
  }
  // The URL and headers always follow the running build, never the stored copy.
  return { version: 1, apiUrl, headers, workspaces };
}

interface Named {
  id: string;
  archived_at?: string | null;
}

/**
 * First-run defaults for a workspace: the project and agent this build names
 * (EXPO_PUBLIC_QUICK_ADD_DEFAULT_PROJECT / _AGENT), in the Todo status. A name
 * that matches nothing live in this workspace is left unset.
 */
export function seedQuickAddDefaults(input: {
  projects: (Named & { title: string })[];
  agents: (Named & { name: string })[];
  projectName?: string;
  agentName?: string;
}): QuickAddDefaults {
  const live = <T extends Named>(items: T[]) => items.filter((item) => !item.archived_at);
  const project = input.projectName
    ? live(input.projects).find((p) => p.title === input.projectName)
    : undefined;
  const agent = input.agentName
    ? live(input.agents).find((a) => a.name === input.agentName)
    : undefined;
  return {
    ...FALLBACK_DEFAULTS,
    projectId: project?.id ?? null,
    assigneeType: agent ? "agent" : null,
    assigneeId: agent?.id ?? null,
  };
}
