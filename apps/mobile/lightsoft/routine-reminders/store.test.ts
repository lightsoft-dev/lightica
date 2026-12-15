// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Routine } from "./config";

const storage = new Map<string, string>();
vi.mock("expo-secure-store", () => ({
  getItemAsync: vi.fn(async (key: string) => storage.get(key) ?? null),
  setItemAsync: vi.fn(async (key: string, value: string) => {
    storage.set(key, value);
  }),
}));

const scheduled = new Map<string, { title: string; hour: number; minute: number }>();
let permission = { granted: true, status: "granted" };
vi.mock("expo-notifications", () => ({
  IosAuthorizationStatus: { PROVISIONAL: 3, EPHEMERAL: 4 },
  SchedulableTriggerInputTypes: { DAILY: "daily" },
  getPermissionsAsync: vi.fn(async () => permission),
  requestPermissionsAsync: vi.fn(async () => permission),
  setNotificationHandler: vi.fn(),
  getAllScheduledNotificationsAsync: vi.fn(async () =>
    [...scheduled.keys()].map((identifier) => ({ identifier })),
  ),
  cancelScheduledNotificationAsync: vi.fn(async (id: string) => {
    scheduled.delete(id);
  }),
  scheduleNotificationAsync: vi.fn(
    async (request: {
      identifier: string;
      content: { title: string };
      trigger: { type: string; hour: number; minute: number };
    }) => {
      // Let other queued work interleave, as the native bridge would.
      await new Promise((resolve) => setTimeout(resolve, 1));
      scheduled.set(request.identifier, {
        title: request.content.title,
        hour: request.trigger.hour,
        minute: request.trigger.minute,
      });
      return request.identifier;
    },
  ),
}));

const routine = (id: string, overrides: Partial<Routine> = {}): Routine => ({
  id,
  title: `Routine ${id}`,
  hour: 8,
  minute: 0,
  enabled: true,
  ...overrides,
});

async function freshStore() {
  vi.resetModules();
  return (await import("./store")).useRoutineStore;
}

beforeEach(() => {
  storage.clear();
  scheduled.clear();
  scheduled.set("someone-else", { title: "Not ours", hour: 1, minute: 1 });
  permission = { granted: true, status: "granted" };
});

describe("useRoutineStore", () => {
  it("stores the list and schedules enabled routines daily", async () => {
    const store = await freshStore();
    await store.getState().save(routine("a", { hour: 7, minute: 30 }));
    await store.getState().save(routine("b"));
    await store.getState().setEnabled("b", false);

    expect(scheduled.get("lightica-routine:a")).toEqual({ title: "Routine a", hour: 7, minute: 30 });
    expect(scheduled.has("lightica-routine:b")).toBe(false);
    expect(scheduled.has("someone-else")).toBe(true);

    const reloaded = await freshStore();
    expect((await reloaded.getState().load()).map((r) => r.id)).toEqual(["a", "b"]);
  });

  it("unschedules a removed routine", async () => {
    const store = await freshStore();
    await store.getState().save(routine("a"));
    await store.getState().remove("a");
    expect(scheduled.has("lightica-routine:a")).toBe(false);
  });

  it("only stores until notifications are allowed, then applies", async () => {
    permission = { granted: false, status: "undetermined" };
    const store = await freshStore();
    await store.getState().save(routine("a"));
    expect(scheduled.has("lightica-routine:a")).toBe(false);

    permission = { granted: true, status: "granted" };
    await store.getState().apply();
    expect(scheduled.has("lightica-routine:a")).toBe(true);
  });

  it("never leaves a stale schedule when changes overlap", async () => {
    const store = await freshStore();
    await store.getState().save(routine("a"));
    // A foreground re-apply starts, then the routine is removed mid-flight.
    const reapply = store.getState().apply();
    const removal = store.getState().remove("a");
    await Promise.all([reapply, removal]);
    expect(scheduled.has("lightica-routine:a")).toBe(false);
  });
});
