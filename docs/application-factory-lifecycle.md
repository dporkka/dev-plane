# Application Factory lifecycle advisory v1

The lifecycle subcommand compares two version-1 declarative manifests for
the same application name, without generating files or contacting providers:

```sh
cd apps/cli
go run ./cmd/application-factory lifecycle /trusted/baseline.json < /trusted/desired.json
```

Both inputs use the existing bounded, strict manifest decoder and deterministic
planner. The baseline path is an operator-selected bounded regular file. The
output is versioned JSON in advisory-only mode, with SHA-256 digests of the
compact canonical baseline and desired plans and dependency-ordered step IDs:

- added: steps introduced by the desired dependency closure;
- removed: steps absent from the desired closure, in reverse dependency order;
- changed: retained steps with different provider labels or prerequisites;
- requalify: new, changed and transitively affected desired steps, in dependency
  order. This includes qualification/deployment-plan steps when affected.

A semantically equivalent manifest produces equal plan digests and empty
change lists. Names must match; the name is not proof of deployed application
identity. A removal list is not an instruction to delete code or data.
The report does not inspect a checkout, historical receipt, installed version,
template pin, deployment, database, or provider implementation. In particular,
an unchanged provider label does not establish provider version or artifact
compatibility. The baseline is declared intent, not verified installed state.
No operation is executed, authorized, scheduled or approved. A later upgrade
workflow must bind verified installed receipts and target pins to actual exact
commits and independently reviewed migration/rollback evidence.

## Receipt-bound comparison and capability catalog

```sh
application-factory capabilities
application-factory verified-lifecycle baseline.json receipt.json checkout owner/repo FULL_SHA < desired.json
```

The catalog shares the planner dependency map and identifies embedded providers
by version and digest. Its license claims remain unverified. The comparison
reuses the exact initial-commit handoff verifier and compares pinned providers;
it rejects unsupported generation and unreconstructible historical receipts.
It does not inspect deployed state or authorize operations. Public headless
generation remains the only executable scaffold in this candidate.
