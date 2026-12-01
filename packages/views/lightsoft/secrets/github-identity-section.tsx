"use client";
/* eslint-disable i18next/no-literal-string -- Lightsoft fork section (LIGH-576): the team UI is Korean-only, so copy is inline rather than in the upstream locale files that daily release merges touch. */

import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useAuthStore } from "@multica/core/auth";
import { useCurrentWorkspace } from "@multica/core/paths";
import { runtimeDisplayName, runtimeListOptions } from "@multica/core/runtimes";
import {
  errorMessage,
  GITHUB_PAT_PREFIX,
  SecretsApiError,
  githubIdentityOptions,
  useDeleteGitHubIdentity,
  useSaveGitHubIdentity,
  type AuditEvent,
  type GitHubIdentity,
  type GitHubIdentityInput,
} from "@multica/core/lightsoft/secrets";
import type { AgentRuntime } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
import { Input } from "@multica/ui/components/ui/input";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@multica/ui/components/ui/alert-dialog";
import { SettingsCard, SettingsRow, SettingsSection } from "../../settings/components/settings-layout";
import { formatAbsolute, formatRelative } from "./format";

const TOKEN_SETTINGS_URL = "https://github.com/settings/personal-access-tokens/new";
const HISTORY_LIMIT = 8;

const COPY = {
  title: "GitHub 연결",
  token: "GitHub 토큰",
  authorName: "커밋 작성자 이름",
  authorEmail: "커밋 작성자 이메일",
} as const;

interface Draft {
  token: string;
  authorName: string;
  authorEmail: string;
  allowed: string[];
}

function draftFrom(identity: GitHubIdentity | null): Draft {
  return {
    token: "",
    authorName: identity?.author_name ?? "",
    authorEmail: identity?.author_email ?? "",
    allowed: [...(identity?.allowed_runtime_ids ?? [])].sort(),
  };
}

function sameList(a: string[], b: string[]) {
  return a.length === b.length && a.every((v, i) => v === b[i]);
}

/** The PUT body for what changed; null when nothing did. */
export function changesFrom(identity: GitHubIdentity | null, draft: Draft): GitHubIdentityInput | null {
  const token = draft.token.trim();
  if (!identity) {
    return token ? { token, allowed_runtime_ids: draft.allowed } : null;
  }
  const input: GitHubIdentityInput = {};
  if (token) input.token = token;
  if (draft.authorName.trim() !== identity.author_name) input.author_name = draft.authorName.trim();
  if (draft.authorEmail.trim() !== identity.author_email) input.author_email = draft.authorEmail.trim();
  const saved = [...identity.allowed_runtime_ids].sort();
  if (!sameList(draft.allowed, saved)) input.allowed_runtime_ids = draft.allowed;
  return Object.keys(input).length > 0 ? input : null;
}

const SKIP_REASONS: Record<string, string> = {
  agent_custom_env: "에이전트 env에 git 설정이 있음",
  runtime_not_allowed: "허용하지 않은 runtime",
};

export function githubEventLabel(ev: AuditEvent): string {
  switch (ev.action) {
    case "github.connect":
      return "연결";
    case "github.update":
      return ev.detail.token_changed === true ? "토큰 교체" : "설정 변경";
    case "github.disconnect":
      return "연결 해제";
    case "github.inject": {
      if (ev.result === "ok") return "실행에 사용";
      const reason = typeof ev.detail.reason === "string" ? ev.detail.reason : "";
      return `건너뜀 · ${SKIP_REASONS[reason] ?? reason}`;
    }
    default:
      return ev.action;
  }
}

/**
 * 설정 → 계정: the person's own GitHub connection for this workspace. Mounted
 * only inside a workspace; the connection is kept per workspace.
 */
export function GitHubIdentitySection() {
  const workspace = useCurrentWorkspace();
  const userId = useAuthStore((s) => s.user?.id) ?? "";
  if (!workspace || !userId) return null;
  return <GitHubIdentityPanel wsId={workspace.id} userId={userId} />;
}

