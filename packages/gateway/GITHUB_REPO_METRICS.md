# Scoped repository-read metrics

NewGitHubRepoMetricsHandler exposes a fixed coalescer's process-local
numeric counters and latest quota observation via Prometheus text format.
The caller must provide an operator-only authorizer and mount the handler
behind an appropriate TLS and network boundary. No request selects a
credential, tenant or repository; no identity labels, provider error
bodies or credential text are exported. Unauthorized scrapes fail closed.
Known-zero quota differs from unknown quota; unknown values are omitted.
The snapshot is not a globally authoritative quota balance, and counters
reset when the process or coalescer is replaced.

There is no unauthenticated metrics route, automatic discovery, scheduler
wiring, fleet aggregation, production deployment or merge authority.
Existing runtime consumers do not yet call the opt-in repository reader.
Use trusted configuration and a bounded credential lifecycle before
mounting it in production. Qualification includes a live loopback HTTP
scrape and actual disposable PostgreSQL 18.7: 72 reported passes, zero
runtime skips, Go vet. The older Rust wire test was explicitly excluded
from this run; its prior evidence remains unchanged.
