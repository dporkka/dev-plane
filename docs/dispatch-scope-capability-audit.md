# Scoped dispatch capability audit

Read-only PostgreSQL 18 qualification, stacked on exact #299. AuditScopedDispatchCapability compares the exact embedded function body and catalog attributes, pinned controller and owner names, NOLOGIN owner and privileged role attributes, absence of owner memberships, exact execution ACL without grant option, pinned search_path and direct or inherited controller tenant write privileges. The original general SECURITY DEFINER finding is intentionally unchanged. The two audits are complementary; neither automatically authorizes rollout.

Seven actual negative controls: PUBLIC execution, controller grant option, owner LOGIN, SET-only owner membership, tenant column UPDATE, changed search_path, and substituted function body. The fixture log says six, but the test contains seven checks. All restored original definition and ACL before lifecycle completion. 62 database reported passes zero skips, 90 worker passes three external-service skips and vet. Real cgroup recovery, #285 restricted binary and scope lock timeout retained. No migration changes or live role grants.

Limitations: point-in-time catalog inspection; no proof of absence of all privilege escalation paths, no exhaustive owner ACL audit, no automatic grant-change fence, no owner/table/schema provisioning, no production role installation. The approved deployment must independently pin schema/table ownership, dependencies, owner grants, RLS and other roles, functions, and extensions. Controller execution-lease write privileges and actual scheduler/allocator wiring still require qualification. No review bypass or production mutation.

Evidence /home/davidporkka/dev-plane-scope-capability-audit-20261203.GcZjI9Uj
Patch 04986a6b5fd903cf76868f114c4b56c06fb653c7b2e00f198bdbe1f855c0219e
DB log 0081afac357948ced217eb096bfb488dc67e099d7b199b156b5073c5bba68089
Worker log 161ff3cfcd37a51892155baff157c7e1daca114036b1162c12ca2f924c5debb8
