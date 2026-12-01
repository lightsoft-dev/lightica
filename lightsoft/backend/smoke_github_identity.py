"""Smoke test for per-person GitHub connections (LIGH-576) on a throwaway stack.

    python3 -I lightsoft/backend/smoke_github_identity.py <backend url> <secrets service url> <github token>

The backend must be a fork build started with LIGHTSOFT_SECRETS_INTERNAL_URL and
LIGHTSOFT_SECRETS_INTERNAL_TOKEN pointing at the secrets service, and the
secrets service must use that backend as its API (LIGHTSOFT_SECRETS_API_URL).
The token is checked against the secrets service's GitHub API, which can be a
fake. Signs in with the dev verification code, registers a fake runtime, starts
chats on two agents and claims them the way a daemon does; no agent CLI runs.
Only for a throwaway stack: it creates data. The token is never printed.
"""

import json
import sys
import urllib.error
import urllib.request
import uuid

BASE, SECRETS, GITHUB_TOKEN = sys.argv[1].rstrip("/"), sys.argv[2].rstrip("/"), sys.argv[3]
failures = []


def call(method, url, body=None, token=None, workspace=None, want=(200, 201, 204)):
    req = urllib.request.Request(url, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if workspace:
        req.add_header("X-Workspace-ID", workspace)
    data = json.dumps(body).encode() if body is not None else None
    try:
        with urllib.request.urlopen(req, data, timeout=15) as resp:
            status, raw = resp.status, resp.read()
    except urllib.error.HTTPError as err:
        status, raw = err.code, err.read()
    if status not in want:
        raise SystemExit(f"{method} {url.split('?')[0]}: HTTP {status} {raw[:300].decode(errors='replace').replace(GITHUB_TOKEN, '<token>')!r}")
    return json.loads(raw) if raw else None


def check(name, ok, detail=""):
    print(("ok   " if ok else "FAIL ") + name + (f" — {detail}" if detail else ""))
    if not ok:
        failures.append(name)


def api(method, path, body=None, token=None, workspace=None, want=(200, 201, 204)):
    return call(method, BASE + path, body, token, workspace, want)


email = f"gh-smoke-{uuid.uuid4().hex[:8]}@example.com"
api("POST", "/auth/send-code", {"email": email})
jwt = api("POST", "/auth/verify-code", {"email": email, "code": "888888"})["token"]
ws = api("POST", "/api/workspaces", {"name": "GitHub identity smoke", "slug": "gh-smoke-" + uuid.uuid4().hex[:6]}, jwt)["id"]
pat = api("POST", "/api/tokens", {"name": "gh-smoke", "expires_in_days": 1}, jwt)["token"]

reg = api("POST", "/api/daemon/register", {
    "workspace_id": ws,
    "daemon_id": str(uuid.uuid4()),
    "device_name": "gh-smoke",
    "cli_version": "0.13.0",
    "runtimes": [{"name": "Claude (gh-smoke)", "type": "claude", "version": "2.1.0", "status": "online"}],
}, pat)
runtime = reg["runtimes"][0]["id"]

plain_agent = api("POST", "/api/agents", {"name": "Plain agent", "runtime_id": runtime, "visibility": "workspace"}, jwt, ws)["id"]
own_git_agent = api("POST", "/api/agents", {"name": "Own git agent", "runtime_id": runtime, "visibility": "workspace"}, jwt, ws)["id"]
api("PUT", f"/api/agents/{own_git_agent}/env", {"custom_env": {"GH_TOKEN": "agent-own-token"}}, jwt, ws)

secrets_path = f"{SECRETS}/api/w/{ws}/github-identity"
saved = call("PUT", secrets_path, {"token": GITHUB_TOKEN}, jwt)["identity"]
login = saved["github_login"]
check("connection saved without echoing the token", GITHUB_TOKEN not in json.dumps(saved), f"@{login}")


def chat_and_claim(agent):
    session = api("POST", "/api/chat/sessions", {"agent_id": agent, "title": "gh smoke"}, jwt, ws)["id"]
    api("POST", f"/api/chat/sessions/{session}/messages", {"content": "hello"}, jwt, ws)
    claim = api("POST", f"/api/daemon/runtimes/{runtime}/tasks/claim", {}, pat)
    task = claim.get("task") or {}
    return task.get("id"), (task.get("agent") or {}).get("custom_env") or {}


task_id, env = chat_and_claim(plain_agent)
check("claim carries the originator's GH_TOKEN", env.get("GH_TOKEN") == GITHUB_TOKEN and env.get("GITHUB_TOKEN") == GITHUB_TOKEN)
check("claim carries the commit author", bool(env.get("GIT_AUTHOR_EMAIL")) and env.get("GIT_AUTHOR_EMAIL") == env.get("GIT_COMMITTER_EMAIL"),
      f"{env.get('GIT_AUTHOR_NAME')} <{env.get('GIT_AUTHOR_EMAIL')}>")
check("claim overrides git's github.com credential helper",
      env.get("GIT_CONFIG_COUNT") == "4" and env.get("GIT_CONFIG_KEY_1") == "credential.https://github.com.helper")
check("claim names the account", env.get("LIGHTSOFT_GITHUB_LOGIN") == login)

stored_env = api("GET", f"/api/agents/{plain_agent}/env", token=jwt, workspace=ws).get("custom_env") or {}
check("agent custom_env in the database is unchanged", "GH_TOKEN" not in stored_env, json.dumps(sorted(stored_env)))

own_task, own_env = chat_and_claim(own_git_agent)
check("agent's own GH_TOKEN wins", own_env.get("GH_TOKEN") == "agent-own-token" and "LIGHTSOFT_GITHUB_LOGIN" not in own_env,
      json.dumps(sorted(own_env)))

events = call("GET", secrets_path, token=jwt)["events"]
injects = [(e["result"], e["detail"].get("reason", ""), e["task_id"]) for e in events if e["action"] == "github.inject"]
check("history records the injection", ("ok", "", task_id) in injects, json.dumps(injects))
check("history records the skip", ("skipped", "agent_custom_env", own_task) in injects)
check("history never shows the token", GITHUB_TOKEN not in json.dumps(events))

call("DELETE", secrets_path, token=jwt)
_, after_env = chat_and_claim(plain_agent)
check("after disconnect the run uses the machine account", "GH_TOKEN" not in after_env)

print("\n" + ("all checks passed" if not failures else f"{len(failures)} check(s) failed"))
sys.exit(1 if failures else 0)
