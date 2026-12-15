// @vitest-environment node
import { describe, expect, it } from "vitest";
import type { RuntimeModel, TaskUsage } from "../../types";
import {
  describeModel,
  dominantUsageModel,
  effortLabel,
  prettyModelId,
  resolveClaudeAliasEntry,
  runtimeDefaultModel,
} from "./model-names";

const levels = [
  { value: "low", label: "Low" },
  { value: "xhigh", label: "Extra high" },
];

// Shape of a Claude Code 2.1.340 catalog after the daemon keys it by resolved id.
const CLAUDE: RuntimeModel[] = [
  { id: "claude-opus-5-5", label: "Opus 5.5", default: true, thinking: { supported_levels: levels } },
  { id: "claude-fable-5-2", label: "Fable 5.2" },
  { id: "claude-sonnet-5-5", label: "Sonnet 5.5" },
  { id: "claude-haiku-5-5", label: "Haiku 5.5" },
  { id: "claude-haiku-4-5-20251001", label: "Haiku 4.5" },
  { id: "claude-opus-5", label: "Opus 5" },
  { id: "claude-opus-5[1m]", label: "Opus 5 (1M context)" },
  { id: "claude-opus-4-8", label: "Opus 4.8" },
];

function usage(model: string, tokens: number): TaskUsage {
  return { model, input_tokens: tokens, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 };
}

describe("resolveClaudeAliasEntry", () => {
  it("resolves a family alias to the newest model of that family", () => {
    expect(resolveClaudeAliasEntry(CLAUDE, "opus")?.id).toBe("claude-opus-5-5");
    expect(resolveClaudeAliasEntry(CLAUDE, "haiku")?.id).toBe("claude-haiku-5-5");
  });

  it("keeps the context-window tag when the catalog lists that variant", () => {
    const withTagged = [...CLAUDE, { id: "claude-opus-5-5[1m]", label: "Opus 5.5 (1M context)" }];
    expect(resolveClaudeAliasEntry(withTagged, "opus[1m]")?.id).toBe("claude-opus-5-5[1m]");
    expect(resolveClaudeAliasEntry(CLAUDE, "opus[1m]")?.id).toBe("claude-opus-5-5");
  });

  it("ignores full ids and unknown families", () => {
    expect(resolveClaudeAliasEntry(CLAUDE, "claude-opus-5")).toBeUndefined();
    expect(resolveClaudeAliasEntry(CLAUDE, "opusplan")).toBeUndefined();
    expect(resolveClaudeAliasEntry([], "opus")).toBeUndefined();
  });
});

describe("prettyModelId", () => {
  it.each([
    ["claude-opus-5-5", "Opus 5.5"],
    ["claude-fable-5-2", "Fable 5.2"],
    ["claude-haiku-4-5-20251001", "Haiku 4.5"],
    ["claude-opus-5[1m]", "Opus 5 (1M)"],
    ["gpt-5.6-sol", "gpt-5.6-sol"],
    ["opus", "opus"],
  ])("%s → %s", (id, expected) => {
    expect(prettyModelId(id)).toBe(expected);
  });
});

describe("describeModel", () => {
  it("uses the catalog label for a listed id", () => {
    expect(describeModel(CLAUDE, "claude-fable-5-2")).toMatchObject({
      label: "Fable 5.2",
      resolvedId: "claude-fable-5-2",
      alias: false,
    });
  });

  it("names the model an alias runs", () => {
    expect(describeModel(CLAUDE, "opus")).toMatchObject({
      label: "Opus 5.5",
      resolvedId: "claude-opus-5-5",
      alias: true,
    });
  });

  it("falls back to the raw alias or a readable id without a catalog", () => {
    expect(describeModel([], "opus")).toMatchObject({ label: "opus", resolvedId: null, alias: true });
    expect(describeModel([], "claude-sonnet-5-5")).toMatchObject({ label: "Sonnet 5.5", resolvedId: null });
  });
});

describe("runtimeDefaultModel", () => {
  it("trusts the default row for Claude only", () => {
    expect(runtimeDefaultModel(CLAUDE, "claude")?.id).toBe("claude-opus-5-5");
    expect(runtimeDefaultModel(CLAUDE, "codex")).toBeUndefined();
  });
});

describe("effortLabel", () => {
  it("uses the model's own label and falls back to the raw value", () => {
    expect(effortLabel(CLAUDE[0], "xhigh")).toBe("Extra high");
    expect(effortLabel(undefined, "xhigh", CLAUDE)).toBe("Extra high");
    expect(effortLabel(undefined, "max")).toBe("max");
  });
});

describe("dominantUsageModel", () => {
  it("picks the model with the most tokens", () => {
    expect(
      dominantUsageModel([usage("claude-haiku-4-5-20251001", 900), usage("claude-opus-5-5", 120_000)]),
    ).toBe("claude-opus-5-5");
  });

  it("returns null when the run reported nothing", () => {
    expect(dominantUsageModel(undefined)).toBeNull();
    expect(dominantUsageModel([])).toBeNull();
  });
});
