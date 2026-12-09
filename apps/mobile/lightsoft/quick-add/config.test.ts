// @vitest-environment node
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { describe, expect, it } from "vitest";
import {
  FALLBACK_DEFAULTS,
  QUICK_ADD_STORAGE_KEY,
  parseQuickAddConfig,
  seedQuickAddDefaults,
} from "./config";

const API = "https://api.example.test";

describe("parseQuickAddConfig", () => {
  it("starts empty for missing, malformed or foreign documents", () => {
    const empty = { version: 1, apiUrl: API, headers: {}, workspaces: {} };
    expect(parseQuickAddConfig(null, API)).toEqual(empty);
    expect(parseQuickAddConfig("{", API)).toEqual(empty);
    expect(parseQuickAddConfig('{"version":2,"workspaces":{}}', API)).toEqual(empty);
  });

  it("keeps stored defaults and takes the API URL from the running build", () => {
    const stored = JSON.stringify({
      version: 1,
      apiUrl: "https://old.example.test",
      headers: { "X-Proxy": "old" },
      workspaces: {
        acme: { projectId: "p1", status: "backlog", assigneeType: "agent", assigneeId: "a1" },
      },
    });
    expect(parseQuickAddConfig(stored, API, { "X-Proxy": "1" })).toEqual({
      version: 1,
      apiUrl: API,
      headers: { "X-Proxy": "1" },
      workspaces: {
        acme: { projectId: "p1", status: "backlog", assigneeType: "agent", assigneeId: "a1" },
      },
    });
  });

  it("drops half an assignee and fills a missing status", () => {
    const stored = JSON.stringify({
      version: 1,
      workspaces: { acme: { assigneeType: "agent" }, other: { assigneeType: "robot", assigneeId: "x" } },
    });
    const config = parseQuickAddConfig(stored, API);
    expect(config.workspaces.acme).toEqual(FALLBACK_DEFAULTS);
    expect(config.workspaces.other).toEqual(FALLBACK_DEFAULTS);
  });
});

describe("seedQuickAddDefaults", () => {
  const projects = [
    { id: "p-old", title: "Tasks", archived_at: "2026-01-01T00:00:00Z" },
    { id: "p1", title: "Tasks" },
    { id: "p2", title: "Other" },
  ];
  const agents = [{ id: "a1", name: "lead" }];

  it("picks the named live project and agent in Todo", () => {
    expect(
      seedQuickAddDefaults({ projects, agents, projectName: "Tasks", agentName: "lead" }),
    ).toEqual({ projectId: "p1", status: "todo", assigneeType: "agent", assigneeId: "a1" });
  });

  it("leaves unmatched or unnamed defaults unset", () => {
    expect(seedQuickAddDefaults({ projects, agents, projectName: "Nope" })).toEqual(
      FALLBACK_DEFAULTS,
    );
  });
});

describe("native contract", () => {
  const swift = readFileSync(join(__dirname, "native", "LighticaQuickAddCore.swift"), "utf8");

  it("reads the keys this app writes", () => {
    expect(swift).toContain(`"${QUICK_ADD_STORAGE_KEY}"`);
    for (const file of ["../../data/secure-storage.ts", "../../data/workspace-store.ts"]) {
      const key = /_KEY = "([^"]+)"/.exec(readFileSync(join(__dirname, file), "utf8"))?.[1];
      expect(key && swift.includes(`"${key}"`)).toBe(true);
    }
  });

  it("looks items up the way expo-secure-store stores them", () => {
    // The action reads the Keychain directly: generic passwords whose account
    // is the key and whose service is "app" plus the no-auth suffix.
    const require = createRequire(import.meta.url);
    const module = readFileSync(
      join(dirname(require.resolve("expo-secure-store/package.json")), "ios", "SecureStoreModule.swift"),
      "utf8",
    );
    expect(module).toContain('options.keychainService ?? "app"');
    expect(module).toContain('"no-auth"');
    expect(module).toContain("kSecAttrAccount as String: encodedKey");
    expect(swift).toContain('"app:no-auth"');
  });
});
