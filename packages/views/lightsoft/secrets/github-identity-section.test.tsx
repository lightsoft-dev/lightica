import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentRuntime } from "@multica/core/types";
import type { GitHubIdentity } from "@multica/core/lightsoft/secrets";

const WS = "11111111-1111-1111-1111-111111111111";
const ME = "u-me";
const PAT = "github_pat_11ABC_secretvalue";

const runtimes = vi.hoisted(() => ({ list: [] as unknown[] }));
vi.mock("@multica/core/api", () => ({
  api: { getBaseUrl: () => "", listRuntimes: async () => runtimes.list },
}));

import { changesFrom, GitHubIdentityPanel } from "./github-identity-section";

function runtime(id: string, name: string, owner: string): AgentRuntime {
  return {
    id,
    workspace_id: WS,
    daemon_id: null,
    name,
    runtime_mode: "local",
    provider: "claude",
    launch_header: "",
    status: "online",
    device_info: "",
    metadata: {},
    owner_id: owner,
    visibility: "public",
  } as AgentRuntime;
}

const CONNECTED: GitHubIdentity = {
  github_login: "kim-gh",
  github_id: 42,
  author_name: "Kim",
  author_email: "42+kim-gh@users.noreply.github.com",
  allowed_runtime_ids: [],
  token_expires_at: "2027-01-31T00:00:00Z",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  last_used_at: null,
};

let stored: { identity: GitHubIdentity | null; events: unknown[] };
let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  runtimes.list = [runtime("rt-mine", "Claude (my-mbp)", ME), runtime("rt-shared", "Claude (mac-studio)", "u-other")];
  stored = { identity: null, events: [] };
  fetchMock = vi.fn(async (url: string, init: RequestInit) => {
    if (!url.endsWith(`/api/w/${WS}/github-identity`)) {
      return new Response(JSON.stringify({ error: "unexpected" }), { status: 500 });
    }
    if (init.method === "GET") return new Response(JSON.stringify(stored), { status: 200 });
    if (init.method === "PUT") {
      const body = JSON.parse(String(init.body)) as { allowed_runtime_ids?: string[] };
      stored = {
        identity: { ...CONNECTED, allowed_runtime_ids: body.allowed_runtime_ids ?? [] },
        events: [],
      };
      return new Response(JSON.stringify({ identity: stored.identity }), { status: 200 });
    }
    return new Response(null, { status: 204 });
  });
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <GitHubIdentityPanel wsId={WS} userId={ME} />
    </QueryClientProvider>,
  );
}

function putCalls() {
  return fetchMock.mock.calls.filter(([, init]) => (init as RequestInit).method === "PUT");
}

describe("GitHubIdentityPanel", () => {
  it("connects with a fine-grained token, opening only the person's own runtime by default", async () => {
    const user = userEvent.setup();
    renderPanel();

    const mine = await screen.findByRole("checkbox", { name: /Claude \(my-mbp\)/ });
    const shared = screen.getByRole("checkbox", { name: /Claude \(mac-studio\)/ });
    expect(mine).toBeChecked();
    expect(mine).toHaveAttribute("aria-disabled", "true");
    expect(shared).not.toBeChecked();
    expect(screen.getByText(/이 runtime 머신의 사용자는 실행 환경의 토큰을 볼 수 있습니다/)).toBeInTheDocument();

    await user.type(screen.getByLabelText("GitHub 토큰"), PAT);
    await user.click(screen.getByRole("button", { name: "연결" }));

    expect(await screen.findByText("@kim-gh")).toBeInTheDocument();
    const [, init] = putCalls()[0]!;
    expect(JSON.parse(String((init as RequestInit).body))).toEqual({ token: PAT, allowed_runtime_ids: [] });
    // The token is gone from the form once it is saved.
    expect(screen.queryByDisplayValue(PAT)).not.toBeInTheDocument();
  });

  it("refuses a classic token before sending it", async () => {
    const user = userEvent.setup();
    renderPanel();

    await user.type(await screen.findByLabelText("GitHub 토큰"), "ghp_classic");

    expect(screen.getByText("github_pat_로 시작하는 토큰이어야 합니다.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "연결" })).toBeDisabled();
    expect(putCalls()).toHaveLength(0);
  });

  it("opens a shared runtime only when it is checked", async () => {
    stored = { identity: CONNECTED, events: [] };
    const user = userEvent.setup();
    renderPanel();

    await user.click(await screen.findByRole("checkbox", { name: /Claude \(mac-studio\)/ }));
    await user.click(screen.getByRole("button", { name: "저장" }));

    await screen.findByText("저장했습니다.");
    const [, init] = putCalls()[0]!;
    expect(JSON.parse(String((init as RequestInit).body))).toEqual({ allowed_runtime_ids: ["rt-shared"] });
  });

  it("shows why a run skipped the connection", async () => {
    stored = {
      identity: CONNECTED,
      events: [
        {
          id: "2",
          created_at: "2026-12-01T00:01:00Z",
          secret_id: null,
          secret_name: "GitHub @kim-gh",
          actor_type: "agent",
          actor_id: "agent-1",
          task_id: "task-1",
          action: "github.inject",
          result: "skipped",
          detail: { reason: "runtime_not_allowed", runtime_id: "rt-shared" },
        },
      ],
    };
    renderPanel();

    expect(await screen.findByText("건너뜀 · 허용하지 않은 runtime")).toBeInTheDocument();
    expect(await screen.findByText("Claude (mac-studio)", { selector: "span.truncate.text-muted-foreground" })).toBeInTheDocument();
  });
});

describe("GitHubIdentityPanel on an older secrets service", () => {
  it("explains that the service needs updating", async () => {
    fetchMock.mockImplementation(async () => new Response("404 page not found", { status: 404 }));
    renderPanel();

    expect(await screen.findByRole("alert")).toHaveTextContent("lightsoft/secrets/install.sh");
  });
});

describe("changesFrom", () => {
  const draft = { token: "", authorName: "Kim", authorEmail: CONNECTED.author_email, allowed: [] as string[] };

  it("is empty when nothing changed", () => {
    expect(changesFrom(CONNECTED, draft)).toBeNull();
  });

  it("sends only the changed fields", () => {
    expect(changesFrom(CONNECTED, { ...draft, authorName: " Kim Lee ", allowed: ["rt-b"] })).toEqual({
      author_name: "Kim Lee",
      allowed_runtime_ids: ["rt-b"],
    });
  });

  it("needs a token for a first connection", () => {
    expect(changesFrom(null, { ...draft, token: " " })).toBeNull();
    expect(changesFrom(null, { ...draft, token: PAT })).toEqual({ token: PAT, allowed_runtime_ids: [] });
  });
});
