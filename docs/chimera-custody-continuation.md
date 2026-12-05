# Chimera continuation: custody and content verification

The exact #403 history and direct successors #407 (canonical plan writer)
and #406 (approval redemption fence) are preserved. #404 is a separate
planning-only claim/promotion authority; #405 independently adds OPA/source
review enforcement. Neither is silently replaced or treated as permission to
run external effects. Do not create a new lease authority for checkpoints.

The existing checkpoint receipt verifier now exposes an internal custody
boundary: provider, key and maximum artifact size come from trusted admission
configuration, signature and epoch are verified before artifact access,
and the resolver receives the exact run/provider/opaque reference. A resolver
must enforce tenancy, immutable object custody and context-bounded I/O.
No production resolver, signing key registry, revocation transaction or
receipt writer is installed by this candidate. The current persisted
run lease uses a token, while the planning claim generation is not an
execution grant. The authoritative mapping and atomic epoch/policy/receipt
commit remain explicit blockers rather than a parallel authority.

The Application Factory command:

    application-factory verify-environment-contents recipe.json RECIPE_SHA256 source-object toolchain-object dependency-object policy-object < application.json

uses the existing environment lock and hashes four actual operator-selected
regular files with a 64 MiB bound each. The original receipt limit is
unchanged. Results explicitly remain advisory. A digest of a supplied
manifest/archive does not prove complete dependency closure, installation,
trusted origin, or the absence of later substitution; execution must use
the admitted immutable custody objects.

Local qualification reused the exact existing Chimera image
60e57399ed7a6ea10d6a134947a4004931baa6a2fc24090fd925e2e98a327d87.
The statically linked Linux execution/buildrecipe Go test binaries passed
inside a rootless, network-disabled, capability-dropped container with
a read-only mount of only the synthetic qualification binaries (private
SELinux label applied to that temporary directory). This is not a native
musl Go toolchain build; the image lacks Go. Previous native musl C evidence
remains separate. A signed APKv3 repository index and synthetic package
passed trusted verification, rejected an untrusted key and installed by
package name. Extended attribute preservation still warns under dropped
capabilities; no production package publication is authorized.

An installed dependency closure for Dinit and Chimerautils was collected
from APK metadata (22 packages). Preliminary SPDX inventory and raw
metadata are retained in the qualification workspace. Declared licenses
are not concluded licenses; custom:meta and custom:bzip2 remain unresolved,
and GPL/LGPL packages need redistribution analysis. No upstream code is
imported or distributed.

Bubblewrap ran under a transient systemd user unit with configured CPU,
memory, process and runtime limits. Timeout and unit removal were observed;
this is not an adversarial aggregate exhaustion or descendant escape proof.
Do not register a runtime provider from this evidence. The ThinkPad's
allocated Btrfs metadata remains above 94%; no large VM allocation or
privileged storage operation was attempted. Native FreeBSD is still pending.
Independent security review is required before activation.

The #406 PostgreSQL approval redemption concurrency fixture passed against
a new disposable PostgreSQL 16 container bound only to loopback and
removed after testing. This validates the existing approval CAS, not a
checkpoint transaction. Full repository make test passed without the
fsmonitor override. The preliminary SPDX 2.3 document contains 22 package
records and 54 dependency-token relationships (no ambiguous name/provider
matches; version constraints and source license text were not independently
verified). Nuggit #16 and NuLang #2911 remain independent and unmodified.
