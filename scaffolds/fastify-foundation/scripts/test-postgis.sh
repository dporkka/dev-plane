#!/usr/bin/env bash
set -euo pipefail
# Explicit disposable loopback fixture. Never pull an image or use DATABASE_URL.
# The caller supplies an already-present content-addressed image.
image=${FOUNDATION_POSTGIS_IMAGE:?supply a verified local image SHA256}
[[ "$image" =~ ^sha256:[0-9a-f]{64}$ ]]
test "$(podman image inspect "$image" --format '{{.Id}}')" = "${image#sha256:}"
export POSTGRES_PASSWORD
POSTGRES_PASSWORD=$(openssl rand -hex 24)
cid=''
cleanup() {
  if [[ -n "$cid" ]]; then podman stop --time 5 "$cid" >/dev/null 2>&1 || true; podman rm "$cid" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
cid=$(podman run --pull=never --detach --rm --cpus=1 --memory=512m --publish 127.0.0.1::5432 --env POSTGRES_PASSWORD --env POSTGRES_DB=foundation_spatial "$image")
for attempt in $(seq 1 30); do
 if podman exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d foundation_spatial >/dev/null 2>&1; then break; fi
 sleep 1
done
podman exec "$cid" pg_isready -h 127.0.0.1 -U postgres -d foundation_spatial >/dev/null
podman exec -i "$cid" psql -X -v ON_ERROR_STOP=1 -U postgres -d foundation_spatial < migrations/004_spatial_points.sql >/dev/null
{
 printf "CREATE ROLE foundation_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS PASSWORD '%s';\n" "$POSTGRES_PASSWORD"
 printf 'GRANT USAGE ON SCHEMA public TO foundation_runtime;\nGRANT SELECT,INSERT,UPDATE ON foundation_points TO foundation_runtime;\n'
} | podman exec -i "$cid" psql -X -v ON_ERROR_STOP=1 -U postgres -d foundation_spatial >/dev/null
binding=$(podman port "$cid" 5432/tcp)
[[ "$binding" =~ ^127\.0\.0\.1:([0-9]+)$ ]]
FOUNDATION_SPATIAL_PORT="${BASH_REMATCH[1]}" FOUNDATION_SPATIAL_PASSWORD="$POSTGRES_PASSWORD" node dist/integration/spatial-postgres.js
