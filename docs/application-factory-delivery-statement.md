# Signed delivery statement (offline verification only)

The statement verifier accepts a domain-separated Ed25519 attestation over a
versioned delivery statement. A trusted caller pins issuer key and ID, exact
tenant/customer/application/offer labels, calendar month, currency and minor-unit
exponent, and current statement ID. Never populate the trusted policy from the
submitted statement or an arbitrary caller. The statement is not an approved
proposal or a payment/ledger mutation.

Seven explicit entry kinds are required: settled-revenue, refund, labor,
compute, hosting, support and provider-fees. Each entry needs a unique scoped
ID. Use explicit zero only for an independently evidenced zero total. Unknown
costs or missing coverage must not be silently represented as zero. The
calculation is net receipts (settled minus refunds) less direct costs. This is
a cash contribution observation, not GAAP/IFRS recognized revenue, audited
profit, or a complete accounting ledger. Negative contribution is retained.
Refunds exceeding scoped receipts need a separate reconciliation path; the
verifier rejects rather than dropping or coercing them.

A signature proves that the pinned key signed the contents, not that the
underlying event happened or that all receipts were included. A future trusted
adapter must verify settlement terminality and unique upstream receipt IDs,
allocate refunds to original payments, resolve currency metadata, validate
cost provenance and period cutoffs, enforce issuer revocation and atomic
tenant-scoped replay fences, and establish coverage. No cross-period or
cross-currency aggregation is performed. Do not sum snapshots or treat their
statement IDs as proof of unique payment effects.

The verifier is stateless. It creates no invoices, grants, transfers, emails,
domains, licenses, provider accounts or deployable applications. A production
adapter, immutable financial event ledger and independent real-database
qualification are separate requirements.
