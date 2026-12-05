# Commercial capability contracts (advisory)

The planner describes desired functionality, never grants authority to generate,
deploy, spend, settle, transfer, or read customer records. New dependencies are
shared by the CLI and API planner. The integer rate-card and commission helpers
are pure offline estimates, not trusted tariffs. No private application source,
provider IDs, actual prices, or premium assets are included.

## Target contract boundaries

| Contract | Required authority before any runtime adapter |
| --- | --- |
| Pricing | Immutable catalog version and digest, currency/exponent, server-selected product and interval, effective time; client estimates are nonbinding |
| Entitlements | Server-authenticated tenant and subject, resource, unit, version, effective period; unavailable must not become free or zero |
| Usage | Tenant-scoped operation identity, measured integer quantity and unit, tariff version, independent admission/settlement receipts; immutable correction events |
| Payment | Verified provider account, event ID, invoice/payment identity, tenant, currency, settled amount, and immutable fingerprint; no metadata-only grants |
| Refund | Durable claim and provider idempotency key, tenant ownership, reconciliation before granting or reversing effects; pending is not succeeded |
| Affiliate | Versioned attribution window and qualifying settled payment, explicit first/last touch, no self-referrals, bounded reversals and tenant-safe reporting |
| Payout | Commission liability ledger, verified recipient eligibility, explicit approval and reconciliation; no claim of automatic or guaranteed payment |
| Reseller | Tenant-scoped allocation and revocation, auditable capacity and no cross-customer data access |
| White label | Approved asset license, tenant-isolated branding, safe domain ownership and revocation |
| Report sharing | Expiring scoped grants, revocation, delivery authorization and no implicit public access |

The estimate helpers take a caller-supplied rate card (version slug, syntactic
three-letter currency code, distinct operation IDs, integer minor-unit rate)
and distinct nonnegative integer quantities. Overflow, unknown operations and
duplicates fail closed. The currency code is syntactic only; a real adapter
must validate currency and exponent. The percentage helper uses integer basis
points and floors each estimate. Neither chooses an applicable tariff, checks
authenticity, authorizes any operation or calculates an actual liability.

## Qualification before promotion

Require separate reviewed provider adapters, disposable PostgreSQL tests for
duplicate provider events, changed fingerprints, competing refund claims,
ambiguous commits, ledger reversals, tenant isolation and crash recovery.
Test real checkout and payout flows only in explicitly authorized sandbox
accounts. Browser tests must cover loading, error, unavailable, zero, pending,
keyboard and responsive states. Preserve private licensing and use original
or separately licensed UI only. The public planner must not contain private
repository locators or assets. This document is not a runtime specification
approval, and no capabilities in this extension are generation-enabled.
