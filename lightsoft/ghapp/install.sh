#!/usr/bin/env bash
# Makes Multica agent runs on this machine push and open PRs as a GitHub App.
# Run from the repository root:
#
#   GH_APP_ID=<app id> GH_APP_KEY=<path to downloaded .pem> bash lightsoft/ghapp/install.sh
#
# GH_APP_KEY is moved into ~/.multica/gh-app (0600). Re-running without it keeps
# the installed key. Nothing outside agent workspaces changes: the git config
# is scoped to repositories under the Multica workspace roots whose remote is
# an allowed owner, and the gh wrapper only acts when MULTICA_AGENT_ID is set.
# Undo with lightsoft/ghapp/uninstall.sh.
set -euo pipefail

SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="${LIGHTSOFT_GH_APP_HOME:-$HOME/.multica/gh-app}"
BIN="$APP_DIR/bin/lightsoft-gh-app"
KEY="$APP_DIR/private-key.pem"
OWNERS="${GH_APP_OWNERS:-lightsoft-dev}"
WORKSPACES_GLOB="${GH_APP_WORKSPACES_GLOB:-$HOME/multica_workspaces_*/}"
WRAPPER_DIR="${GH_APP_WRAPPER_DIR:-$HOME/.local/bin}"
WRAPPER="$WRAPPER_DIR/gh"

is_our_wrapper() { [ -f "$1" ] && head -c 512 "$1" | grep -q 'lightsoft-gh-app'; }

# The real gh: an explicit GH_APP_REAL_GH, else the first gh on PATH that is
# not our wrapper.
REAL_GH="${GH_APP_REAL_GH:-}"
if [ -z "$REAL_GH" ]; then
  while IFS= read -r candidate; do
    if ! is_our_wrapper "$candidate"; then REAL_GH="$candidate"; break; fi
  done < <(which -a gh 2>/dev/null || true)
fi
[ -x "$REAL_GH" ] || { echo "gh not found; set GH_APP_REAL_GH" >&2; exit 1; }

APP_ID="${GH_APP_ID:-}"
if [ -z "$APP_ID" ] && [ -f "$APP_DIR/config.json" ]; then
  APP_ID="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["app_id"])' "$APP_DIR/config.json")"
fi
[ -n "$APP_ID" ] || { echo "set GH_APP_ID" >&2; exit 1; }

mkdir -p "$APP_DIR/bin"
chmod 700 "$APP_DIR"
(cd "$SRC_DIR" && go build -trimpath -o "$BIN.new" .)
mv "$BIN.new" "$BIN"

if [ -n "${GH_APP_KEY:-}" ]; then
  [ -f "$GH_APP_KEY" ] || { echo "GH_APP_KEY $GH_APP_KEY not found" >&2; exit 1; }
  install -m 600 "$GH_APP_KEY" "$KEY.new"
  mv "$KEY.new" "$KEY"
  rm -f "$GH_APP_KEY"
  echo "private key moved to $KEY"
fi
[ -f "$KEY" ] || { echo "no private key at $KEY; set GH_APP_KEY" >&2; exit 1; }

python3 - "$APP_DIR/config.json" "$APP_ID" "$KEY" "$OWNERS" "$REAL_GH" "${GH_APP_API_BASE:-}" <<'PY'
import json, sys
path, app_id, key, owners, gh, api = sys.argv[1:]
cfg = {"app_id": app_id, "private_key_path": key,
       "allowed_owners": [o.strip() for o in owners.split(",") if o.strip()],
       "gh_path": gh}
if api:
    cfg["api_base"] = api
with open(path, "w") as f:
    json.dump(cfg, f, indent=2)
PY
chmod 600 "$APP_DIR/config.json"

# Verify before touching git or gh config, so a bad key or a missing install
# leaves the machine as it was.
"$BIN" check

identity="$("$BIN" identity)"
BOT_NAME="$(printf '%s\n' "$identity" | sed -n 's/^name=//p')"
BOT_EMAIL="$(printf '%s\n' "$identity" | sed -n 's/^email=//p')"

# Inner file: applies only to repos whose remote is an allowed owner.
{
  echo "# Managed by lightsoft/ghapp/install.sh"
  echo "[user]"
  echo "	name = $BOT_NAME"
  echo "	email = $BOT_EMAIL"
  echo '[credential "https://github.com"]'
  echo "	helper ="
  echo "	helper = !'$BIN' git-credential"
  echo "	helper = !'$REAL_GH' auth git-credential"
  echo "	useHttpPath = true"
  IFS=',' read -ra owner_list <<<"$OWNERS"
  for o in "${owner_list[@]}"; do
    o="$(echo "$o" | tr -d '[:space:]')"
    [ -n "$o" ] || continue
    # SSH remotes would bypass the credential helper and use the machine key.
    echo "[url \"https://github.com/$o/\"]"
    echo "	insteadOf = git@github.com:$o/"
    echo "	insteadOf = ssh://git@github.com/$o/"
  done
} >"$APP_DIR/gitconfig-identity"

# Outer file: included only for repositories under the workspace roots.
{
  echo "# Managed by lightsoft/ghapp/install.sh"
  IFS=',' read -ra owner_list <<<"$OWNERS"
  for o in "${owner_list[@]}"; do
    o="$(echo "$o" | tr -d '[:space:]')"
    [ -n "$o" ] || continue
    for prefix in "https://github.com/$o/" "git@github.com:$o/" "ssh://git@github.com/$o/"; do
      echo "[includeIf \"hasconfig:remote.*.url:$prefix**\"]"
      echo "	path = $APP_DIR/gitconfig-identity"
    done
  done
} >"$APP_DIR/gitconfig"

git config --global --replace-all "includeIf.gitdir:$WORKSPACES_GLOB.path" "$APP_DIR/gitconfig"

mkdir -p "$WRAPPER_DIR"
if [ -e "$WRAPPER" ] && ! is_our_wrapper "$WRAPPER"; then
  echo "$WRAPPER exists and is not the lightsoft-gh-app wrapper; not replacing it" >&2
  exit 1
fi
cat >"$WRAPPER.new" <<EOF
#!/bin/sh
# lightsoft-gh-app gh wrapper (lightsoft/ghapp). Remove with lightsoft/ghapp/uninstall.sh.
if [ -x '$BIN' ]; then exec '$BIN' gh "\$@"; fi
exec '$REAL_GH' "\$@"
EOF
chmod 755 "$WRAPPER.new"
mv "$WRAPPER.new" "$WRAPPER"

if [ "$(command -v gh)" != "$WRAPPER" ]; then
  echo "warning: $WRAPPER is not first on PATH for this shell; agent runs need it ahead of $REAL_GH" >&2
fi
echo "installed: agent runs under $WORKSPACES_GLOB now use $BOT_NAME for $OWNERS"
