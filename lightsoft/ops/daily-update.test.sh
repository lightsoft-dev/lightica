#!/usr/bin/env bash
# Exercise the actual launcher without sourcing deployment code or opening an app.
set -euo pipefail
script="$(dirname "$0")/daily-update.sh"
bash -n "$script"
[ "$(grep -cE '^[[:space:]]+reopen_lightica([[:space:]]|$)' "$script")" = 2 ]

tmp="$(mktemp -d)"
trap 'rm -f "$tmp/open" "$tmp/helper.sh"; rmdir "$tmp"' EXIT
sed -n '/^reopen_lightica() {$/,/^}$/p' "$script" > "$tmp/helper.sh"
source "$tmp/helper.sh"
cat > "$tmp/open" <<'STUB'
#!/bin/bash
set -eu
[ "$#" = 2 ] && [ "$1" = -g ] || exit 11
[ "$HOME" = '/mock/user' ]
[ -z "${CODEX_HOME+x}${MULTICA_TASK_ID+x}${MULTICA_AGENT_ID+x}${TMPDIR+x}${OPENAI_API_KEY+x}" ]
case "$2" in
  '/mock/Team App.app') exit 0 ;;
  '/mock/Failed.app') exit 27 ;;
  *) exit 12 ;;
esac
STUB
chmod +x "$tmp/open"
(
  export HOME=/mock/user PATH="$tmp"
  LIGHTICA_APP='/mock/Team App.app'
  unset USER LOGNAME CODEX_HOME TMPDIR MULTICA_TASK_ID MULTICA_AGENT_ID OPENAI_API_KEY
  reopen_lightica
  export CODEX_HOME="$tmp/codex-home" TMPDIR="$tmp" MULTICA_AGENT_ID=test OPENAI_API_KEY=fixture
  reopen_lightica
  export MULTICA_TASK_ID=test
  reopen_lightica
  [ "$CODEX_HOME" = "$tmp/codex-home" ]
  LIGHTICA_APP=/mock/Failed.app
  rc=0
  reopen_lightica || rc=$?
  [ "$rc" = 27 ]
)
echo 'Lightica launcher checks passed'
