#!/usr/bin/env bash
# Build a clean runtime tree before any browser, account or key is created.
set -euo pipefail
binary=${1:?Go executable}
web=${2:?Next.js project}
release=${3:?New output directory}
name=poketto-linux-amd64.tar.gz
mkdir "$release"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
standalone="$web/.next/standalone"
test -s "$binary"
test ! -L "$binary"
test -s "$binary-tools"
test ! -L "$binary-tools"
mkdir "$stage/web"
install -m 755 "$binary" "$stage/poketto"
install -m 755 "$binary-tools" "$stage/poketto-tools"
cp -R "$standalone"/{server.js,package.json,node_modules,.next} "$stage/web/"
mkdir -p "$stage/web/.next/static"
cp -R "$web/.next/static/." "$stage/web/.next/static/"
cp -R "$web/public" "$stage/web/public"
# Never follow links into the checkout or include credentials and build caches.
unexpected=$(find "$stage" \( ! -type d ! -type f -o -name .git -o -name '.env*' \
    -o -name .npmrc -o -name '*.pem' -o -name '*.key' -o -name .cache \
    -o -path '*/.next/cache' \) -print -quit)
if [[ -n $unexpected ]]; then
  echo 'Unexpected runtime file or directory' >&2
  exit 1
fi
test -s "$stage/web/.next/BUILD_ID"
test -s "$stage/web/server.js"
test -s "$stage/web/node_modules/next/package.json"
tar -C "$stage" -czf "$release/$name" poketto poketto-tools web
(cd "$release" && sha256sum --binary "$name" > "$name.sha256")
