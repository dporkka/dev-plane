# Advisory storage compatibility v1

The existing factoryspec package now compares a versioned declaration of storage operations against a requested operation set. It binds the result to a declared adapter identifier and SHA-256 revision pin, sorts missing operations deterministically and rejects unknown, duplicate or unsupported declarations.

Required declarations cover tenant-prefix isolation, bounded pagination, integrity verification and idempotent deletion. Signed upload/download additionally requires an explicit URL-expiry guarantee.

This is an offline typed compatibility check, not a storage adapter, authenticated registry receipt, license approval, or proof that the claims hold. Every result has activation_authorized=false. No credential, URL, network request, source acquisition or paid action is involved. A live adapter still requires independently reviewed exact-version evidence, actual tenant boundary and error semantics tests, expiration tests, source/license admission and the existing approval path.

Qualification: RED before implementation, GREEN after implementation; additional RED/GREEN for result identity binding; full factoryspec package suite 66 PASS entries (including subtests), zero skipped, go vet passed. Exact base #456; the complete Dev Plane suite and live provider tests were not run.
