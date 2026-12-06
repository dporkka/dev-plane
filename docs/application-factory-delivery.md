# Commercial delivery drafts (review only)

The offline factoryspec delivery contract extends the commercial estimate
contract. It does not publish offers, contact leads, change subscriptions,
authorize generation, accept contracts, or record payments. Every amount is
an estimate in integer minor units for the same currency and delivery period.
Tenant IDs are caller labels; a future adapter must authenticate scope and
authorize access independently. A draft revision is not an immutable signed
quote or receipt. No customer data or proprietary donor code is required.

| Offer ID | Bounded deliverable | Approval gates |
| --- | --- | --- |
| application-launch | Scoped application and handoff | Reviewed scope, security, browser acceptance |
| business-automation | Bounded workflow and integrations | Replay, failure recovery, handoff |
| application-rescue | Reproduction, repair and verification | Source rights, security, rollback |
| managed-development | Bounded capacity and change delivery | Capacity, acceptance, support boundaries |
| white-label | Tenant-specific branding and application handoff | Asset rights, isolation, domain control and revocation |
| operator-pilot | Existing subscription and verified operator workflow | Canonical plan, sample import, booking and payment proof |
| agency-audit | Existing audit/reporting workflow | Canonical plan, verified report and monitoring |

Use an independently approved price and scope, separately recording recurring
and one-time delivery periods. Require explicit quantities for labor, compute,
hosting, support and provider fees, including explicit zeros. The result is
estimated revenue less estimated direct cost; losses remain visible. It is
not a full accounting or tax calculation. Do not mix periods or currencies.
Missing direct cost categories fail closed; an explicit zero is still only a
caller assertion. For actuals, require authenticated, append-only measurement
receipts, correction events, currency/exponent validation, cost allocation,
and reconciliation against settled revenue. Do not recognize revenue from
drafts or pending payments.

## Commercial execution checklist

- Fixed-price and rescue offers: privately approve price, bounded scope,
  exclusions, deposit/milestones, change-control, security and support terms
  before publishing. No blanket production-readiness promise.
- Operator pilots: reuse the existing subscription catalog and paid-pilot
  workflow. Record qualification, demo, signed scope, payment authorization,
  acceptance and renewal separately; never infer a sale from a lead.
- Agency lead funnel: use consented audit requests and verified findings;
  capture attribution, approved next action, conversion, cost and retention.
  Keep outbound communication disabled without approval.
- Proposal: generated evidence IDs are requirements, not completed checks.
  Freeze the accepted revision and independently verify every criterion.
- White-label: reuse the admitted branding and resource contracts. Do not
  copy restricted assets or private source, allocate a domain, provision a
  tenant or generate/deploy until rights, scope and authorization are verified.
  The current draft contract does not implement generation.

Before runtime promotion require reviewed adapters, real PostgreSQL
tenant-isolation and concurrent mutation tests, browser acceptance, signed
quote revisions, license and source provenance, and separate deployment
approval. No live customer data or prices belong in the public factory source.
