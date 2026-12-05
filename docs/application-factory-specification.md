# Factory Specification v1 (draft-only)

`application-factory plan-spec <sha256>` reads a bounded JSON specification from stdin. The caller must pin the exact bytes with a lowercase SHA-256. It delegates the application object to the existing Application Factory planner.

Required fields:
- `version`: `factory.spec.v1`.
- `source_sha256`: claimed SHA-256 of the source brief, not proof of its authenticity.
- `application`: existing version 1 Application Factory manifest, explicitly selected by an operator.
- `requirements`: nonempty array of unique IDs and descriptions.
- `tasks`: nonempty array of unique IDs, titles, dependencies, acceptance drafts and optional requirement IDs. Every requirement must be covered. Tasks are returned in deterministic dependency order.
- `spending_authorized`, `production_authorized`, `execution_authorized`: explicitly false.
- `review_required`: explicitly true.

Example (synthetic, no private producer data):

```json
{
  "version": "factory.spec.v1",
  "source_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "application": {"version":1,"name":"sample","backend":"go","ui":"none","database":"postgres","deployment":"local"},
  "requirements": [{"id":"REQ-001","description":"Provide a health endpoint"}],
  "tasks": [{"id":"T-001","title":"Health endpoint","requirement_id":"REQ-001","depends_on":[],"acceptance":["Health endpoint returns success"]}],
  "spending_authorized": false,
  "production_authorized": false,
  "execution_authorized": false,
  "review_required": true
}
```

The result is advisory and verification is `not-run`. Text is untrusted, not executable. No network calls, repository writes, persistence, task insertion, permissions, model spend, or deployment occur. A separate authenticated tenant-bound admission transaction, approval, authoritative budget and immutable receipt must precede any actual execution. The specification digest pins bytes, not authorization or source ownership. IDs are scoped to a specification revision; do not deduplicate globally by a task ID alone.