export function GitHubIdentityPanel({ wsId, userId }: { wsId: string; userId: string }) {
  const state = useQuery(githubIdentityOptions(wsId));
  const runtimes = useQuery({ ...runtimeListOptions(wsId), enabled: !!wsId });
  const identity = state.data?.identity ?? null;

  const [draft, setDraft] = useState<Draft>(() => draftFrom(identity));
  const [replacing, setReplacing] = useState(false);
  const [confirmDisconnect, setConfirmDisconnect] = useState(false);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  // Re-seed the form whenever the stored connection changes.
  useEffect(() => {
    setDraft(draftFrom(identity));
    setReplacing(false);
  }, [identity?.updated_at, identity?.github_login]); // eslint-disable-line react-hooks/exhaustive-deps -- keyed on the stored version

  const save = useSaveGitHubIdentity(wsId);
  const remove = useDeleteGitHubIdentity(wsId);

  const runtimeList = useMemo(() => runtimes.data ?? [], [runtimes.data]);
  const runtimeNames = useMemo(() => {
    const names = new Map<string, string>();
    for (const rt of runtimeList) names.set(rt.id, runtimeDisplayName(rt));
    return names;
  }, [runtimeList]);

  const changes = changesFrom(identity, draft);
  const token = draft.token.trim();
  const tokenInvalid = token !== "" && !token.startsWith(GITHUB_PAT_PREFIX);

  const submit = () => {
    if (!changes || tokenInvalid) return;
    setNotice(null);
    const connected = !!identity;
    save.mutateAsync(changes).then(
      () => {
        // The token stays only in the input until it is sent; drop it from
        // the form and from the mutation state.
        setDraft((d) => ({ ...d, token: "" }));
        save.reset();
        setNotice({ ok: true, text: connected ? "저장했습니다." : "연결했습니다." });
      },
      (err: unknown) => {
        save.reset();
        setNotice({ ok: false, text: errorMessage(err) });
      },
    );
  };

  const disconnect = () => {
    setNotice(null);
    remove.mutateAsync().then(
      () => {
        setConfirmDisconnect(false);
        setNotice({ ok: true, text: "연결을 해제했습니다." });
      },
      (err: unknown) => {
        setConfirmDisconnect(false);
        setNotice({ ok: false, text: errorMessage(err) });
      },
    );
  };

  const toggleRuntime = (id: string, checked: boolean) =>
    setDraft((d) => ({
      ...d,
      allowed: checked ? [...new Set([...d.allowed, id])].sort() : d.allowed.filter((x) => x !== id),
    }));

  const description = (
    <>
      에이전트에게 일을 시키면 그 실행의 git commit·push와 gh가 이 계정으로 나갑니다. 연결이 없거나 에이전트 env에 git 설정이
      있으면 runtime 머신의 계정으로 돕니다. <code>multica repo checkout</code>은 아직 머신 계정으로 받습니다.
    </>
  );

  if (state.isPending) {
    return (
      <SettingsSection title={COPY.title} scope="workspace" anchor="github" description={description}>
        <SettingsCard>
          <div className="px-4 py-3.5 text-caption text-muted-foreground">불러오는 중…</div>
        </SettingsCard>
      </SettingsSection>
    );
  }
  if (state.isError) {
    return (
      <SettingsSection title={COPY.title} scope="workspace" anchor="github" description={description}>
        <SettingsCard>
          <div role="alert" className="px-4 py-3.5 text-caption text-muted-foreground">
            {state.error instanceof SecretsApiError && state.error.status === 404
              ? "시크릿 서비스가 아직 GitHub 연결을 지원하지 않습니다. 관리자가 lightsoft/secrets/install.sh로 서비스를 갱신해야 합니다."
              : errorMessage(state.error)}
          </div>
        </SettingsCard>
      </SettingsSection>
    );
  }

  const showTokenInput = !identity || replacing;
  const events = (state.data?.events ?? []).slice(0, HISTORY_LIMIT);

  return (
    <SettingsSection title={COPY.title} scope="workspace" anchor="github" description={description}>
      <SettingsCard>
        {identity ? (
          <SettingsRow
            label="계정"
            description={[
              identity.token_expires_at ? `토큰 만료 ${formatAbsolute(identity.token_expires_at)}` : "",
              identity.last_used_at ? `마지막 사용 ${formatRelative(identity.last_used_at)}` : "아직 실행에 쓰이지 않음",
            ]
              .filter(Boolean)
              .join(" · ")}
          >
            <div className="flex items-center gap-2">
              <a
                href={`https://github.com/${identity.github_login}`}
                target="_blank"
                rel="noreferrer"
                className="text-body font-medium hover:underline"
              >
                @{identity.github_login}
              </a>
              {!replacing && (
                <Button variant="outline" size="sm" onClick={() => setReplacing(true)}>
                  토큰 교체
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={() => setConfirmDisconnect(true)}>
                연결 해제
              </Button>
            </div>
          </SettingsRow>
        ) : null}

        {showTokenInput ? (
          <SettingsRow
            label={identity ? "새 토큰" : "토큰"}
            description={
              <>
                <a href={TOKEN_SETTINGS_URL} target="_blank" rel="noreferrer" className="underline">
                  fine-grained personal access token
                </a>
                만 받습니다. 쓸 저장소를 고르고 Contents·Pull requests를 Read and write로 주세요. 저장한 토큰은 다시 볼 수
                없습니다.
              </>
            }
            size="text"
            align="start"
          >
            <div>
              <Input
                type="password"
                name="github-token"
                autoComplete="off"
                spellCheck={false}
                aria-label={COPY.token}
                placeholder={`${GITHUB_PAT_PREFIX}…`}
                value={draft.token}
                aria-invalid={tokenInvalid}
                onChange={(e) => setDraft((d) => ({ ...d, token: e.target.value }))}
              />
              {tokenInvalid ? (
                <p className="mt-1 text-caption text-destructive">github_pat_로 시작하는 토큰이어야 합니다.</p>
              ) : null}
            </div>
          </SettingsRow>
        ) : null}

        {identity ? (
          <SettingsRow label="커밋 작성자" size="text" align="start">
            <div className="flex flex-col gap-2">
              <Input
                name="github-author-name"
                autoComplete="off"
                aria-label={COPY.authorName}
                value={draft.authorName}
                onChange={(e) => setDraft((d) => ({ ...d, authorName: e.target.value }))}
              />
              <Input
                name="github-author-email"
                type="email"
                autoComplete="off"
                aria-label={COPY.authorEmail}
                value={draft.authorEmail}
                onChange={(e) => setDraft((d) => ({ ...d, authorEmail: e.target.value }))}
              />
            </div>
          </SettingsRow>
        ) : null}

        <SettingsRow
          label="토큰을 받을 runtime"
          description="이 runtime 머신의 사용자는 실행 환경의 토큰을 볼 수 있습니다. 내 runtime은 항상 받고, 다른 사람의 runtime은 직접 체크해야 받습니다."
          size="text"
          align="start"
        >
          <RuntimeChecklist
            runtimes={runtimeList}
            loading={runtimes.isPending}
            userId={userId}
            allowed={draft.allowed}
            onToggle={toggleRuntime}
          />
        </SettingsRow>

        <div className="flex items-center justify-end gap-2 px-4 py-3">
          {notice ? (
            <span
              role={notice.ok ? "status" : "alert"}
              className={notice.ok ? "mr-auto text-caption text-muted-foreground" : "mr-auto text-caption text-destructive"}
            >
              {notice.text}
            </span>
          ) : null}
          {replacing ? (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setReplacing(false);
                setDraft((d) => ({ ...d, token: "" }));
              }}
            >
              취소
            </Button>
          ) : null}
          <Button
            size="sm"
            onClick={submit}
            disabled={!changes || tokenInvalid || save.isPending}
            aria-busy={save.isPending}
          >
            {identity ? "저장" : "연결"}
          </Button>
        </div>
      </SettingsCard>

      {identity && events.length > 0 ? (
        <SettingsCard>
          <div className="px-4 py-3">
            <div className="mb-2 text-caption font-medium text-muted-foreground">최근 기록</div>
            <ul className="space-y-1.5">
              {events.map((ev) => {
                const runtimeId = typeof ev.detail.runtime_id === "string" ? ev.detail.runtime_id : "";
                return (
                  <li key={ev.id} className="flex min-w-0 items-baseline gap-2 text-caption">
                    <span className="shrink-0 text-muted-foreground" title={formatAbsolute(ev.created_at)}>
                      {formatRelative(ev.created_at)}
                    </span>
                    <span className={ev.result === "ok" ? "" : "text-muted-foreground"}>{githubEventLabel(ev)}</span>
                    {runtimeId ? (
                      <span className="min-w-0 truncate text-muted-foreground">
                        {runtimeNames.get(runtimeId) ?? runtimeId.slice(0, 8)}
                      </span>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          </div>
        </SettingsCard>
      ) : null}

      <AlertDialog open={confirmDisconnect} onOpenChange={setConfirmDisconnect}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>GitHub 연결을 해제할까요?</AlertDialogTitle>
            <AlertDialogDescription>
              저장한 토큰을 지웁니다. 다음 실행부터 runtime 머신의 계정으로 돕니다. 이미 시작한 실행에는 영향이 없습니다.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>취소</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={disconnect}
              disabled={remove.isPending}
              aria-busy={remove.isPending}
            >
              연결 해제
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </SettingsSection>
  );
}

function RuntimeChecklist({
  runtimes,
  loading,
  userId,
  allowed,
  onToggle,
}: {
  runtimes: AgentRuntime[];
  loading: boolean;
  userId: string;
  allowed: string[];
  onToggle: (id: string, checked: boolean) => void;
}) {
  if (loading) return <div className="text-caption text-muted-foreground">불러오는 중…</div>;
  if (runtimes.length === 0) return <div className="text-caption text-muted-foreground">runtime이 없습니다.</div>;
  const sorted = [...runtimes].sort((a, b) => {
    const own = Number(b.owner_id === userId) - Number(a.owner_id === userId);
    return own !== 0 ? own : runtimeDisplayName(a).localeCompare(runtimeDisplayName(b));
  });
  return (
    <ul className="max-h-64 space-y-2 overflow-y-auto">
      {sorted.map((rt) => {
        const own = rt.owner_id === userId;
        const checked = own || allowed.includes(rt.id);
        return (
          <li key={rt.id}>
            <label className="flex min-w-0 items-center gap-2 text-body">
              <Checkbox
                checked={checked}
                disabled={own}
                onCheckedChange={(next) => onToggle(rt.id, next === true)}
              />
              <span className="min-w-0 truncate">{runtimeDisplayName(rt)}</span>
              {own ? <span className="shrink-0 text-caption text-muted-foreground">내 runtime</span> : null}
            </label>
          </li>
        );
      })}
    </ul>
  );
}
