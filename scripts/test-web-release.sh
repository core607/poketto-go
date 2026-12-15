#!/usr/bin/env bash
# Exercise the extracted runtime with disposable files outside the package.
set -euo pipefail
release=${1:?Package directory}
name=poketto-linux-amd64.tar.gz
(cd "$release" && sha256sum --check --strict "$name.sha256")
work=$(mktemp -d)
cleanup() {
  for pid in ${api_pid:-} ${web_pid:-}; do
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  done
  rm -rf -- "$work"
}
trap cleanup EXIT
tar -xzf "$release/$name" -C "$work"
HOSTNAME=127.0.0.1 PORT=3188 NODE_ENV=production node "$work/web/server.js" &
web_pid=$!
DATABASE_URL='postgres://postgres@127.0.0.1:55467/poketto_web_test?sslmode=disable' \
  POKETTO_DATA_DIR="$work/data" POKETTO_ADDR=127.0.0.1:18796 \
  POKETTO_WEB_URL=http://127.0.0.1:3188 "$work/poketto" &
api_pid=$!
export POKETTO_E2E_URL=http://127.0.0.1:18796
for route in /api/session /welcome; do
  curl --globoff --fail --silent --show-error --noproxy '*' --retry 15 --retry-delay 1 \
    --retry-connrefused --max-time 4 --retry-max-time 30 \
    "$POKETTO_E2E_URL$route" --output /dev/null
done
# Compare the live release schema with the offline backup allowlist before writing test data.
PGHOST=127.0.0.1 PGPORT=55467 PGUSER=postgres PGDATABASE=poketto_web_test PYTHONPATH=scripts python3 - <<'PY'
import os, subprocess
from backup import POKETTO_TABLES, build_pg_env, inspect_poketto_db
tables, _ = inspect_poketto_db(build_pg_env(os.environ), subprocess.run)
if tables != POKETTO_TABLES:
    raise SystemExit("Backup schema differs from the application schema")
PY
# Verify static paths through the same Go gateway as the browser.
chunk=$(find "$work/web/.next/static" -type f -name '*.js' -print -quit)
art=$(find "$work/web/public/art" -type f -name '*.jpg' -print -quit)
for asset in "$chunk" "$art"; do
  test -s "$asset"
  case "$asset" in
    "$chunk") route="/_next/static/${chunk#"$work/web/.next/static/"}" ;;
    "$art") route="/${art#"$work/web/public/"}" ;;
  esac
  curl --globoff --fail --silent --show-error --noproxy '*' --max-time 10 "$POKETTO_E2E_URL$route" | cmp - "$asset"
done
kill -0 "$web_pid" "$api_pid"
cd web
PLAYWRIGHT_JSON_OUTPUT_FILE="$work/results.json" ./node_modules/.bin/playwright test --reporter=list,json
python3 - "$work/results.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    stats = json.load(source)["stats"]
if not stats["expected"] or any(stats[key] for key in ("unexpected", "skipped", "flaky")):
    sys.exit("Incomplete browser evidence")
PY
kill -0 "$web_pid" "$api_pid"
(cd "$release" && sha256sum --check --strict "$name.sha256")
