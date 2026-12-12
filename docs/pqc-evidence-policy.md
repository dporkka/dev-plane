# Post-quantum evidence policy (pilot)

This dependency-free module is advisory, not a deployment gate, network scanner,
CBOM completeness proof or certificate-chain verifier. Integrators must obtain
observations from trusted, hostname-verified TLS handshakes, bind them to the
correct endpoint, time and trust domain, and verify evidence provenance before
using any result for admission. Never accept client-supplied observations as
proof. TLS 1.2 is outside this TLS 1.3-only pilot.

- `compatible`: accept verified TLS 1.3 with a recognized classical or ML-KEM hybrid group; explicitly distinguish fallback.
- `hybrid-required`: reject observed classical negotiation.
- `pq-authenticated`: remains unverified until a real PQ certificate/signature verifier exists.

`inventoryTree` accepts complete pinned Git tree metadata and emits only
candidate paths and blob identifiers. It does not retrieve source or secrets.
Review candidates locally in each repository's trust domain. No candidates
does not mean no cryptography. Follow up with dependency and runtime discovery.
The Git tree must be obtained via an authenticated repository read; this module
does not independently attest tree authenticity.

Run `node --test scripts/pqc-evidence.test.mjs` (Node 24 pilot).
No production trust settings, keys, signing policy, KMS or existing AES keyring
format are changed. Future strict deployment integration requires independent
review, authenticated evidence, interoperability tests and rollback policy.
