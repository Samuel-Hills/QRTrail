#!/usr/bin/env bash
# Phase 1 smoke test: starts a throwaway server, completes first-run setup,
# signs in with the CLI, generates codes, exercises redirects and analytics,
# and checks that a destination change keeps the printed URL working.
#
# Usage: scripts/smoke-phase1.sh            (requires Go and curl)
# Everything is written to a temporary directory that is removed on exit.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
PORT="${QRTRAIL_SMOKE_PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"
PASSWORD="smoke-test-password-1"
BIN="$WORK/qrtrail"
PID=""

cleanup() {
  if [[ -n "$PID" ]]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi
  rm -rf "$WORK"
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }
step() { echo "==> $*"; }

step "building"
(cd "$ROOT" && go build -o "$BIN" ./cmd/qrtrail)

export QRTRAIL_DATA_DIR="$WORK/data"
export QRTRAIL_LISTEN="127.0.0.1:${PORT}"
export QRTRAIL_REDIRECT_BASE_URL="http://localhost:${PORT}/r/"
export QRTRAIL_CONFIG="$WORK/config.json"
export QRTRAIL_SERVER="$BASE"

"$BIN" serve >"$WORK/server.log" 2>&1 &
PID=$!
for _ in $(seq 1 50); do curl -fs "$BASE/healthz" >/dev/null 2>&1 && break; sleep 0.1; done
curl -fs "$BASE/readyz" >/dev/null || fail "server not ready"

step "first-run setup"
TOKEN="$(grep -oE '^ +[A-Za-z0-9_-]{43}$' "$WORK/server.log" | tr -d ' ' | head -1)"
[[ -n "$TOKEN" ]] || fail "setup token not printed"
code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/v1/setup" \
  -H 'Content-Type: application/json' \
  -d "{\"setup_token\":\"$TOKEN\",\"username\":\"smoke\",\"password\":\"$PASSWORD\"}")
[[ "$code" == "201" ]] || fail "setup returned $code"

step "CLI sign-in and campaign"
export QRTRAIL_PASSWORD="$PASSWORD"
"$BIN" login --server "$BASE" --username smoke >/dev/null
unset QRTRAIL_SERVER
"$BIN" campaign create --name "Smoke Campaign" --destination https://example.com/launch >/dev/null

step "generate 100 codes"
"$BIN" generate --campaign smoke-campaign --count 100 --label-prefix SMK --name "Smoke batch" >/dev/null
total=$("$BIN" code list --campaign smoke-campaign --limit 500 --json | grep -c '"public_id"')
[[ "$total" == "100" ]] || fail "expected 100 codes, got $total"

step "redirects and classification"
url=$("$BIN" code list --label SMK-0001 --json | grep -o 'http://[^"]*')
pid="${url##*/r/}"
loc=$(curl -s -o /dev/null -D - -A "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Mobile/15E148 Safari/604.1" "$BASE/r/$pid" | tr -d '\r' | awk -F': ' 'tolower($1)=="location"{print $2}')
[[ "$loc" == "https://example.com/launch" ]] || fail "redirect target was '$loc'"
curl -s -o /dev/null -A "Slackbot-LinkExpanding 1.0" "$BASE/r/$pid"
curl -s -o /dev/null -I "$BASE/r/$pid"
[[ "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/r/AAAAAAAAAAAA")" == "404" ]] || fail "unknown id should be 404"

step "destination change keeps the printed URL working"
"$BIN" code update SMK-0001 --destination https://example.com/offer >/dev/null
loc=$(curl -s -o /dev/null -D - -A "Mozilla/5.0 (iPhone) Mobile Safari" "$BASE/r/$pid" | tr -d '\r' | awk -F': ' 'tolower($1)=="location"{print $2}')
[[ "$loc" == "https://example.com/offer" ]] || fail "after change, target was '$loc'"

step "unsafe destination is refused"
if "$BIN" code update SMK-0001 --destination http://evil.example/ >/dev/null 2>&1; then
  fail "http destination was accepted"
fi

step "analytics"
sleep 1
"$BIN" analytics --campaign smoke-campaign --format json >"$WORK/analytics.json"
grep -q '"requests": 4' "$WORK/analytics.json" || fail "expected 4 recorded requests"
grep -q '"likely_human_opens": 2' "$WORK/analytics.json" || fail "expected 2 likely human opens"

echo "PASS: Phase 1 smoke test"
