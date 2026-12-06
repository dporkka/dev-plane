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


### Incident-to-regression proposals (offline)

`scripts/pr_queue_incident.py` converts a v1 incident receipt and explicit
RED/GREEN Go verbose logs into a deterministic, reviewable check selector.
It reads only caller-selected files, checks the SHA-256 digests, requires the
same named top-level test to fail for the stated reason and then pass in the
same package, and rejects incomplete or contradictory results.

Example (all inputs are local qualification artifacts):

```sh
python3 -B scripts/pr_queue_incident.py   --receipt INCIDENT-RECEIPT.json --red red.log --green green.log   --package example.org/project/knowledge --test TestRecoverCommittedEpisode
```

Output is **advisory only**: the receipt's claimed Git identities are not
authenticated by text logs, and the proposal never asserts independent
review, approves a merge, executes commands, registers a skill, or alters the
queue. A trusted verifier must bind the actual test source and observed
checkout to the exact commit/tree, execute it in an admitted isolated runner,
and obtain independent review before adoption. Keep holdout authorship and
review separate from the implementation agent. The v1 adapter deliberately
supports only sequential top-level Go tests; parallel, subtest and structured
runner formats need their own validated adapters.
