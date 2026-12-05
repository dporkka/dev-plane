# Checkpoint frontend COMMIT and deadline characterization

HIGH risk; validation only. Exact #439 is the direct parent. Preserve
#436 and every predecessor including the protected recovery harness.
Separate #437/#438/#442/#444 runtime and retirement convergence is
already present in GitHub; do not duplicate or imply independent
approval. #440/#441/#443/#445/#446 remain separate. No changes to
production logic, roles, migrations, verification plans or workflow.

The test-only plaintext loopback relay validates bounded PostgreSQL v3
startup and frontend frames, forwarding all traffic except a complete
simple-query COMMIT. It has a single restricted fixture connection and
bounded network deadlines; it logs no packet or credential contents.

For the first fault it closes the connection without forwarding COMMIT.
The verifier reports failure. A separate owner transaction locks the
run row to wait for rollback and observes zero durable rows for this
effect. The existing #439 lost-backend-acknowledgement test retries
the same admitted signed receipt, observes a successful server COMMIT
whose response is dropped, and verifies exact durable bytes and one
idempotent replay. The original separate SIGKILL/WAL fixture is retained.

For the second fault, the fixture shortens the actual UUID-backed run
lease and intercepts the frontend COMMIT after the final application
database-clock check. It queries PostgreSQL clock_timestamp() until
the recorded deadline has passed, then forwards COMMIT. Current behavior
is a successful response and one durable checkpoint after expiry.
This is a reproduced HIGH-risk deadline gap, NOT a qualified strict
deadline guarantee. The test is explicitly characterization: it
reports the known gap or rejection with zero rows after a future fix,
and rejects inconsistent results. Do not interpret green functional
tests as authority to activate or merge. A reviewed database-side
transaction-end fence may narrow this window; a deferred trigger alone
does not prove the exact WAL durability instant. Define the admissible
linearization point and revocation semantics before implementing a fix.
No independent live grant or approved CA issuance is established.

The protected scripts/tests/chimera-checkpoint-restart.sh gate remains
unchanged and unresolved; do not dispatch a stacked check to bypass it.
Independent #439 review requested; Codex credential unavailable and
CodeRabbit rate limited. No approval claimed. All tests use disposable
local PostgreSQL fixture credentials, no production or paid action.
