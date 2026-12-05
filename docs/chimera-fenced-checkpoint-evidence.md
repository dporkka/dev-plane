# Chimera continuation: transactional checkpoint evidence

This candidate preserves #408, #409, #410, #411 and #412 exactly, including
the original separate #404 and #405 histories. The first merge resolves CLI
parity and budget fixture naming; the second retains the migration custody
guard and hosted lint repairs. No production authority is activated.

The new internal checkpoint evidence writer uses the same transaction and
planning generation as factoryActivationTx. It requires independently
resolved recipe, admitted intent, issuer policy and custody from a
server-owned resolver scoped to organization, preparation, activation and
effect identity. The resolver is nil by default. Metadata is authenticated
before custody access through the existing buildrecipe verifier. The
artifact cap is 4 MiB and the receipt cap is 64 KiB. Verified receipt,
signature, issuer public-key digest and generation are stored atomically;
identical retries in the same active generation are idempotent. Stale
generations and revoked/missing trust fail closed, including retries. No
HTTP route, external execution grant, agent run, dependency landing or
production key resolver is introduced.

This is a planning-fenced evidence transaction, not a worker checkpoint
commit. A production path still requires trusted, revocable issuer policy
and immutable artifact resolver wired to the actual execution lease and
previously admitted intent, transaction-safe policy revocation, deadline
semantics under lock contention, and independent security review. Never
treat the internal evidence writer as permission to execute or release a
build. Migration 035 is qualified on disposable databases; legacy migration
027 identity is ambiguous and the #412 custody guard must deny upgrades
until explicitly reconciled. No production migration was performed.

SQLite and fresh PostgreSQL checkpoint fixture passed; the fixture obtains
issuer-active state inside the transaction and checks signature-before-read,
revocation, idempotence and stale generation. Historical migration tests on
real PostgreSQL passed for both canonical 027 to 035 and legacy outbox 027
denial with preserved data. The full suite passed after convergence and
migration-version assertion update. Race and handler vet passed. A final
redundant embedded-field selector was removed in response to the exact
#412 hosted lint diagnostic; local DB tests and vet passed. Local
golangci-lint is version 1.64.8, incompatible with the v2 config. The
independent Codex review attempt failed before review because its configured
credential was unavailable. No approval is claimed.

Existing rootless Chimera image 60e57399ed7a6ea10d6a134947a4004931baa6a2fc24090fd925e2e98a327d87:
signed APK/index verification passed; truncated objects rejected. Native
Rust 1.100.1 synthetic program compiled and ran with musl interpreter.
Previous xattr preservation warning, source license conclusions, native Go
toolchain and full application qualification remain pending. No new package
or image publication.

Bounded systemd user-unit Bubblewrap probes: 64 MiB memory ceiling killed a
96 MiB allocation; TasksMax=12 rejected additional children with EAGAIN
after nine children. Both transient units removed. CPU quota configured
but not stress-measured; these tests do not qualify all descendant escape,
cancellation or production adapter behavior. FreeBSD VM allocation remains
deferred due to conservative Btrfs metadata admission (94.45% of allocated
metadata on last observation, despite substantial unallocated device space).
Nuggit #17 and NuLang #2911 audited and left independent. No paid commitments,
production mutations or branch-protection changes.
