# Factory migration convergence: proposed allocation (not deployment authority)

The existing mainline migrations through 025 and the reported-usage migration
026 are retained as the base of this disposable-schema experiment. Parallel
PRs independently allocated 025 or 026 to different features. A successful
fresh database migration does not establish that any historical database may
be renumbered. Never rewrite an applied migration or its recorded identity.

Candidate allocation, preserving SQL bytes from each exact source commit:

| Candidate | Source migration | Source commit |
| --- | --- | --- |
| 026 | 026_model_usage_reported_details.sql | #302 67b8425a29c9829f9625d45a12c6d43f00860afd |
| 027 | 026_worker_lifecycle_dispatch.sql | #269 eb9eb92556e78fa9ae7657d60351f7418a4e01e5 |
| 028 | 026_gitea_webhook_receipts.sql | #246 66295462caaac975b44eda6f8e891c4917498735 |
| 029 | 025_device_enrollment.sql | #194 e16fbdcd183aaf0795db877120041e91757016fa |
| 030 | 026_device_operation_receipts.sql | #194 e16fbdcd183aaf0795db877120041e91757016fa |
| 031 | 025_create_goals.sql | #157 616abba646a1fb0bd1180b0a0f33beb54566e755 |
| 032 | 026_create_agent_runtime_event_ledger.sql | #157 616abba646a1fb0bd1180b0a0f33beb54566e755 |
| 033 | 026_external_pr_triage.sql | #243 2905310d77b246861d0e03d9bf4c6453bd9acf9d |

A local isolated PostgreSQL 18 fresh database successfully applied the
candidate sequence through 033. The actual current source tree separately
passed its migration-through-026 test and the reported usage persistence and
organization-scoped model usage tests. The test container was removed.

These are provisional numbers, not repository migration files. Before a
migration-bearing union is published, audit exact successor ancestry and
authoritative applied migration history, reconcile all application paths,
update the canonical schema and generated queries, verify SQLite compatibility
where required, and prove upgrade/replay and rollback behavior on disposable
databases. Production migration, paid inference and settlement are not enabled.
