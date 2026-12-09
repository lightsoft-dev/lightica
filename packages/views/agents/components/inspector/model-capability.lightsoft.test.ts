// @vitest-environment node
import { describe, expect, it } from "vitest";
import type { RuntimeModel } from "@multica/core/types";
import { findModelCapabilityEntry } from "./model-capability";

// Lightsoft (LIGH-845): an agent on a Claude family alias keeps its effort row.
const CLAUDE: RuntimeModel[] = [
  { id: "claude-opus-5", label: "Opus 5" },
  {
    id: "claude-opus-5-5",
    label: "Opus 5.5",
    thinking: { supported_levels: [{ value: "high", label: "High" }] },
  },
];

describe("findModelCapabilityEntry with a Claude alias", () => {
  it("uses the newest model of the alias's family", () => {
    expect(findModelCapabilityEntry(CLAUDE, "opus", "claude")?.id).toBe("claude-opus-5-5");
  });

  it("leaves other providers' lookups exact", () => {
    expect(findModelCapabilityEntry(CLAUDE, "opus", "pi")).toBeUndefined();
  });
});
