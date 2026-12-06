# Selective output presentation (opt-in, unintegrated)

The execution module provides an optional post-execution helper. Native
commands run exactly once outside this package. A trusted caller supplies
the captured native stdout, stderr and exit code. The helper publishes a
complete content-addressed JSON record before filtering; it uses a private,
operator-owned directory, atomic no-replace hard links, file/directory sync,
and digest verification. Replays with identical content are idempotent.
This is local tamper-evident custody, not WORM storage, a durable run receipt
or a replacement for the existing evidence authority. The trusted operator
must protect the directory from same-user/untrusted writers and bind the
digest to the authenticated execution attempt before any production use.

Only explicitly enabled successful, sufficiently large stdout with empty
stderr and a supported profile is eligible. Native failures, stderr,
unsupported profiles, filter stderr diagnostics and failed, empty or expanding projections retain raw
output. An RTK subprocess receives only fixed pipe/filter arguments and
captured bytes on stdin, never original command arguments. A minimal
environment, temporary directory, output cap and timeout limit the adapter;
they do not establish sandboxing, executable provenance or network egress
policy. Do not enable it for privileged or untrusted output until the pinned
binary, egress and canonical evidence integration are qualified.

The local raw record has an 8 MiB total stdout/stderr limit. Oversize input
is rejected, not truncated or promoted as qualifying evidence. Native
execution and complete output persistence outside this helper remain the
caller's responsibility. No scheduler, verifier, agent, provider or release
gate is modified or automatically configured.

Qualification on exact #457: initial RED for missing symbols, initial GREEN
attempt exposed a non-private test-directory fixture, corrected fixture and
added concurrent idempotency/unsafe root/oversize checks. Full execution
module 36 PASS entries including subtests, zero skips, go vet passed.
Argument integrity uses a local executable fixture; live RTK integration,
complete Dev Plane qualification and independent review are still required.
