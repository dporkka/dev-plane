# Offline queue controller contract

This is a local, read-only proof of a serialized observation queue. It cannot
merge, close or update a pull request, deploy software or access external
services. It is not wired to the production webhook consumer. The adapter
binds the existing normalized WebhookEvent envelope to the exact scheduler row,
repository mapping, delivery identity and base/head SHA. Forks, drafts and
non-main-target rows fail closed. The signed plan-only intake is a fixture
interface; production ingestion must use an authenticated envelope.

Separate synthetic HMAC authorities demonstrate bounded lifetime, nonce
equivocation checks, completion evidence and recovery. Production must replace
these fixture authorities with independently authenticated evidence sources,
durable authority rotation and revocation, verified live ref observations,
trusted CI identities and the existing protection and approval policy. SQLite
is a single-host transactional proof, not a distributed lease service. A
running claim is not stolen on restart; a separate recovery authority must
attest the exact previous claim and that no mutation occurred. A stale
observation cannot authorize a merge. A process with direct database access
is outside this proof's trust boundary.

Run the existing read-only queue regression suite. No production secrets,
repository names from private projects or live credentials belong in tests.
