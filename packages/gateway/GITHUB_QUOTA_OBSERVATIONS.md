# Opt-in GitHub quota observations

This increments the existing GitHub gateway, without changing API routing,
credentials, response processing, errors or retry behavior. A trusted
caller attaches a recorder to a context and obtains a process-local
snapshot. Use one recorder per independently verified quota identity:
do not pool tenants, installations or credential visibility scopes.

Counts describe logical gateway HTTP calls, not every redirect, OAuth token
exchange, underlying retry or API request elsewhere in the application.
The last response in completion order is not an authoritative quota
balance. Known numeric rate-limit headers and numeric Retry-After are
recorded; missing, ambiguous, malformed and negative values remain unknown.
429 and 403 with an explicit quota-exhaustion or Retry-After indicator
are counted as throttling, not every 403. The recorder retains no tokens,
URLs, repository names, response bodies or arbitrary header strings.
Different-origin redirect responses are not accepted as quota headers.

Tests exercise real loopback HTTP, separate recorders, malformed headers,
concurrent 429s, transport errors, and unchanged uninstrumented calls.
No request coalescing, cache sharing, metrics export, durable quota
accounting, or live scheduler wiring is introduced. Before coalescing,
bind exact credential visibility, resource identity and freshness;
never coalesce writes or authorization decisions.

Qualification: actual PostgreSQL 18.4 and guarded Rust transport fixture,
64 gateway reported passes zero skips, Go vet passed.
RED SHA256 f7e306e7dd8f76bd3f6cbba475a9ac444b09389da7f0748dc04a6546de442238
GREEN SHA256 d92cdc9313155bfdcedb5ceb602ffb263d837631c3ea735fc2b1e9272f143046
Prior #312 VCS 30-pass evidence preserved, no VCS source changes.
