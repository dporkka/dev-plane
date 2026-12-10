# Exact-head duplicate review

The existing inventory records branch-derived dependency candidates, and the
scheduler consumes exact-head ancestry proofs. Use the new read-only detector
to discover containment and same-head groups from a complete local Git graph.
It never fetches, changes a branch, closes a PR, or grants merge authority.

    python3 scripts/pr_queue_duplicates.py --inventory /path/to/completed-inventory --repo owner/repo --checkout /path/to/local/repo --out /path/to/new-duplicates.json

Provide the exact commits from the inventory in an authorized, non-shallow
local repository with the corresponding GitHub origin. The detector rejects
incomplete inventory, missing commits, grafts and resource-limit overruns.
Replace refs are disabled. Its one bounded topological traversal includes both
parents of merges. The output identifies same-head groups separately from
strict ancestor containment, records exact SHA-bound positive proofs and lists
maximal head groups. Proofs use the queue scheduler's existing field names, but
the report is separate and does not modify scheduler policy or its evidence.

A descendant can revert an ancestor's changes. Treat containment as a review
candidate, not semantic equivalence or approval. Before retiring any PR,
refresh exact heads, verify the merged tree and required release evidence,
obtain eligible independent review and respect repository protections.
