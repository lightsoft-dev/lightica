"use client";

import { useQuery } from "@tanstack/react-query";
import type { Agent, AgentRuntime } from "@multica/core/types";
import { useAuthStore } from "@multica/core/auth";
import { isRuntimeUsableForUser, runtimeModelsOptions } from "@multica/core/runtimes";
import { TruncatedTooltip } from "@multica/ui/components/common/truncated-tooltip";
import { agentModelSummary } from "./labels";

/**
 * Lightsoft fork (LIGH-845): the agents list's model column — the configured
 * model by name (an alias shows the model it runs now) and its effort. Reads
 * the same runtime catalog the inspector's model picker does, once per runtime.
 */
export function AgentModelCell({
  agent,
  runtime,
}: {
  agent: Agent;
  runtime: AgentRuntime | null;
}) {
  const currentUserId = useAuthStore((s) => s.user?.id ?? null);
  const canDiscover =
    !!runtime &&
    runtime.status === "online" &&
    runtime.provider !== "qoder_cloud" &&
    isRuntimeUsableForUser(runtime, currentUserId);
  const { data } = useQuery(runtimeModelsOptions(canDiscover ? agent.runtime_id : null));
  const summary = agentModelSummary({
    models: data?.models ?? [],
    provider: runtime?.provider ?? "",
    model: agent.model ?? "",
    thinkingLevel: agent.thinking_level ?? "",
  });
  return (
    <TruncatedTooltip content={summary.title}>
      <span className="flex min-w-0 items-baseline gap-1">
        <span className="min-w-0 truncate">{summary.model}</span>
        <span className="shrink-0 text-muted-foreground">· {summary.effort}</span>
      </span>
    </TruncatedTooltip>
  );
}
