# Nuggit Rust transport to PostgreSQL acceptance

This qualification-only successor preserves #310 and the prior receipts.
Producer: dporkka/nuggit#1 exact b2b39349b4fab15358b577c8e33f02c061e12393,
tree 1b6fcb3340d0d9a4e1fc2454633e7f51dd8da70c. Build the example
webhook_wire_fixture from that source, not an arbitrary executable.

In a fresh disposable PostgreSQL cluster with a private Unix socket
nuggit-pg.XXXXXXXX/socket, no TCP listener, create both nuggit_ciqual and
nuggit_wire_ciqual. Run the existing gateway suite with:

    NUGGIT_PG_TEST_SOCKET=/absolute/path/to/socket NUGGIT_RUST_PRODUCER=/absolute/path/to/webhook_wire_fixture GOWORK=off go test -count=1 -v ./...
    GOWORK=off go vet ./...

Only a local loopback HTTP receiver is used. The fixture calls the actual
Rust transport implementation with synthetic valid WAL-shaped events,
each about 6 MiB, so all three must be delivered as separate bounded arrays.
The second acknowledgement is deliberately replaced by a 503 after the
actual database commit. Retrying the range must produce five requests and
exactly three unique durable receipts using a non-owner PostgreSQL login.

Observed on Contabo PostgreSQL 18.4: full gateway suite 62 reported passes,
zero skips, vet passed (full log SHA256
ddb84eb5e8edade94fc72b31c12211d85cc88cbb5aa9b6afee852aca83d60c04).
The final loopback-guarded Rust example passed the focused test separately,
SHA256 e19e7cee699443683035f8f059db5bf10364f3fe98648c049d2e2ff954e25b66.
The exact Rust transport modules were compiled in a separate lockfile-derived
minimal Cargo harness, 7 tests passed. Full walgit-server build, actual WAL
generation and cursor/backfill qualification remain mandatory. No live
route, migration, deployment, approval or dispatch authority introduced.
Without fixture environment this new integration test is explicitly skipped.
