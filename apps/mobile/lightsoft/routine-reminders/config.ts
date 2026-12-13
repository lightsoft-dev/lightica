/**
 * Lightsoft fork (LIGH-1222): daily routine reminders — local notifications the
 * phone schedules itself, so they need no server, push certificate or network.
 *
 * The list lives on the device (Keychain via expo-secure-store, like the
 * quick-add defaults). The scheduled notifications are derived from it:
 * `scheduler.ts` cancels every notification this feature owns and schedules
 * one daily notification per enabled routine.
 *
 * Pure helpers only; this file must not import native modules (tests run in
 * Node).
 */

export const ROUTINE_STORAGE_KEY = "lightica.routine-reminders";

/** Prefix of every notification identifier this feature schedules. */
export const ROUTINE_NOTIFICATION_PREFIX = "lightica-routine:";

/**
 * iOS keeps at most 64 pending local notifications per app and silently drops
 * the rest. Each routine is one repeating notification, so stay well below.
 */
export const MAX_ROUTINES = 30;

export interface Routine {
  id: string;
  title: string;
  /** 0–23, device local time. */
  hour: number;
  /** 0–59. */
  minute: number;
  enabled: boolean;
}

interface StoredDocument {
  version: 1;
  routines: Routine[];
}

function isValidRoutine(value: unknown): value is Routine {
  if (!value || typeof value !== "object") return false;
  const r = value as Record<string, unknown>;
  return (
    typeof r.id === "string" &&
    r.id.length > 0 &&
    typeof r.title === "string" &&
    r.title.trim().length > 0 &&
    Number.isInteger(r.hour) &&
    (r.hour as number) >= 0 &&
    (r.hour as number) <= 23 &&
    Number.isInteger(r.minute) &&
    (r.minute as number) >= 0 &&
    (r.minute as number) <= 59 &&
    typeof r.enabled === "boolean"
  );
}

/** Reads the stored document; anything unreadable becomes an empty list. */
export function parseRoutines(json: string | null | undefined): Routine[] {
  if (!json) return [];
  try {
    const doc = JSON.parse(json) as Partial<StoredDocument> | null;
    if (!doc || !Array.isArray(doc.routines)) return [];
    return sortRoutines(
      doc.routines.filter(isValidRoutine).map((r) => ({
        id: r.id,
        title: r.title.trim(),
        hour: r.hour,
        minute: r.minute,
        enabled: r.enabled,
      })),
    );
  } catch {
    return [];
  }
}

export function serializeRoutines(routines: Routine[]): string {
  const doc: StoredDocument = { version: 1, routines };
  return JSON.stringify(doc);
}

/** Earliest first; same time ordered by title. */
export function sortRoutines(routines: Routine[]): Routine[] {
  return [...routines].sort(
    (a, b) => a.hour - b.hour || a.minute - b.minute || a.title.localeCompare(b.title),
  );
}

export function upsertRoutine(routines: Routine[], routine: Routine): Routine[] {
  const rest = routines.filter((r) => r.id !== routine.id);
  return sortRoutines([...rest, { ...routine, title: routine.title.trim() }]);
}

export function removeRoutine(routines: Routine[], id: string): Routine[] {
  return routines.filter((r) => r.id !== id);
}

/** "07:05" — 24-hour clock, matching how the time is stored. */
export function formatRoutineTime(hour: number, minute: number): string {
  return `${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}`;
}

export function newRoutineId(now: number = Date.now()): string {
  return `${now.toString(36)}${Math.random().toString(36).slice(2, 8)}`;
}

export function routineNotificationId(routineId: string): string {
  return `${ROUTINE_NOTIFICATION_PREFIX}${routineId}`;
}

export function isRoutineNotificationId(identifier: string): boolean {
  return identifier.startsWith(ROUTINE_NOTIFICATION_PREFIX);
}

/**
 * The notifications to schedule for a list: one daily notification per enabled
 * routine. Shaped like expo-notifications' request input, minus the trigger
 * type enum, which `scheduler.ts` adds.
 */
export function routineNotificationPlan(routines: Routine[]): {
  identifier: string;
  title: string;
  routineId: string;
  hour: number;
  minute: number;
}[] {
  return routines
    .filter((r) => r.enabled)
    .map((r) => ({
      identifier: routineNotificationId(r.id),
      title: r.title,
      routineId: r.id,
      hour: r.hour,
      minute: r.minute,
    }));
}
