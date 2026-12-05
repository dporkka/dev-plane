# Factory Commander: guarded execution foundation

Status: phase 1, review candidate; not an enrolled machine agent or production cutover.

Dev Plane remains the execution authority. Extend the existing Go runtime Provider,
runner, worker and run lease manager instead of introducing a second orchestrator.
Desktop Commander remains the independently available interactive fallback until
qualification succeeds. Do not deploy agents to existing hosts or change their
permissions from this change.

## Stream establishment contract

The remote client's configured HTTP timeout bounds establishing a log stream;
an established successful stream remains governed by the caller's context and
the runner's own lifetime/transport boundaries. Ordinary HTTP calls retain their
configured timeout. The stream uses the same client transport, authentication,
redirect policy and circuit breaker. The runner flushes success headers only
after the provider accepts the requested session. Missing sessions retain 404.
No retries or reconnects are introduced; absence of logs is not proof that work
finished, failed, or can be replayed. This does not override the server's existing
300-second HTTP write deadline or implement durable log cursors.

## Subsequent qualification gates

1. Define versioned, typed machine enrollment, admission and job contracts with
   device identity, task/workspace bindings, immutable source digest, expiry,
   resource limits, authorized capabilities and a fencing token.
2. Implement read-only inventory and atomic reservations before any agent job
   execution. Unavailable or stale telemetry must fail closed. Account for disk
   floors and concurrent reservations, not only instantaneous free space.
3. Require least-privilege runtime isolation and process-tree cancellation before
   enabling command dispatch. Never authorize production mutations, secret access,
   host-wide changes, spending or protected-branch bypass through the agent.
4. Use existing JetStream and run leases. Add bounded logs with explicit durable
   cursor, replay and truncation semantics, and distinguish terminal outcomes
   from lost connectivity. Expired leases are not permission to replay side effects.
5. Add task-scoped authorization, receipts, independent review, kill/revocation
   and rollback tests before even a single non-production canary.
6. Benchmark the existing interactive transport against native execution using
   the same host, repository, commit, command and cache state; record p50/p95
   latency, tool round trips, memory, task wall time and error rate. No speedup
   claim until measured. Keep legacy access intact during migration.

A production replacement requires operator approval, device enrollment and
independent security review. The first candidate intentionally does not implement
an execution daemon, new network listener, automatic failover or permission grants.
