import { queryOptions } from "@tanstack/react-query";
import { api } from "../../api";
import { agentTasksKeys } from "../../agents/queries";
import type { AgentTask } from "../../types";
import { dominantUsageModel } from "./model-names";

// Lightsoft fork (LIGH-845): the model each recent run actually used, read
// from the per-run token usage the daemon reports (`include_usage=true`).

const RECENT_RUNS_LIMIT = 50;

export function agentRecentRunsOptions(wsId: string, agentId: string | null | undefined) {
  return queryOptions({
    // Under the agent's task-history key, so the task lifecycle and
    // task:usage events that refresh run history refresh this too.
    queryKey: [...agentTasksKeys.detail(wsId, agentId ?? ""), "lightsoft-run-models"] as const,
    queryFn: async ({ signal }) =>
      (
        await api.listAgentTasksPage(agentId ?? "", {
          limit: RECENT_RUNS_LIMIT,
          includeUsage: true,
          signal,
        })
      ).tasks,
    enabled: !!wsId && !!agentId,
    staleTime: 30_000,
  });
}

export interface RunModel {
  model: string;
  taskId: string;
  /** When the run finished, or started if it is still going. */
  at: string | null;
}

export function runModelOf(task: AgentTask): RunModel | null {
  const model = dominantUsageModel(task.usage);
  if (!model) return null;
  return { model, taskId: task.id, at: task.completed_at ?? task.started_at };
}

/** The newest run (the list is newest first) that reported a model. */
export function latestRunModel(
  tasks: readonly AgentTask[] | undefined,
  filter?: (task: AgentTask) => boolean,
): RunModel | null {
  for (const task of tasks ?? []) {
    if (filter && !filter(task)) continue;
    const run = runModelOf(task);
    if (run) return run;
  }
  return null;
}
