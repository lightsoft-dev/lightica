import type { RuntimeModel } from "@multica/core/types";
import {
  describeModel,
  effortLabel,
  runtimeDefaultModel,
} from "@multica/core/lightsoft/run-models";

// Lightsoft fork (LIGH-845): display text for an agent's model and effort.
// Team-only copy is Korean, like the other packages/views/lightsoft screens.

export const RUNTIME_DEFAULT = "런타임 기본값";
export const EFFORT_DEFAULT_SHORT = "기본";

export interface ModelText {
  label: string;
  /** Tooltip text: the label plus the id that actually ships. */
  title: string;
}

/**
 * The model picker's trigger: the catalog name instead of the raw id, the
 * alias it follows (`Opus 5.5 (opus)`), and for an empty value the model a
 * Claude runtime falls back to. Claude Code is the one runtime whose catalog
 * marks its real default; other runtimes keep the plain default text.
 */
export function modelTriggerText(
  models: readonly RuntimeModel[],
  value: string,
  defaultText: string,
): ModelText {
  if (!value) {
    const fallback = models.find((m) => m.default && m.id.startsWith("claude-"));
    if (!fallback) return { label: defaultText, title: defaultText };
    return {
      label: `${defaultText} · ${fallback.label}`,
      title: `${defaultText} · ${fallback.id}`,
    };
  }
  const name = describeModel(models, value);
  const label = name.alias && name.resolvedId ? `${name.label} (${value})` : name.label;
  const id = name.resolvedId ?? value;
  return { label, title: id === label ? label : `${label} · ${id}` };
}

export interface AgentModelSummary {
  model: string;
  effort: string;
  title: string;
}

/** One line for an agent's configured model and effort, e.g. `Opus 5.5 · 기본`. */
export function agentModelSummary({
  models,
  provider,
  model,
  thinkingLevel,
}: {
  models: readonly RuntimeModel[];
  provider: string;
  model: string;
  thinkingLevel: string;
}): AgentModelSummary {
  let modelText: string;
  let modelTitle: string;
  let entry: RuntimeModel | undefined;
  if (model) {
    const name = describeModel(models, model);
    entry = name.entry;
    modelText = name.label;
    modelTitle = name.resolvedId && name.resolvedId !== model
      ? `${model} → ${name.resolvedId}`
      : model;
  } else {
    entry = runtimeDefaultModel(models, provider);
    modelText = entry ? `${RUNTIME_DEFAULT} (${entry.label})` : RUNTIME_DEFAULT;
    modelTitle = entry ? `${RUNTIME_DEFAULT} → ${entry.id}` : RUNTIME_DEFAULT;
  }
  const effort = thinkingLevel ? effortLabel(entry, thinkingLevel, models) : EFFORT_DEFAULT_SHORT;
  const effortTitle = thinkingLevel ? effort : RUNTIME_DEFAULT;
  return {
    model: modelText,
    effort,
    title: `모델: ${modelTitle} · effort: ${effortTitle}`,
  };
}
