# Offline delivery draft CLI

From the repository root, build the independent entrypoint with
`go build -o /private/path/delivery-draft ./apps/cli/cmd/delivery-draft`.
Run inside an owner-only workspace with umask 077 and explicit local input:

```sh
umask 077
/private/path/delivery-draft json < /private/path/quote.json > /private/path/internal-estimate.json
/private/path/delivery-draft html < /private/path/quote.json > /private/path/proposal-candidate.html
```

The input uses the DeliveryQuote JSON contract. All keys are required and
exactly cased; duplicate keys, nulls, unknown fields, trailing documents,
non-integers and inputs over 64 KiB fail closed. Cost category rates and
quantities must be explicit, including zero. Do not use zero to hide unknown
cost. Use a single currency and delivery period; verify the currency exponent
and applicable catalog separately.

JSON includes internal economics and the caller's tenant and scope labels;
keep it private. HTML intentionally excludes those labels, direct costs,
margin and cost tariff identity. It is a nonbinding review-only proposal
candidate, not public landing-page copy or proof of approval. It contains no
network calls, external assets, scripts, forms or automatic billing.
The output may still contain sensitive proposed price and revision information.
Neither mode authenticates tenant identity, writes a ledger, generates an
application, signs a proposal or verifies settlement. The caller is responsible
for restricting output access and avoiding output to production paths.

Use the existing delivery acceptance requirements for remediation, pilot and
white-label scopes. Independently verify each criterion and canonical offer
before approval. No live provider credentials are required.
