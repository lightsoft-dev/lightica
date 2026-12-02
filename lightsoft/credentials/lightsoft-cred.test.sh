#!/bin/bash
# Tests lightsoft-cred against a fake assentd. Never touches the real vault.
# Run: bash lightsoft/credentials/lightsoft-cred.test.sh
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
CRED="$HERE/lightsoft-cred"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

# Fake assentd: records its arguments, then sets each --need secret the way the
# real one does ($NAME, $NAME_FILE, $NAME_PASSWORD) and runs the command.
mkdir -p "$WORK/bin"
cat >"$WORK/bin/assentd" <<'EOF'
#!/bin/bash
if [ "${1:-}" = list ]; then
  echo "ACME_CF_TOKEN   max 15m  modes=command  Cloudflare"
  exit 0
fi
printf '%s\n' "$@" >"$FAKE_ASSENTD_ARGS"
shift # run
while [ $# -gt 0 ] && [ "$1" != -- ]; do
  case "$1" in
    --need)
      IFS=, read -ra names <<<"$2"
      for n in "${names[@]}"; do
        export "$n=secret-$n" "${n}_FILE=$FAKE_DIR/$n.json" "${n}_PASSWORD=pw-$n"
      done
      shift 2
      ;;
    --reason) shift 2 ;;
    *) shift ;;
  esac
done
shift
exec "$@"
EOF
chmod +x "$WORK/bin/assentd"
export PATH="$WORK/bin:$PATH" FAKE_ASSENTD_ARGS="$WORK/args" FAKE_DIR="$WORK"

DIR="$WORK/project"
mkdir -p "$DIR"
cat >"$DIR/assentd" <<'EOF'
# vault names only
CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN
export GOOGLE_APPLICATION_CREDENTIALS="ACME_GCP_SA.file"
CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=ACME_GCP_SA.FILE
PGPASSWORD=ACME_DB.password
EOF
export LIGHTSOFT_PROJECT_CREDENTIALS_DIR="$DIR" LIGHTSOFT_PROJECT_TITLE="Acme" LIGHTSOFT_TERMINAL_USER="a@b.c"
export CLOUDFLARE_API_TOKEN=lightsoft-cred-run-required

# 1. Values reach the command under the names the CLI reads; arguments keep their spaces.
out="$("$CRED" run -- /bin/sh -c 'printf "%s|%s|%s|%s|%s" "$CLOUDFLARE_API_TOKEN" "$GOOGLE_APPLICATION_CREDENTIALS" "$CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE" "$PGPASSWORD" "$1"' sh "a b")"
want="secret-ACME_CF_TOKEN|$WORK/ACME_GCP_SA.json|$WORK/ACME_GCP_SA.json|pw-ACME_DB|a b"
[ "$out" = "$want" ] || fail "run output: got '$out', want '$want'"

# 2. One request for all secrets, temp files for the key file, a readable reason,
#    and no value on assentd's command line.
args="$(cat "$WORK/args")"
grep -qx -- '--need' <<<"$args" || fail "no --need: $args"
grep -qx 'ACME_CF_TOKEN,ACME_GCP_SA,ACME_DB' <<<"$args" || fail "need list: $args"
grep -qx -- '--temp-files' <<<"$args" || fail "no --temp-files: $args"
grep -qx '\[Acme\] a@b.c: /bin/sh -c .*' <<<"$args" || fail "reason: $args"
if grep -q 'secret-\|pw-' <<<"$args"; then fail "a value reached the command line: $args"; fi

# 3. --reason replaces the command summary; agents are named when there is no terminal user.
LIGHTSOFT_TERMINAL_USER="" MULTICA_AGENT_NAME="deployer" "$CRED" run --reason "배포" -- true
grep -qx '\[Acme\] 에이전트 deployer: 배포' "$WORK/args" || fail "agent reason: $(cat "$WORK/args")"
grep -qx -- '--temp-files' "$WORK/args" || fail "--temp-files dropped"

# 4. No assentd file: the command runs directly, without the vault.
rm -f "$WORK/args"
mv "$DIR/assentd" "$DIR/assentd.off"
out="$("$CRED" run -- /bin/echo direct)"
[ "$out" = direct ] || fail "direct run: $out"
[ ! -e "$WORK/args" ] || fail "assentd was called without bindings"
mv "$DIR/assentd.off" "$DIR/assentd"

# 5. Status shows names and whether the vault has them, never values.
out="$("$CRED" status)"
grep -q 'CLOUDFLARE_API_TOKEN ← ACME_CF_TOKEN (금고에 있음)' <<<"$out" || fail "status: $out"
grep -q 'PGPASSWORD ← ACME_DB.PASSWORD (금고에 없음)' <<<"$out" || fail "status: $out"

# 6. Broken files and a missing project are refused.
for bad in 'CLOUDFLARE_API_TOKEN=not a name' 'PATH=ACME_PATH' 'NOEQUALS'; do
  printf 'OK=ACME_OK\n%s\n' "$bad" >"$WORK/bad"
  if LIGHTSOFT_PROJECT_CREDENTIALS_DIR="$WORK/badproj" "$CRED" run -- true 2>/dev/null; then
    fail "ran without a project directory"
  fi
  mkdir -p "$WORK/badproj"
  cp "$WORK/bad" "$WORK/badproj/assentd"
  if LIGHTSOFT_PROJECT_CREDENTIALS_DIR="$WORK/badproj" "$CRED" run -- true 2>/dev/null; then
    fail "accepted bad line: $bad"
  fi
done
if env -u LIGHTSOFT_PROJECT_CREDENTIALS_DIR "$CRED" run -- true 2>/dev/null; then
  fail "ran outside a project"
fi

echo "lightsoft-cred: ok"
