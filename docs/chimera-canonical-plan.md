# Canonical advisory plan output

This successor preserves #403 as its exact parent, including both #402 and
#401 and their #400/#399/#398 history. Cloud #1457 remains independent.
The standalone recipe command and Application Factory plan-build command
now delegate to one execution/buildrecipe.WritePlan implementation. It
uses the existing strict decoder, dependency graph, digest and offline
profile. The output schema and execution_authorized=false are unchanged.
The shared writer is the narrow executable complexity ratchet; the unit
test checks deterministic output, rejection without partial output on
invalid input and propagation of writer errors. Actual invocations of both
commands on the checked-in example produced byte-identical JSON. CI and
remote workers can consume this advisory result, but neither is wired to
execute a plan by this change.

The independent local #401/#402 reconciliation was tested, including an
intent parity RED reproduction; #403 was discovered before publication
and adopted instead because it preserves the recipe-aware #401 grant and
source binding and checks actual recipe membership during signed receipt
verification. Its exact parent ordering is retained. Local alternative
5b7ff9e371c696d76eac7369326d6dbe7d0db3f5 is preserved for evidence only;
its different draft wire encoding must not be activated or published.

The run lease currently uses a token and expiry, not a numeric execution
activation epoch. No production mapping, atomic receipt transaction or
trusted key/custody integration has been established. Do not add an
independent epoch store or infer numeric epoch from the token. A future
reviewed integration must use the existing ownership and evidence
transaction and demonstrate stale writer, expiry, ambiguous commit and
idempotent replay behavior with actual persistence. The recipe writer
adds no third-party dependency, provider or production authority. Native
FreeBSD/ARM64, Dinit activation, full SPDX validation, allocator benchmarks
and package publication remain outside this delta.

Concurrent #404 (ae6fae3613a3f33fec4734f04fea0bc60a15b1ee) introduces
separate internal planning lease/promotion fencing in the existing work-item
store. Its explicit HIGH-risk review and migration gates are preserved. It is
not an external-effect authorization or a checkpoint epoch mapping, and is
not merged by this scoped successor. Future convergence needs independent
review of both authorities and exact-head qualification.
