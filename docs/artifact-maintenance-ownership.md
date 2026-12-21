# Durable artifact maintenance ownership

Draft successor to #287 exact head 314b742d591f682035a72267277bf2df73a185b6; preserves #282/#280 and all predecessor qualification. This portable Go database implementation consumes the exact redeemed artifact dispatch binding and its matching consumed durable scheduler assignment, including worker, reservation, origin generation, command, run, tenant, repository and lease digest. Registration and qualification require the original live execution lease and authoritative tenant scope. Cleanup candidacy requires a completed dispatch, released completed run lease, matching evidence digest, current worker maintenance generation, and no outstanding dispatch. A durable exclusive claim or uncertain outcome blocks bound lifecycle transitions. Unknown outcomes cannot be retried. No success/removal path or physical deletion is implemented.

The controller-only methods are not authentication endpoints. A trusted host adapter must establish physical identity, qualification evidence, non-force removal proof and actual allocator exclusion; no digest alone is proof. The existing #287 assignment issuer and terminal completion remain separate gates. In the isolated test only, the managed dispatch status is changed to completed to exercise maintenance claim handling after proving that the real legacy completion API refuses the operation. No production completion bypass was added.

Migration 030 is appended after #287 migration 029. The earlier isolated #286 qualification had provisionally used 029; its source and evidence were preserved, not published as a competing migration. Both final migration 028 and 030 nonempty downgrade protections are exercised on PostgreSQL and SQLite. Go lifecycle guard protects updated bound callers; older binaries/direct SQL can bypass it, so guarded mixed-version admission, least-privilege DB roles, production scheduler/RunLeaseManager wiring, terminal receipt verification, physical allocation and crash acceptance, independent review and full deployment qualification remain required. Preserve #272 host-budget and #276 archive verification; neither is enabled or replaced here.

Qualification on the admitted ThinkPad: expected missing-method RED, focused SQLite + schema parity, actual PostgreSQL 18.6 full database 59 top-level passes/no skips, worker 90 top-level passes including bound PostgreSQL local execution and 3 live external-service skips, Go vet. Disposable test cluster stopped. All source and logs retained locally; no existing data removed or production database modified.
Workspace /home/davidporkka/dev-plane-artifact-maintenance-convergence-20261203.j4My2d.
Implementation SHA256 e2b8c8d5a938f50d493938b19fb4e5103468b0be7abcd4b46db0cbd43e89b658
Migration SHA256 7829842b23181123da695a86e3ddaaa8b1718aab29b4007b442af7611d1968cc
RED 49845f5460fcd5271dc473865922edbe6853eb93e0aef2bff66fe4a0751e262f
SQLite a4adf814fe28aa17f80d542ff236c458802e06892592566006884ad3e4e1393a
DB GREEN 6ee403f7210859933c09d02e9e7621996e676f356428247fb72a454bfbc9c2e2
Worker GREEN ad4c39679e6691248eff95b1947067df1ed673718f7ad382717c59340cf3b3db
