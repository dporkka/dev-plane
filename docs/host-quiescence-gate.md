# Independent host quiescence gate

Draft successor to #290 exact head 043403bbd577d24d592d364627ddd05b32215373/tree 09638e64bca07d026ec6b1bc9a0c1354512867e0. Preserve #289 as separate provider-evidence alternative, #282/#278/#280 and all other prior qualification. #289 and #290 have divergent migration 031 definitions; do not merge both. This successor retains #290's migration 031 unchanged, appends 032.

RED regression: provider-only completion succeeded under #290. Updated CompleteAssignedDispatch fails closed. CompleteQuiescentAssignedDispatch requires a separate controller-pinned per-worker host attestor key distinct from the CI key and key ID. Host receipt signature is domain-separated and bound to worker, reservation, origin generation, command digest, exact signed terminal receipt digest, host evidence digest and a recent observation not preceding provider finish. Provider and host receipts persist in one transaction under the worker row lock together with reservation completion. Maintenance candidacy requires both receipts; prior provider-only completions cannot be claimed by updated code. Nonempty migration 032 rollback is refused. No physical removal method added.

Qualification: actual PostgreSQL 18.6 and SQLite/schema parity, 59 database and 90 worker top-level passes, three external-service tests skipped, Go vet. Semantic RED reproduced, missing/malformed/wrong-scope/future host evidence and shared CI key denied, concurrent completion remains single-winner, exact host receipt row verified, nonempty 032 downgrade denied. Separate existing tests retain historical 028/030 evidence; the newest downgrade fence can stop attempts at 032 before older guards. Fixture-generated host signatures attest synthetic observations, not actual process-tree termination. No production authority or new endpoint activated.

Required before release: independent trusted host attestor with durable pre-launch execution identity and descendant/cgroup quiescence observation; verified host evidence readback; actual scheduler and RunLeaseManager wiring; older binary/direct SQL role restrictions; process-crash and physical allocator acceptance; verified removal receipts and uncertain reconciliation. Existing 031 provider-only records are not upgraded automatically. Capacity release is only safe when trusted host authority establishes no remaining or restartable workload; signature verification alone cannot establish that fact. The old binary can bypass the updated API; rollout requires mixed-version fencing. No production migration, deletion, or deployment.

Evidence workspace /home/davidporkka/dev-plane-host-quiescence-20261203.Eysi1a
RED efdf5b9499fa9f4db74bd63dd7c8a2d47353080a3535f28357a7112825a2882e
SQLite 6447fef6d319a9b771c9231571f1dbdc532b06bc5883e5cfe0f5b200fb0f383d
DB GREEN 22c275bf062534a5c3247b1ce97e8abde42a251bafd0d8c082139949cc664c5e
Worker GREEN 39e1738e0b16820cbe1ed51034d007356dd24ce700c718c9990598be988c27d3
