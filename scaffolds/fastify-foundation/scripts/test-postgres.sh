#!/usr/bin/env bash
set -euo pipefail
# Fresh, private local socket and data directory; no TCP listener, no existing
# DATABASE_URL or production service can be used.
for binary in initdb pg_ctl psql; do command -v "$binary" >/dev/null; done
root=$(mktemp -d /tmp/foundation-pg.XXXXXXXX)
cleanup() {
  pg_ctl -D "$root/data" -m fast -w stop >/dev/null 2>&1 || true
  rm -rf -- "$root"
}
trap cleanup EXIT
mkdir -m 700 "$root/socket"
initdb -D "$root/data" --auth-local=trust --auth-host=reject --no-locale --encoding=UTF8 >"$root/init.log"
pg_ctl -D "$root/data" -l "$root/server.log" -o "-h '' -k '$root/socket' -p 5432" -w start >/dev/null
admin=$(id -un)
psql_cmd=(psql -X -v ON_ERROR_STOP=1 -h "$root/socket" -p 5432 -U "$admin")
"${psql_cmd[@]}" -d postgres -c 'CREATE DATABASE foundation_test' >/dev/null
"${psql_cmd[@]}" -d foundation_test -f migrations/001_sample_records.sql >/dev/null
"${psql_cmd[@]}" -d foundation_test -f migrations/002_resource_records.sql >/dev/null
"${psql_cmd[@]}" -d foundation_test -f migrations/003_memberships.sql >/dev/null
"${psql_cmd[@]}" -d foundation_test <<'SQL' >/dev/null
CREATE ROLE foundation_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS;
GRANT USAGE ON SCHEMA public TO foundation_runtime;
GRANT SELECT ON foundation_memberships, foundation_roles, foundation_role_permissions TO foundation_runtime;
INSERT INTO foundation_roles VALUES
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','editor'),
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','empty'),
 ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','editor');
INSERT INTO foundation_role_permissions VALUES
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','editor','assets:read'),
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','editor','assets:write'),
 ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','editor','other:read');
INSERT INTO foundation_memberships VALUES
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','fixture-a','alice','editor',true),
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','fixture-a','bob','empty',true),
 ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','fixture-a','charlie','editor',true);

GRANT SELECT, INSERT ON sample_records TO foundation_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON foundation_records TO foundation_runtime;
GRANT USAGE, SELECT ON SEQUENCE sample_records_id_seq TO foundation_runtime;
INSERT INTO sample_records(tenant_id,name) VALUES
 ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','alpha'),
 ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','beta');
SQL
FOUNDATION_TEST_SOCKET="$root/socket" node dist/integration/postgres.js

FOUNDATION_TEST_SOCKET="$root/socket" node dist/integration/resource-postgres.js

FOUNDATION_TEST_SOCKET="$root/socket" FOUNDATION_TEST_OWNER="$admin" node dist/integration/membership-postgres.js
