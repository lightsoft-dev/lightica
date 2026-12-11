#!/usr/bin/env bash
# Publishes ONLY the SMS relay's webhook path on a public hostname through its
# own Cloudflare tunnel (LIGH-925). Run on the Mac Studio from the repository
# root, after the relay is installed (install.sh) and healthy:
#
#   LIGHTICA_SMS_HOST=sms-hook.example.dev bash lightsoft/sms/tunnel-install.sh
#
# The hostname must NOT be covered by a Cloudflare Access application: the
# provider calls it anonymously and the relay checks the provider's signature.
# After starting, the script checks from outside that an unsigned webhook is
# refused by the relay (401) and that nothing else answers (404). If either
# check fails, the tunnel is stopped. It never touches the team client's
# tunnel (dev.lightsoft.lightica-tunnel), the production stack or Tailscale.
set -euo pipefail

LABEL=dev.lightsoft.lightica-sms-tunnel
HOST="${LIGHTICA_SMS_HOST:?set LIGHTICA_SMS_HOST, e.g. sms-hook.example.dev}"
TUNNEL_NAME="${LIGHTICA_SMS_TUNNEL:-lightica-sms}"
SRC_DIR="$(cd "$(dirname "$0")" && pwd)"
CONFIG="$HOME/.cloudflared/lightica-sms.yml"
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
DOMAIN="gui/$(id -u)"
CF="$(command -v cloudflared)" || { echo "tunnel-install.sh: cloudflared not found (brew install cloudflared)" >&2; exit 1; }
[ -s "$HOME/.cloudflared/cert.pem" ] || { echo "tunnel-install.sh: run 'cloudflared tunnel login' once first" >&2; exit 1; }
curl -fsS http://127.0.0.1:13600/sms/health >/dev/null || { echo "tunnel-install.sh: the relay is not running (bash lightsoft/sms/install.sh)" >&2; exit 1; }

# A live tunnel reports deleted_at as the zero time (0001-01-01T00:00:00Z).
tunnel_id() {
  "$CF" tunnel list --output json --name "$TUNNEL_NAME" 2>/dev/null \
    | python3 -I -c 'import json,sys; t=[x for x in json.load(sys.stdin) or [] if (x.get("deleted_at") or "0001-").startswith("0001-")]; print(t[0]["id"] if t else "")'
}

id="$(tunnel_id)"
if [ -z "$id" ]; then
  "$CF" tunnel create "$TUNNEL_NAME" >/dev/null
  id="$(tunnel_id)"
fi
[ -n "$id" ] || { echo "tunnel-install.sh: could not find or create tunnel $TUNNEL_NAME" >&2; exit 1; }
[ -s "$HOME/.cloudflared/$id.json" ] || { echo "tunnel-install.sh: credentials for tunnel $TUNNEL_NAME are not on this Mac" >&2; exit 1; }

umask 022
sed -e "s|__TUNNEL_ID__|$id|g" -e "s|__HOST__|$HOST|g" -e "s|__HOME__|$HOME|g" \
  "$SRC_DIR/tunnel.yml.template" > "$CONFIG.new"
"$CF" tunnel --config "$CONFIG.new" ingress validate >/dev/null
mv "$CONFIG.new" "$CONFIG"

# Route with this tunnel's own config and UUID (see lightsoft/access/README.md,
# "문제 해결": without --config the record can land on another tunnel). An
# existing record is left alone unless LIGHTICA_SMS_OVERWRITE_DNS=1.
dns_flags=()
[ "${LIGHTICA_SMS_OVERWRITE_DNS:-0}" = 1 ] && dns_flags=(--overwrite-dns)
if ! out="$("$CF" tunnel --config "$CONFIG" route dns ${dns_flags[@]+"${dns_flags[@]}"} "$id" "$HOST" 2>&1)"; then
  case "$out" in
    *already*)
      echo "DNS record for $HOST already exists; leaving it as is." >&2
      echo "  If it does not point at tunnel $TUNNEL_NAME ($id), rerun with LIGHTICA_SMS_OVERWRITE_DNS=1." >&2 ;;
    *) echo "$out" >&2; exit 1 ;;
  esac
fi

sed -e "s|__HOME__|$HOME|g" -e "s|__CLOUDFLARED__|$CF|g" "$SRC_DIR/$LABEL.plist" > "$PLIST"
stop_tunnel() { launchctl bootout "$DOMAIN/$LABEL" 2>/dev/null || true; }
stop_tunnel
for _ in $(seq 1 20); do
  launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1 || break
  sleep 0.5
done
launchctl bootstrap "$DOMAIN" "$PLIST" 2>/dev/null || { sleep 2; launchctl bootstrap "$DOMAIN" "$PLIST"; }

# From outside: an unsigned POST must reach the relay and be refused (401, or
# 403 when the source allow-list is on); the relay marks its own answers with
# X-Lightsoft-Sms. The API health path and the relay's health path must not be
# reachable. Resolve over DoH so a negative answer cached before the record
# existed does not stall the check.
probe() {
  curl -s -o /dev/null --max-time 5 --doh-url https://cloudflare-dns.com/dns-query -w '%{http_code}' "$@" || echo 000
}
hook=000
for _ in $(seq 1 90); do
  headers="$(curl -s -o /dev/null -D - --max-time 5 --doh-url https://cloudflare-dns.com/dns-query \
    -X POST -d 'Status=received' "https://$HOST/sms/webhook" || true)"
  hook="$(printf '%s\n' "$headers" | awk 'NR==1 {print $2}')"
  hook="${hook:-000}"
  from_relay=no
  printf '%s\n' "$headers" | grep -qi '^x-lightsoft-sms:' && from_relay=yes
  case "$hook" in
    2??)
      stop_tunnel
      echo "tunnel-install.sh: an unsigned webhook was accepted ($hook); tunnel stopped." >&2
      exit 1 ;;
    401|403)
      if [ "$from_relay" = yes ]; then
        api="$(probe "https://$HOST/health")"
        own="$(probe "https://$HOST/sms/health")"
        if [ "$api" = 404 ] && [ "$own" = 404 ]; then
          echo "https://$HOST/sms/webhook is up (unsigned requests refused; nothing else exposed)"
          exit 0
        fi
        stop_tunnel
        echo "tunnel-install.sh: https://$HOST exposes more than the webhook (/health $api, /sms/health $own); tunnel stopped." >&2
        exit 1
      fi ;;
  esac
  sleep 2
done
stop_tunnel
echo "tunnel-install.sh: could not reach the relay through https://$HOST (last status $hook); tunnel stopped." >&2
echo "  If it is 302/403, the hostname sits behind Cloudflare Access; use a hostname outside it." >&2
echo "  Logs: ~/Library/Logs/lightica-sms-tunnel.log" >&2
exit 1
