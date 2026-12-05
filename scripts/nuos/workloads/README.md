# Advisory native workload fixtures

These dependency-free Go and Rust programs allocate varied-size byte buffers,
initialize payloads, sort batches of records and check deterministic results
with one, two or four workers. They are synthetic functional experiments, not
representative application qualification, allocator interposition tests, or
evidence that one language or OS is faster. Runtime implementation, GC,
allocation semantics, compiler versions and scheduler behavior differ.
No runtime, admission, artifact or licensing authority consumes these results.

Run only on an independently resource-admitted host, with trusted preinstalled
toolchains, offline and in disposable writable scratch. Copy the three source
files there before building. For example:

    go build -trimpath -o probe-go workload.go
    rustc --edition=2021 -C opt-level=2 workload.rs -o probe-rust
    PYTHONDONTWRITEBYTECODE=1 python3 -m unittest -v test_workloads

The tests check both native binaries for valid worker counts, exact record
counts and checksums, positive elapsed time and rejection of invalid counts.
They do not benchmark compiler speed or control CPU frequency or thermal
conditions. Retain raw measurements and toolchain/source/binary hashes if
experimenting with timing. Do not execute untrusted source or publish native
artifacts without existing custody and licensing admission.
