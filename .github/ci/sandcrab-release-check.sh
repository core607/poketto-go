#!/usr/bin/env bash
# The provider's downstream job checks out the reviewed commit and hands us
# its verified ZIP. Check our own pin before executing any release binary.
set -euo pipefail
: "${SANDCRAB_BUNDLE:?Missing verified release archive}"
: "${SANDCRAB_EVIDENCE:?Missing evidence directory}"
digest=$(awk '$1 == "SHA256:" {print $2}' .github/workflows/sandcrab.yml)
[[ $digest =~ ^[0-9a-f]{64}$ ]]
printf '%s  %s\n' "$digest" "$SANDCRAB_BUNDLE" | sha256sum --check --strict -
image=$(awk '$1 == "image:" {print $2}' .github/workflows/sandcrab.yml)
[[ $image =~ ^public\.ecr\.aws/docker/library/postgres:17@sha256:[0-9a-f]{64}$ ]]
db=$(docker run --detach --rm --env POSTGRES_HOST_AUTH_METHOD=trust --env POSTGRES_DB=poketto_test \
  --publish 127.0.0.1::5432 "$image")
trap 'docker stop --timeout 5 "$db" >/dev/null' EXIT
port=$(docker port "$db" 5432/tcp)
[[ $port =~ ^127\.0\.0\.1:[0-9]+$ ]]
for _ in {1..60}; do
  docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres && break
  sleep 1
done
docker exec "$db" pg_isready -h 127.0.0.1 -U postgres
export POKETTO_TEST_DATABASE_URL="postgres://postgres@$port/poketto_test?sslmode=disable"
export PGPORT="${port##*:}" PGUSER=postgres
go version
bash scripts/test-sandcrab-release.sh "$SANDCRAB_BUNDLE" "$digest" | tee "$SANDCRAB_EVIDENCE/native.log"
