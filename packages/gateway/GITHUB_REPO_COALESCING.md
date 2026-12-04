# Scoped in-flight GitHub repository reads

The opt-in coalescer binds one trusted tenant, credential identity, owner,
repository and exact non-refreshable bearer token (in-memory SHA256
fingerprint). It accepts no caller transport or context values for the
shared upstream fetch. Concurrent equivalent GETs share a bounded
10-second fetch; each waiter has its own cancellation and gets a copy
of the result. No completed result or failure is cached. A rotation
requires a new coalescer. The owner must establish trusted bindings,
lifetime and revocation independently. This is not authorization
evidence and must not be used to authorize writes, reviews or merges.

Snapshot exposes process-local counts of upstream fetches and joined
waiters and the existing quota observation, with no token or URL.
No global pooling, persistence, metrics-server endpoint or production
wiring. If all waiters cancel, the bounded upstream fetch can finish.
Full per-credential fleet admission and external telemetry remain open.

Qualification: full gateway tests with disposable PostgreSQL 18.4 and
preserved Rust transport fixture: 69 reported passes, zero skips, vet.
RED SHA256 20ec875eccb20f26fb6dac60f96c5f6981b2b019abf8203fce1514200af2be12
GREEN SHA256 9d1a5559f1a1e0926a60c79cefbf75f4cf4db8f24c54e615ca6c9720f60471c1
