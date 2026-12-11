#!/usr/bin/env bash
# Builds the SMS relay and (re)starts it under launchd (LIGH-925).
# Run from the repository root on the Mac Studio: bash lightsoft/sms/install.sh
#
# The first run copies sms.env.example to ~/.multica/sms/sms.env (0600) and
# stops; fill it in and run again. Secrets can also be handed in through the
# environment so they never appear on screen, e.g.
#   assentd run --secret ... -- bash lightsoft/sms/install.sh
# Any of these variables that is set is written into sms.env (values are
# never printed): LIGHTSOFT_SMS_MULTICA_TOKEN, LIGHTSOFT_SMS_PROVIDER_API_KEY,
# LIGHTSOFT_SMS_WEBHOOK_SECRET, LIGHTSOFT_SMS_WEBHOOK_SECRET_PREVIOUS.
#
# It does not touch the production Multica stack, Tailscale serve or any
# tunnel; the public webhook path is tunnel-install.sh.
set -euo pipefail

LABEL=dev.lightsoft.multica-sms
SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="$HOME/.multica/sms"
ENV_FILE="$APP_DIR/sms.env"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
CLI_DIR="${LIGHTSOFT_SMS_CLI_DIR:-$HOME/.local/bin}"

umask 077
mkdir -p "$APP_DIR/bin" "$APP_DIR/logs"
chmod 700 "$APP_DIR"

if [ ! -s "$ENV_FILE" ]; then
  install -m 600 "$SRC_DIR/sms.env.example" "$ENV_FILE"
  echo "created $ENV_FILE from the example: fill it in (see lightsoft/sms/README.md), then run this again" >&2
  exit 1
fi
chmod 600 "$ENV_FILE"

# Write secrets handed in through the environment into sms.env.
python3 -I - "$ENV_FILE" <<'PY'
import os, sys
path = sys.argv[1]
keys = ["LIGHTSOFT_SMS_MULTICA_TOKEN", "LIGHTSOFT_SMS_PROVIDER_API_KEY",
        "LIGHTSOFT_SMS_WEBHOOK_SECRET", "LIGHTSOFT_SMS_WEBHOOK_SECRET_PREVIOUS"]
given = {k: os.environ[k] for k in keys if os.environ.get(k)}
if given:
    lines = open(path, encoding="utf-8").read().splitlines()
    seen = set()
    for i, line in enumerate(lines):
        k = line.split("=", 1)[0].strip()
        if k in given:
            lines[i] = f"{k}={given[k]}"
            seen.add(k)
    lines += [f"{k}={v}" for k, v in given.items() if k not in seen]
    tmp = path + ".new"
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")
    os.replace(tmp, path)
    print("updated in sms.env:", ", ".join(sorted(given)))
PY

(cd "$SRC_DIR" && go build -trimpath -o "$APP_DIR/bin/lightsoft-sms.new" .)
mv "$APP_DIR/bin/lightsoft-sms.new" "$APP_DIR/bin/lightsoft-sms"
mkdir -p "$CLI_DIR"
install -m 755 "$APP_DIR/bin/lightsoft-sms" "$CLI_DIR/lightsoft-sms"

# Refuse to (re)start with incomplete settings; the running copy keeps going.
env -i HOME="$HOME" PATH=/usr/bin:/bin "$APP_DIR/bin/lightsoft-sms" check

sed -e "s|__HOME__|$HOME|g" "$SRC_DIR/$LABEL.plist" > "$PLIST"
chmod 644 "$PLIST"
DOMAIN="gui/$(id -u)"
launchctl bootout "$DOMAIN/$LABEL" 2>/dev/null || true
# bootout returns before the old job is fully removed; bootstrapping too early
# fails with "5: Input/output error". Wait for it to go, then retry once.
for _ in $(seq 1 20); do
  launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1 || break
  sleep 0.5
done
launchctl bootstrap "$DOMAIN" "$PLIST" 2>/dev/null || { sleep 2; launchctl bootstrap "$DOMAIN" "$PLIST"; }

ADDR="$(sed -n 's/^LIGHTSOFT_SMS_ADDR=//p' "$ENV_FILE" | tail -1)"
ADDR="${ADDR:-127.0.0.1:13600}"
for _ in $(seq 1 20); do
  if curl -fsS "http://$ADDR/sms/health" >/dev/null 2>&1; then
    echo "lightsoft-sms is up on $ADDR (CLI: $CLI_DIR/lightsoft-sms)"
    exit 0
  fi
  sleep 0.5
done
echo "lightsoft-sms did not become healthy; see $APP_DIR/logs/service.log" >&2
exit 1
