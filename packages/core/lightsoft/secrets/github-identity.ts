"use client";

// LIGH-576: a person's own GitHub connection, kept by the secrets service. Runs
// they start get its token and commit author. Rules: lightsoft/secrets/README.md.
import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { parseWithFallback } from "../../api/schema";
import {
  auditEventSchema,
  secretsKeys,
  secretsRequest,
  secretsWsPath,
  type AuditEvent,
} from "./api";

export const GITHUB_PAT_PREFIX = "github_pat_";

export interface GitHubIdentity {
  github_login: string;
  github_id: number;
  author_name: string;
  author_email: string;
  /** Runtimes of other people the person opted in to; their own are always allowed. */
  allowed_runtime_ids: string[];
  /** RFC 3339, or "" when GitHub reported no expiry. */
  token_expires_at: string;
  created_at: string;
  updated_at: string;
  last_used_at: string | null;
}

export interface GitHubIdentityState {
  identity: GitHubIdentity | null;
  events: AuditEvent[];
}

export interface GitHubIdentityInput {
  /** Omit to keep the stored token. */
  token?: string;
  author_name?: string;
  author_email?: string;
  allowed_runtime_ids?: string[];
}

const identitySchema = z.object({
  github_login: z.string(),
  github_id: z.number().catch(0),
  author_name: z.string().catch(""),
  author_email: z.string().catch(""),
  allowed_runtime_ids: z.array(z.string()).catch([]),
  token_expires_at: z.string().catch(""),
  created_at: z.string().catch(""),
  updated_at: z.string().catch(""),
  last_used_at: z.string().nullable().catch(null),
});

const stateSchema = z.object({
  identity: identitySchema.nullable().catch(null),
  events: z.array(auditEventSchema).catch([]),
});

const EMPTY_STATE: GitHubIdentityState = { identity: null, events: [] };

export const githubIdentityApi = {
  async get(wsId: string): Promise<GitHubIdentityState> {
    const data = await secretsRequest("GET", secretsWsPath(wsId, "/github-identity"));
    return parseWithFallback<GitHubIdentityState>(data, stateSchema, EMPTY_STATE, {
      endpoint: "lightsoft-secrets GET /github-identity",
    });
  },
  async save(wsId: string, input: GitHubIdentityInput): Promise<GitHubIdentity | null> {
    const data = await secretsRequest("PUT", secretsWsPath(wsId, "/github-identity"), input);
    return parseWithFallback<GitHubIdentityState>(data, stateSchema, EMPTY_STATE, {
      endpoint: "lightsoft-secrets PUT /github-identity",
    }).identity;
  },
  async remove(wsId: string): Promise<void> {
    await secretsRequest("DELETE", secretsWsPath(wsId, "/github-identity"));
  },
};

export const githubIdentityKey = (wsId: string) => [...secretsKeys.all(wsId), "github-identity"] as const;

export function githubIdentityOptions(wsId: string) {
  return queryOptions({
    queryKey: githubIdentityKey(wsId),
    queryFn: () => githubIdentityApi.get(wsId),
    enabled: !!wsId,
    // A missing service (upstream backend, local dev without it) should show
    // its error once instead of retrying behind a spinner.
    retry: false,
  });
}

// Writes are recorded in the access history, so the whole secrets cache is
// refreshed with the connection.
function useInvalidate(wsId: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: secretsKeys.all(wsId) });
}

export function useSaveGitHubIdentity(wsId: string) {
  const invalidate = useInvalidate(wsId);
  return useMutation({
    mutationFn: (input: GitHubIdentityInput) => githubIdentityApi.save(wsId, input),
    onSettled: invalidate,
  });
}

export function useDeleteGitHubIdentity(wsId: string) {
  const invalidate = useInvalidate(wsId);
  return useMutation({
    mutationFn: () => githubIdentityApi.remove(wsId),
    onSettled: invalidate,
  });
}
