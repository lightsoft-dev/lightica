import type { RuntimeModel, TaskUsage } from "../../types";

// Lightsoft fork (LIGH-845): readable model names for an agent's configured
// model and for the model a run actually used.
//
// Claude Code accepts family aliases (`opus`, `sonnet`, `opus[1m]`) that it
// resolves to the newest model of that family at launch. The daemon's catalog
// is keyed by the resolved id (`claude-opus-5-5`), so an alias never matches a
// catalog row by itself; resolveClaudeAliasEntry finds the row the alias runs.

const CONTEXT_WINDOW_TAG = /\[[1-9]\d*[km]\]$/;
const ALIAS = /^([a-z]+)(\[[1-9]\d*[km]\])?$/;
const CLAUDE_ID = /^claude-([a-z]+)-(.+)$/;
// Dated snapshot suffixes (claude-haiku-4-5-20251001) are not version digits.
const DATE_SEGMENT = /^\d{8}$/;

function stripTag(id: string): string {
  return id.replace(CONTEXT_WINDOW_TAG, "");
}

function claudeVersion(rest: string): number[] | null {
  const parts = rest.split("-").filter((p) => !DATE_SEGMENT.test(p));
  if (parts.length === 0 || parts.some((p) => !/^\d+$/.test(p))) return null;
  return parts.map(Number);
}

function compareVersions(a: number[], b: number[]): number {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const diff = (a[i] ?? 0) - (b[i] ?? 0);
    if (diff !== 0) return diff;
  }
  return 0;
}

/** Whether `model` is a bare Claude Code family alias such as `opus`. */
export function isClaudeAlias(model: string): boolean {
  return ALIAS.test(model.trim());
}

/**
 * The catalog row a Claude family alias runs: the newest model of that family,
 * keeping the alias's context-window tag when the catalog lists that variant.
 * Undefined for anything that is not an alias, or a family the catalog lacks.
 */
export function resolveClaudeAliasEntry(
  models: readonly RuntimeModel[],
  model: string,
): RuntimeModel | undefined {
  const match = ALIAS.exec(model.trim());
  if (!match) return undefined;
  const [, family, tag = ""] = match;
  let best: { entry: RuntimeModel; version: number[] } | undefined;
  for (const entry of models) {
    const id = CLAUDE_ID.exec(stripTag(entry.id));
    if (!id || id[1] !== family || entry.id !== stripTag(entry.id)) continue;
    const version = claudeVersion(id[2] ?? "");
    if (!version) continue;
    if (!best || compareVersions(version, best.version) > 0) best = { entry, version };
  }
  if (!best) return undefined;
  if (tag) {
    const tagged = models.find((m) => m.id === `${best.entry.id}${tag}`);
    if (tagged) return tagged;
  }
  return best.entry;
}

/**
 * `claude-opus-5-5` → `Opus 5.5`, `claude-opus-5[1m]` → `Opus 5 (1M)`. Ids that
 * are not Claude model ids come back unchanged.
 */
export function prettyModelId(id: string): string {
  const trimmed = id.trim();
  const tag = CONTEXT_WINDOW_TAG.exec(trimmed)?.[0] ?? "";
  const match = CLAUDE_ID.exec(stripTag(trimmed));
  if (!match) return trimmed;
  const [, family = "", rest = ""] = match;
  const version = claudeVersion(rest);
  if (!version) return trimmed;
  const name = `${family.charAt(0).toUpperCase()}${family.slice(1)} ${version.join(".")}`;
  return tag ? `${name} (${tag.slice(1, -1).toUpperCase()})` : name;
}

export interface ModelName {
  /** What to show: the catalog label, or a readable form of the id. */
  label: string;
  /** The model id this resolves to, when known. */
  resolvedId: string | null;
  /** The value is a family alias that follows the newest model. */
  alias: boolean;
  /** The catalog row, for effort labels. */
  entry: RuntimeModel | undefined;
}

/** A readable name for a configured model value (never empty). */
export function describeModel(models: readonly RuntimeModel[], model: string): ModelName {
  const value = model.trim();
  const exact = models.find((m) => m.id === value);
  if (exact) return { label: exact.label || prettyModelId(exact.id), resolvedId: exact.id, alias: false, entry: exact };
  if (isClaudeAlias(value)) {
    const entry = resolveClaudeAliasEntry(models, value);
    if (entry) return { label: entry.label || prettyModelId(entry.id), resolvedId: entry.id, alias: true, entry };
    return { label: value, resolvedId: null, alias: true, entry: undefined };
  }
  return { label: prettyModelId(value), resolvedId: null, alias: false, entry: undefined };
}

/**
 * The model the runtime picks when the agent names none, when the catalog can
 * say: Claude's catalog marks the row its CLI resolves `default` to. Codex and
 * omp read their default from local config the catalog cannot see.
 */
export function runtimeDefaultModel(
  models: readonly RuntimeModel[],
  provider: string,
): RuntimeModel | undefined {
  if (provider !== "claude") return undefined;
  return models.find((m) => m.default);
}

/**
 * The label for an effort value: the model's own, else any catalog row's
 * (one CLI labels a level the same on every model), else the raw value.
 */
export function effortLabel(
  entry: RuntimeModel | undefined,
  level: string,
  models: readonly RuntimeModel[] = [],
): string {
  for (const row of entry ? [entry, ...models] : models) {
    const found = row.thinking?.supported_levels.find((l) => l.value === level);
    if (found) return found.label;
  }
  return level;
}

/**
 * The model that did a run's work: the one with the most tokens. Claude Code
 * spends a few tokens on a small model for housekeeping, so a run can list
 * more than one.
 */
export function dominantUsageModel(usage: readonly TaskUsage[] | undefined): string | null {
  if (!usage || usage.length === 0) return null;
  const totals = new Map<string, number>();
  for (const row of usage) {
    if (!row.model) continue;
    const tokens = row.input_tokens + row.output_tokens + row.cache_read_tokens + row.cache_write_tokens;
    totals.set(row.model, (totals.get(row.model) ?? 0) + tokens);
  }
  let best: string | null = null;
  let bestTokens = -1;
  for (const [model, tokens] of totals) {
    if (tokens > bestTokens) {
      best = model;
      bestTokens = tokens;
    }
  }
  return best;
}
