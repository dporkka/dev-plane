# Native output custody and bounded repair reservation qualification

The native output verifier authenticates the existing signed remote CI
observation against a trusted exact head, provider, pipeline definition,
pipeline/run/job/attempt and signer. It verifies the signed
native-output.json artifact's size and digest, requires canonical raw
stdout/stderr/exit JSON matching outputview.Result, checks bounds and the
native exit code, and rejects projections, stale attempt pins and altered
data. Failed observations are not release-eligible. The trusted attestor
must obtain the unprojected capture independently. No worker, attestor,
release gate, repair resolver or dispatch is activated by this primitive.

## Disposable reservation proof only

The three files in packages/db/qualification/repair-reservation are an
explicit non-production PostgreSQL fixture. The proof models one locked,
trusted claim row and one persistent reservation per tenant/repository/
work item/head, exact generation/holder/pipeline/run/job/attempt/evidence
replay, conflicting-attempt rejection, bounded five-minute expiry, zero
spend and no execution authority. Its claims are synthetic, not the
canonical work_items table or signed receipt resolver. The fixture does
not authenticate a caller, verify receipt signatures inside SQL, implement
a transaction-end revocation/deadline fence, or grant execution. No
automatic migration is introduced. Never provision this schema in a
deployment. A live reservation must consume the existing canonical
transaction-scoped admission/lease and trusted CI failure classification,
revalidate expiry and revocation at the effect commit, enforce project
budget and concurrency, and use an independently approved landing path.

Reproduce only in an isolated rootless Podman container using an already
admitted PostgreSQL 18 image pinned by digest, no external networking or
host ports, a fresh private persistent bind directory and fixture database
factory_repair_test. Use an explicit container name prefixed
factory-repair-qualification-, label io.devplane.fixture=repair-reservation-v1,
run as postgres, and set PGDATA inside the isolated mount. Do not use an
existing database or production credentials. Set
FACTORY_REPAIR_FIXTURE_CONTAINER to this container name. Apply
repair-fixture.sql using psql inside that container. Run
python3 repair-qualification.py red (must fail on absent reserve function),
apply repair-reservation.sql, then run python3 repair-qualification.py green.
Stop and restart only the disposable container preserving its bind data,
then run python3 repair-qualification.py restart. Finally stop it. The
harness rejects nonmatching names, labels and network modes; the SQL
fixtures also check the database name. All data and credentials are synthetic.

Qualification: exact #465 repoprotocol subtree is identical to the local
convergence subtree used for testing. Initial custody RED, GREEN, full
repoprotocol module 190 PASS entries including subtests, zero skips, go
vet passed. Real PostgreSQL 18.7 disposable RED/GREEN: 25 assertions in
each of the original and portable reruns (including 8 concurrent callers,
one fresh reservation, 7 replays, restart and revocation). These are repeat
runs, not 50 distinct assertions. Database stopped. Original bind-mount
permission failure preserved privately. No production mutation.

Separate cumulative #464/#465/#448/#450/#453 merge tree was reproduced
and execution/repoprotocol modules passed, but full API/worker/recovery
runtime qualification and independent review remain outstanding. That
cumulative merge is intentionally not published here.
