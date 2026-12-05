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
