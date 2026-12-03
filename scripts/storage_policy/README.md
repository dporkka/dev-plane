# Worker storage placement contract (advisory)

This opt-in library ports the tested local storage policy and adds freshness and identity conflict checks. Run the focused suite with:

```sh
cd scripts/storage_policy
python3 -B -m unittest -v
```

## Integration boundary

`rank` accepts pre-authenticated, controller-selected observations for candidate workers. CPU is available CPU capacity, RAM and free storage use GiB, locality is a nonnegative relative score, and timestamps are epoch seconds. The controller supplies its own current time and maximum age; duplicated worker identities, missing/denied admission, invalid resources, stale and future observations are excluded. Ranking is advisory and does not claim a worker or reserve any resource.

Keep the existing Go SchedulerAdmission / RunStartBudget and ownership/dependency decisions authoritative. A trusted controller may rank only already-authorized candidate workers, then must atomically bind the chosen executor to the current attempt and invoke its existing host guard under the canonical lease. An observation is not a launch grant, identity credential, or evidence receipt. No observation should come from task-supplied metadata. Do not enable remote scheduling from this library alone.

The retention planner is also advisory: its identifiers must resolve to operator-approved, independently verified disposable paths. The actual worker-side runtime must recheck its lease, pending workload intent, path ownership, process use, cache-specific locks and evidence custody; use actual free-byte measurements, and never infer deletion authority from this output. No filesystem mutation, timer, credentials, production configuration or host-specific data is included in this PR.

## Rollout gates

Independent review, authenticated fresh worker inventory, exact current-attempt assignment, host-side lease recheck, deny-path integration tests, and protected CI are required before live integration. Keep scheduling and maintenance separate.
