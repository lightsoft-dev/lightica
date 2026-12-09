// @vitest-environment node
import { describe, expect, it } from "vitest";
import type { RuntimeModel } from "@multica/core/types";
import { agentModelSummary, modelTriggerText } from "./labels";

const CLAUDE: RuntimeModel[] = [
  {
    id: "claude-opus-5-5",
    label: "Opus 5.5",
    default: true,
    thinking: { supported_levels: [{ value: "xhigh", label: "Extra high" }] },
  },
  { id: "claude-sonnet-5-5", label: "Sonnet 5.5" },
];

describe("modelTriggerText", () => {
  it("shows an alias with the version it runs", () => {
    expect(modelTriggerText(CLAUDE, "opus", "Default")).toEqual({
      label: "Opus 5.5 (opus)",
      title: "Opus 5.5 (opus) · claude-opus-5-5",
    });
  });

  it("shows a listed id by its catalog name", () => {
    expect(modelTriggerText(CLAUDE, "claude-sonnet-5-5", "Default").label).toBe("Sonnet 5.5");
  });

  it("names Claude's default for an empty value, and only Claude's", () => {
    expect(modelTriggerText(CLAUDE, "", "Default").label).toBe("Default · Opus 5.5");
    expect(
      modelTriggerText([{ id: "gpt-5.6-sol", label: "GPT-5.6 Sol", default: true }], "", "Default").label,
    ).toBe("Default");
  });

  it("keeps an unknown value as typed", () => {
    expect(modelTriggerText([], "openrouter:known-model", "Default")).toEqual({
      label: "openrouter:known-model",
      title: "openrouter:known-model",
    });
  });
});

describe("agentModelSummary", () => {
  it("summarises an alias with its effort", () => {
    expect(
      agentModelSummary({ models: CLAUDE, provider: "claude", model: "opus", thinkingLevel: "xhigh" }),
    ).toEqual({
      model: "Opus 5.5",
      effort: "Extra high",
      title: "모델: opus → claude-opus-5-5 · effort: Extra high",
    });
  });

  it("says when both values are the runtime's default", () => {
    expect(
      agentModelSummary({ models: CLAUDE, provider: "claude", model: "", thinkingLevel: "" }),
    ).toEqual({
      model: "런타임 기본값 (Opus 5.5)",
      effort: "기본",
      title: "모델: 런타임 기본값 → claude-opus-5-5 · effort: 런타임 기본값",
    });
    expect(
      agentModelSummary({ models: [], provider: "codex", model: "", thinkingLevel: "" }).model,
    ).toBe("런타임 기본값");
  });
});
