// @vitest-environment node
import { describe, expect, it } from "vitest";
import {
  formatRoutineTime,
  isRoutineNotificationId,
  newRoutineId,
  parseRoutines,
  removeRoutine,
  routineNotificationId,
  routineNotificationPlan,
  serializeRoutines,
  upsertRoutine,
  type Routine,
} from "./config";

const walk: Routine = { id: "a", title: "Walk", hour: 18, minute: 30, enabled: true };
const water: Routine = { id: "b", title: "Water", hour: 7, minute: 5, enabled: false };

describe("parseRoutines", () => {
  it("round-trips the stored document, earliest first", () => {
    expect(parseRoutines(serializeRoutines([walk, water]))).toEqual([water, walk]);
  });

  it.each([null, undefined, "", "not json", "null", "{}", '{"routines":"x"}'])(
    "reads %j as an empty list",
    (json) => {
      expect(parseRoutines(json)).toEqual([]);
    },
  );

  it("drops entries it cannot schedule", () => {
    const json = JSON.stringify({
      version: 1,
      routines: [
        walk,
        { ...walk, id: "" },
        { ...walk, id: "c", title: "  " },
        { ...walk, id: "d", hour: 24 },
        { ...walk, id: "e", minute: 7.5 },
        { ...walk, id: "f", enabled: "yes" },
        "junk",
      ],
    });
    expect(parseRoutines(json)).toEqual([walk]);
  });
});

describe("list edits", () => {
  it("adds, replaces and trims by id", () => {
    const added = upsertRoutine([walk], { ...water, title: "  Water  " });
    expect(added).toEqual([water, walk]);
    expect(upsertRoutine(added, { ...walk, hour: 6 })).toEqual([
      { ...walk, hour: 6 },
      water,
    ]);
  });

  it("removes by id", () => {
    expect(removeRoutine([walk, water], "a")).toEqual([water]);
  });
});

describe("notifications", () => {
  it("formats a 24-hour time", () => {
    expect(formatRoutineTime(7, 5)).toBe("07:05");
    expect(formatRoutineTime(23, 59)).toBe("23:59");
  });

  it("plans one daily notification per enabled routine", () => {
    expect(routineNotificationPlan([walk, water])).toEqual([
      { identifier: "lightica-routine:a", title: "Walk", routineId: "a", hour: 18, minute: 30 },
    ]);
  });

  it("recognises only its own identifiers", () => {
    expect(isRoutineNotificationId(routineNotificationId("x"))).toBe(true);
    expect(isRoutineNotificationId("some-other-notification")).toBe(false);
  });

  it("makes distinct ids", () => {
    expect(newRoutineId(1)).not.toBe(newRoutineId(1));
  });
});
