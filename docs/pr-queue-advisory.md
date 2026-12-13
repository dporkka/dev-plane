# Advisory queue planning

After a complete authorized inventory capture, fetch the exact captured commit
objects into explicitly scoped local Git repositories. Generate the existing
read-only integration plan and separate ancestry advisories in a new directory:

    python3 scripts/pr_queue_advisory.py --inventory /path/to/inventory --checkout owner/repo=/path/to/git --out /path/to/new-plan

Repeat the checkout option once for every repository in the inventory. No
network operations are performed by the planner. It rejects unknown or missing
mappings, incomplete commit graphs and existing output directories.

The ordinary integration-plan.json still uses only the scheduler's original
evidence. Per-repository duplicates.json reports contain independently derived
positive exact-SHA ancestry proofs and identical-head groups. They do not
replace negative evidence, change queue actions, authorize merges, or imply
semantic equivalence. advisory-summary.json is emitted last and binds the
original capture time, input and output SHA256 checksums. An output without
that summary is incomplete; discard it from further planning, without deleting
historical evidence. Revalidate live refs before any repository mutation.
