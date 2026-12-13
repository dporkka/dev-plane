# Identity capability contract (planning v1)

This is a public, implementation-independent planning contract. It does not
authenticate requests, issue tokens, provision accounts, choose a provider,
or certify any identity engine. Existing identity-only plans remain unchanged.

## Deployment boundary

Choose at most one of identity-embedded (application-local engine),
identity-dedicated (isolated OIDC issuer for a product or trust domain), and
identity-shared (OIDC issuer shared only within a deliberately approved trust
domain). No mode implies permission to share users or credentials. An omitted
mode is unspecified, not a shared-service default.

Optional capabilities cover OIDC, passkeys, MFA, account recovery, audit,
service accounts, scoped API keys, SAML federation and SCIM provisioning.
See the CLI capability catalog for the exact dependency graph. The plan is
deterministic and includes every selected or implied capability in qualification.
Each capability is plan-only; generation must refuse it before writing files.

## Provider conformance requirements (not implemented)

- Identity key: issuer and opaque subject, never an email address alone.
  Validate issuer, audience, expiry, signature, and intended token type using
  established protocol libraries; reject unknown keys and unexpected algorithms.
- Browser flow: authorization code with PKCE where applicable, state and nonce
  binding, exact redirect allowlists, secure host-scoped cookies, CSRF defense,
  session rotation, revocation, rate limits and account recovery abuse controls.
- Passkeys: verified origin/RP ID, single-use expiring challenges, validated
  user verification, credential enrollment and recovery; no custom crypto.
- Tenant authorization: resolve membership in the consuming application.
  Authentication does not grant tenant access. Deny by default, enforce
  operation-specific permissions and database RLS where applicable.
- Machine identities: distinct human/service principals, narrowly scoped
  credentials, expiry and revocation, no implicit cross-tenant authority.
- Federation and provisioning: bind external identities to a trusted issuer,
  apply tenant-specific provisioning and deprovisioning, audit privileged
  operations without logging credentials.
- Isolation: separate signing keys, issuers, audiences and secrets for
  incompatible trust domains; separate production and development.
- Qualification: actual provider and client interoperability, real database
  isolation, negative authorization tests, revocation/recovery, key rotation,
  dependency review, exact immutable source pins and independent review.

Provider selection, private-source extraction, UI generation, runtime SDKs,
credential migration, federation setup and production cutover require separate
qualification. No private donor source, identifier or proprietary configuration
belongs in the public catalog. Use existing isolated private-source resolution
and protected review gates. Never treat a plan as runtime authorization.

## Example

From apps/cli:

    go run ./cmd/application-factory plan < ../../docs/examples/application-factory-identity.json
    go run ./cmd/application-factory capabilities

The identity modes are mutually exclusive. Changing mode appears as a removed
and added capability in lifecycle advice and requires requalification. Lifecycle
advice does not authorize migration or credential transfer.

## Executable reference contract

The internal CLI reference policy and dependency-free JavaScript counterpart
consume the same synthetic conformance vectors under
`apps/cli/internal/identitycontract`. Run from apps/cli:

    go test ./internal/identitycontract
    node --test internal/identitycontract/contract.test.mjs

Both require exact issuer, audience and opaque subject binding across verified
identity and active session, an unexpired session, and a matching active
application-owned tenant membership. They return only a scoped human principal
or denial. Service identities are intentionally rejected pending a separate
workload-identity contract. No role or operation permission is granted.

Inputs are trusted server-side evidence assembled after actual authentication,
live revocation checks and authoritative membership lookup. Never accept input
from a request body, unverified token, or stale cache. The reference policy
does not verify JWT signatures, implement an OAuth provider, look up database
records, issue sessions, enforce RLS or replace domain authorization. These
tests establish binding semantics only; an actual provider and consumer must
still prove the complete lifecycle and revocation in an isolated environment.
