# Guarded native-output attestation boundary

The generic CI attestor rejects the reserved native-output.json artifact.
The explicit AttestNativeOutput path uses the existing authoritative exact
attempt query and pinned signing policy, requires an independently supplied
trusted host custody reader, validates the terminal outcome and artifact
bounds, and verifies original bytes using the existing signed native
capture verifier before returning any signature. It rejects the security
scan artifact, preserves the existing guarded security attestor, and never
turns a failed observation into release eligibility.

The host reader is a server-owned dependency, not an agent or job callback.
It must enforce bounded I/O, tenant and exact-attempt custody, and independently
retrieve the complete native capture. This candidate does not wire a live
reader, worker output storage, attestation service deployment, repair
reservation, or release/landing authority. No production configuration or
signer key changes are introduced.

Qualification: RED on missing guarded API; GREEN on all new focused tests,
including missing/tampered custody, stale attempt, foreign policy, missing
artifact, security artifact and incorrect exit status. Full verifier module
on both the cumulative recovery union and exact #466 plus this patch:
120 PASS entries including subtests, two existing environment-dependent
skips (real OPA and Woodpecker), go vet passed. Live provider and complete
repository checks remain pending. Independent review required.
