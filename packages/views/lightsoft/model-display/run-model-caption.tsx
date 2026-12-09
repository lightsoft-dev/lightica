"use client";

import { useQuery } from "@tanstack/react-query";
import type { ChatMessage } from "@multica/core/types";
import { useWorkspaceId } from "@multica/core/hooks";
import { useWorkspaceSlug } from "@multica/core/paths";
import { chatSessionsOptions } from "@multica/core/chat/queries";
import {
  agentRecentRunsOptions,
  dominantUsageModel,
  prettyModelId,
} from "@multica/core/lightsoft/run-models";

/**
 * Lightsoft fork (LIGH-845): `· Opus 5.5` beside an assistant reply's
 * "Replied in" caption — the model that run actually used, from its token
 * usage. Covers the agent's recent runs only; older replies show nothing.
 * Outside a workspace route (previews, tests) it renders nothing.
 */
export function RunModelCaption({ message }: { message: ChatMessage }) {
  const slug = useWorkspaceSlug();
  if (!slug || !message.task_id) return null;
  return <WorkspaceRunModelCaption message={message} taskId={message.task_id} />;
}

// useWorkspaceId throws when the slug names no loaded workspace. Its hooks
// run before the throw, so the hook order is the same either way.
function useOptionalWorkspaceId(): string {
  try {
    return useWorkspaceId();
  } catch {
    return "";
  }
}

function WorkspaceRunModelCaption({ message, taskId }: { message: ChatMessage; taskId: string }) {
  const wsId = useOptionalWorkspaceId();
  const { data: agentId } = useQuery({
    ...chatSessionsOptions(wsId),
    enabled: !!wsId,
    select: (sessions) =>
      sessions.find((s) => s.id === message.chat_session_id)?.agent_id ?? null,
  });
  const { data: usage } = useQuery({
    ...agentRecentRunsOptions(wsId, agentId),
    select: (tasks) => tasks.find((t) => t.id === taskId)?.usage,
  });
  const model = dominantUsageModel(usage);
  if (!model) return null;
  const models = [...new Set((usage ?? []).map((u) => u.model).filter(Boolean))];
  return (
    <span
      className="text-caption text-muted-foreground"
      title={models.length > 1 ? models.join(", ") : model}
    >
      · {prettyModelId(model)}
    </span>
  );
}
