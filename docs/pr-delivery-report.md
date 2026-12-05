# Merge-event delivery reporting

`pr-delivery-report.mjs` complements the open integration queue and creation-cohort report. It answers a different question: how many PRs merged during an explicitly bounded UTC window, including PRs created before the window.

```sh
node scripts/pr-delivery-report.mjs OWNER/REPO 2026-12-01T00:00:00Z 2026-12-04T00:00:00Z 20
node --test scripts/pr-delivery-report.test.mjs
```

Requires Node and an already authorized GitHub CLI. No new token, dependency, service, or repository mutation. The optional final argument caps API pages; a cap that prevents reaching the reporting boundary fails closed. The interval is [since, until). p50/p90 use nearest-rank creation-to-merge hours, and an empty sample returns null rather than zero. Closed unmerged PRs are not deliveries. Duplicate IDs, non-monotonic updates, invalid timestamp chronology and API failures prevent emission of a successful report.

GitHub pagination is non-atomic; concurrent updates can shift pages without always being detected. This is an observed merge-event metric, not a proof of complete historical state, unique feature delivery, protected merge eligibility, deployment, revenue or customer value. Do not use it to approve merges, rank individuals, or claim DORA change lead time (which requires production deployment evidence). Combine with exact-head integration evidence and separately measured deployed outcomes.

The standalone script intentionally avoids changing the existing queue collector and scheduler; integrate into their canonical reporting and CI only after review.

## Canonical queue integration

Use `node scripts/pr-queue-report.mjs --repos OWNER/REPO --days 7 --inspect 0 --delivery true --format markdown` (or `--format json`). Delivery is opt-in to preserve API budget and existing callers. It uses the same window as the creation cohort but a separate closed-PR query. Failure of that query aborts the report; an absent metric is not zero. The canonical queue workflow runs the standalone and integration suites together. This does not modify scheduler decisions or authorize release actions.
