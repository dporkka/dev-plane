# Artifact dispatch-to-run authority binding

Draft successor on #278 (authenticated dispatch redemption/crash proof). It is a prerequisite to converging the #280 maintenance registry, not an enabled collector. Preserve all predecessor branches.

BindArtifactDispatchRun uses the canonical worker row and an already redeemed, command-digest-bound reservation, then locks the existing live run lease and checks the run's canonical tenant/repository hierarchy. A run and reservation can each be bound only once. The lease digest, not plaintext, is stored. SQLite and PostgreSQL share the same transactional API. Proposed migration 028 refuses downgrade once bindings exist. Reconcile migration numbering against all outstanding successors before integration.

The controller-only method is not a worker endpoint. It must be called only after the trusted dispatch coordinator establishes the exact worker principal and run-to-command association. The stored command digest is matched against the redeemed reservation; this does not prove that the arbitrary run supplied by a caller was the run authorized by the command envelope. Existing redemption, scheduler and RunLeaseManager callers are unchanged. The maintenance registry must subsequently consume the binding under the same lock and check the immutable lease digest and scope. There is no physical allocation or deletion, authentication listener, or production migration activation.

Qualification: expected missing-method RED; SQLite binding and schema drift tests; actual PostgreSQL 18.6 binding test; full DB suite 54 top-level PASS, no skips; Go vet. Focused and full disposable PostgreSQL clusters stopped. No existing workloads/DB state touched.
Evidence workspace: /home/davidporkka/dev-plane-artifact-dispatch-binding-20261203.yJndyy.
Full suite SHA256 b1d6d28c3ea8a1adc39223ae4e5fa3434b58c215744edd94603380a77e9b74f5.
Migration SHA256 0ce0cbc2cd8743a977c090be37bf2b35f95fcddbabd6790d4b0c5ac82ed73f8e.
Remaining: independent review, explicit run-to-command authority before physical launch, database role and tenant authorization, migration downgrade guard focused regression, #280 registry integration, actual cross-system crash acceptance, #272/#276 convergence, worker suite and guarded deployment.
