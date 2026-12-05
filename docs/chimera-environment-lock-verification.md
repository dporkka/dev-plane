# Canonical advisory environment lock verification

`application-factory verify-environment-lock <recipe-file> <recipe-sha256> <lock-file>`
recomputes the existing canonical lock using the manifest on stdin and compares
its exact bytes. It succeeds silently; mismatches are errors without stdout.
The lock must be the canonical output of `lock-environment`, not reformatted
JSON or the distinct #408 advisory-content-verified report. The expected
recipe digest comes from the operator's independently pinned input. No lock,
manifest, plan, or content report confers execution or publication authority.

The process-level regression is part of the existing Application Factory CLI
Go test suite, thus runs through `make test` without a new CI authority. It
builds the two existing CLI entrypoints from this checkout using offline Go
module settings, compares actual plan bytes, checks plan/lock identity and
rejects wrong pins, changed manifests, authorization tampering, altered
provider versions, duplicate keys, trailing data and invalid recipes. It also
executes #408's existing content verifier against four synthetic pinned byte
objects, checks advisory lock parity and rejects tampered dependency bytes.
These are byte identity checks, not proof of dependency closure or a runnable
sandbox. Woodpecker, Dagger and remote execution still need actual qualified
runner integration; they may use the same read-only CLI gate.

Exact #408 is the parent, preserving #407/#406 and #403's ordered #402/#401
ancestry. Original #407 local commit and alternative checkpoint union remain
unchanged. A preceding local-only lock implementation was independently
preserved before adapting to #408; both distinct advisory modes are retained.

## Independent requalification of existing security branches

The exact #406 PostgreSQL approval fixture and exact #404 PostgreSQL claim
fixture were executed separately against the cached PostgreSQL 18.7 image in
an ephemeral rootless container, with a loopback-only port and bounded tmpfs,
CPU, memory and process limits. #406 passed concurrent single-winner approval,
replay and row-lock expiry checks. #404 passed its claim/reclaim and generation
fence checks after migrations through 032 in a fresh database. The container
was removed. These are independent reruns, not formal security approval or a
combined-tree checkpoint persistence test. #404's hosted lint failure and the
migration 027 history conflict remain gates. #405's signed OPA evidence is
separate; no new issuer or lease authority is created. CodeRabbit review of
#407 was rate-limited. Formal independent approval remains outstanding.

The existing run token/expiry and the separate internal planning generation
must not be conflated. #404 expressly denies external execution authority;
#408's custody checks still need a trusted resolver and an atomic, existing
ownership transaction. No durable receipt store or production migration is
introduced here. No additional dependency or paid provider call is needed.
