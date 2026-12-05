# Chimera continuation: receipt verification and CLI

This is a review candidate, not an authorized execution backend.
The original recipe planner is available through the existing CLI:

    cd apps/cli
    go run ./cmd/application-factory plan-build < ../../docs/examples/build-recipe.json

The existing recipe/graph package is used directly; the command never executes
a build. A new receipt contract binds an admitted execution.EffectIntent
(including exact activation, ordinal, grant and epoch) to the recipe/phase/
package/input tuple, signed checkpoint, existing EffectReceipt, artifact
reference and byte length. Ed25519 verification requires a trusted public key
supplied by the caller. Actual custody bytes are streamed and checked against
both digest domains. A different activation, stale epoch, altered input,
signature or output fails closed.

The caller must resolve the signed reference from trusted custody and use
the authoritative key and exact persisted intent, then atomically compare
the current epoch and commit the receipt in existing durable storage.
Verification itself is not that transaction, and a caller-supplied epoch
or key is not an authentication authority. Do not register a new execution
provider or reuse unverified local checkpoint metadata as an execution receipt.
Key rotation, revocation, receipt issuer authorization and storage fencing
must be independently reviewed before enabling production reuse.

Local checkpoint tests cover concurrent same-content writers, corrupt
metadata, and abrupt child-process exit after syncing an orphan temporary
file before publication. The interrupted file is not recognized as completion;
a subsequent normal store succeeds. This is a synthetic orphan scenario,
not a real power-loss or filesystem fault-injection test. Cleanup must be
separately fenced; do not delete arbitrary temporary files in active stores.

The NuLang local-checkout staging clone persists core.fsmonitor=false and
passes a command-scoped override during clone to prevent an inherited
Git fsmonitor daemon from creating a socket in the disposable archive root.
Other unexpected tar entry types are not silently ignored. The source and
global Git configuration are untouched. Test-first reproduction uses an
isolated global config fixture and checks that staged local config is false.

Independent review remains required. No production credentials, paid
resources, OS images, host firewall changes or third-party source imports
are included. Native FreeBSD/musl, APKv3 and Chimera VM qualification remain
separate gates, as do Nuggit distribution and NuLang compiler bootstrap.

## Concurrent successor convergence

Both plan-build and lock-environment are preserved from independent
successors. The signed streaming verifier now consumes the same
NewCheckpointIntent constructor as checkpoint evidence. It checks the
actual recipe digest and package membership rather than creating a competing
grant encoding. The unsigned evidence helper remains a content-binding
check only; authenticated custody and authoritative epoch checks are mandatory
for any future storage adapter. The signature verifier and the unsigned
helper must never independently authorize a job.

## Local native smoke qualification

An existing rootless Podman Chimera image (local image ID
60e57399ed7a6ea10d6a134947a4004931baa6a2fc24090fd925e2e98a327d87)
was used with no pull, networking disabled, capabilities dropped, read-only
root, bounded tmpfs, memory, CPU and process limits and no host mounts.
Clang 23.1.6 compiled and executed a synthetic C program targeting
x86_64-chimera-linux-musl; ELF interpreter /lib/ld-musl-x86_64.so.1.
APK tools 3.0.8 built a synthetic APKv3 package with a disposable RSA key;
trusted verification succeeded, untrusted verification failed, and an
isolated temporary installation root contained the expected file. Installation
reported an xattr preservation warning. No repository signing key, real
package publication or production package was used. Local image identity
does not establish upstream provenance or redistribution rights.

A matched dependency-free Go fixture with separate initially empty caches
produced identical binary SHA256s on host and Bubblewrap:
b05c9a01d6807fb3252f382a2e6eb2c59195cf27fb5f0d5e475da67244c9abe0.
Single-run host cold/warm 5.47/0.06 s; bwrap 4.87/0.05 s; cache 19 MiB
each. This does not establish comparative performance under equivalent
resource limits. Network/path probe and timeout exit 124 passed; aggregate
limits and descendant cleanup are not qualified. FreeBSD and Chimera VM
creation remain deferred pending host storage admission.
