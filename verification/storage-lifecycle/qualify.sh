set -eu
cd "$1"
c="dev-plane-scope-${1##*.}"
export FIXTURE_CONTAINER="$c"
podman run --pull=never --rm -d --name "$c" --network none --memory 512m --cpus 1 --tmpfs /var/lib/postgresql:rw,size=256m -e POSTGRES_HOST_AUTH_METHOD=trust 470ab4e66a1a915004339e9623d15dc4a727215d5c4e18366be1a4006bb4002b >container-id
trap 'podman logs "$c" >postgres.log 2>&1 || true; podman stop --time 5 "$c" >/dev/null 2>&1 || true' EXIT
for i in $(seq 1 30); do if podman exec "$c" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then break; fi; sleep 1; done
podman exec "$c" psql -h 127.0.0.1 -U postgres -Atqc 'SELECT version()'
podman exec -i "$c" psql -X -v ON_ERROR_STOP=1 -U postgres <fixture.sql >setup.log
if python3 registry_test.py >red.log 2>&1; then echo 'Unexpected RED success'; exit 1; fi
grep -q 'function artifact_register_ci_volume' red.log
podman exec -i "$c" psql -X -v ON_ERROR_STOP=1 -U postgres <registry.sql >migration.log
podman exec "$c" psql -X -v ON_ERROR_STOP=1 -U postgres -c "INSERT INTO artifact_worker_generations VALUES ('worker','gen1')" >>setup.log
python3 registry_test.py >green.log 2>&1 || { cat green.log; exit 1; }
cat green.log
sha256sum registry.sql registry_test.py fixture.sql red.log green.log
