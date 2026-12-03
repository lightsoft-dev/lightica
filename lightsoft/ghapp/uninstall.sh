#!/usr/bin/env bash
# Reverts install.sh: agent runs go back to the machine's own gh login.
# Keeps ~/.multica/gh-app (key, config, logs); delete it to remove the key too.
set -euo pipefail

APP_DIR="${LIGHTSOFT_GH_APP_HOME:-$HOME/.multica/gh-app}"
WORKSPACES_GLOB="${GH_APP_WORKSPACES_GLOB:-$HOME/multica_workspaces_*/}"
WRAPPER="${GH_APP_WRAPPER_DIR:-$HOME/.local/bin}/gh"

git config --global --unset-all "includeIf.gitdir:$WORKSPACES_GLOB.path" 2>/dev/null || true
if [ -f "$WRAPPER" ] && head -c 512 "$WRAPPER" | grep -q 'lightsoft-gh-app'; then
  rm -f "$WRAPPER"
fi
rm -rf "$APP_DIR/cache"
echo "uninstalled; $APP_DIR is kept (rm -rf it to delete the private key)"
