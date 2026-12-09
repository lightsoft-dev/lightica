"use client";

import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@multica/core/hooks";
import {
  agentRecentRunsOptions,
  latestRunModel,
  prettyModelId,
} from "@multica/core/lightsoft/run-models";
import { ObjectProperty } from "../../layout/object-page";
import { useTimeAgo } from "../../i18n";

/**
 * Lightsoft fork (LIGH-845): the model the agent's latest run actually used,
 * from the run's token usage. An alias (`opus`) shows here as the version it
 * ran (`Opus 5.5`). Hidden until a run has reported usage.
 */
export function LastRunModelRow({ agentId }: { agentId: string }) {
  const wsId = useWorkspaceId();
  const timeAgo = useTimeAgo();
  const { data: tasks } = useQuery(agentRecentRunsOptions(wsId, agentId));
  const run = latestRunModel(tasks);
  if (!run) return null;
  return (
    <ObjectProperty label="최근 런 모델">
      <span className="flex min-w-0 items-center gap-1.5 px-1.5" title={run.model}>
        <span className="truncate">{prettyModelId(run.model)}</span>
        {run.at ? (
          <span className="shrink-0 text-muted-foreground">· {timeAgo(run.at)}</span>
        ) : null}
      </span>
    </ObjectProperty>
  );
}
