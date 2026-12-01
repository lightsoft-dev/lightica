// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import { CSRF_HEADER } from "./api";
import { githubIdentityApi } from "./github-identity";

const apiState = vi.hoisted(() => ({ baseUrl: "", token: null as string | null }));
vi.mock("../../api", () => ({
  api: { getBaseUrl: () => apiState.baseUrl, getToken: () => apiState.token },
}));

const WS = "11111111-1111-1111-1111-111111111111";

function mockFetch(status: number, body: unknown) {
  const fetchMock = vi.fn().mockResolvedValue(
    new Response(body === undefined ? null : JSON.stringify(body), { status }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

afterEach(() => {
  vi.unstubAllGlobals();
  apiState.baseUrl = "";
  apiState.token = null;
});

describe("githubIdentityApi", () => {
  it("saves through the CSRF-guarded PUT with the token in the body only", async () => {
    const fetchMock = mockFetch(200, {
      identity: { github_login: "kim-gh", github_id: 42, allowed_runtime_ids: ["rt-1"] },
    });

    const saved = await githubIdentityApi.save(WS, { token: "github_pat_x", allowed_runtime_ids: ["rt-1"] });

    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe(`/lightsoft-secrets/api/w/${WS}/github-identity`);
    expect(init.method).toBe("PUT");
    expect(init.headers[CSRF_HEADER]).toBe("1");
    expect(JSON.parse(init.body)).toEqual({ token: "github_pat_x", allowed_runtime_ids: ["rt-1"] });
    expect(saved).toMatchObject({ github_login: "kim-gh", author_name: "", token_expires_at: "", last_used_at: null });
  });

  it("reads no connection and defaults malformed events", async () => {
    mockFetch(200, { identity: null, events: "nope" });

    await expect(githubIdentityApi.get(WS)).resolves.toEqual({ identity: null, events: [] });
  });

  it("uses Lightica's API origin and bearer session", async () => {
    apiState.baseUrl = "https://team.example:3444";
    apiState.token = "eyJ.session.sig";
    const fetchMock = mockFetch(204, undefined);

    await githubIdentityApi.remove(WS);

    const [url, init] = fetchMock.mock.calls[0]!;
    expect(url).toBe(`https://team.example:3444/lightsoft-secrets/api/w/${WS}/github-identity`);
    expect(init.method).toBe("DELETE");
    expect(init.headers.Authorization).toBe("Bearer eyJ.session.sig");
  });
});
