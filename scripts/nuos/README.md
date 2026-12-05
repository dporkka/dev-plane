# NuOS advisory performance experiments

This directory is local measurement tooling, not an allocator policy, scheduler,
artifact selector or deployment authority. ADR-005 assigns portable computation
to NuLang and hosted placement/artifact distribution to NuLang Cloud. ADR-006
assigns factory orchestration and release policy to Dev Plane. No authority is
added. All inputs, toolchains and local library paths must be independently
trusted and resource-admitted before running.

## Usage

    cd scripts/nuos
    python3 -m unittest -v
    NUOS_TEST_LIBC=/path/to/trusted/libc.so \
      NUOS_TEST_JEMALLOC=/path/to/trusted/libjemalloc.so \
      NUOS_TEST_MIMALLOC=/path/to/trusted/libmimalloc.so python3 -m unittest -v
    python3 benchmark.py --cc clang
    python3 dispatch.py --default /path/to/trusted/libc.so \
      --jemalloc /path/to/trusted/libjemalloc.so \
      --mimalloc /path/to/trusted/libmimalloc.so

The legacy unverified preload option now fails closed. The default single-thread
probe is deliberately unverified allocator attribution and is only a timing
observation. The Linux dispatch probe checks both allocation and free function
addresses in the measured process using dladdr and canonical file paths.
Jemalloc uses verified LD_PRELOAD; mimalloc calls the explicit mi_malloc/mi_free
API after dlopen (not a claim of preload interposition). The requested trusted
paths and hashes are recorded and rechecked after the run. These are local
observations, not proof of hostile-file custody; do not supply untrusted libraries.

The dispatch workload holds batches of 1024 varied-size allocations, touches
allocated bytes and checks a deterministic checksum, with 1, 2 and 4 threads.
It rotates allocator order and discards a warmup; raw samples are retained.
Thread creation and join are included. This is synthetic, not representative of
every real application; no CPU affinity, frequency, thermal or cross-thread-free
control is imposed. Do not promote an allocator or infer OS performance from it.

The ELF observation validates only a limited ELF64 little-endian header and
expected machine; CPU flags and libc hints are process-visible observations.
None proves loader/dependency closure, ISA execution safety or trusted ABI
compatibility. Incomplete profiles are marked. Never use these observations
for automatic artifact selection or a signed admission decision.

The Python subprocess runner bounds ordinary POSIX process groups on timeout;
escaped descendants, memory, CPU and file output are outside this boundary.
The shell compiler probe uses a bounded timeout and rejects sample stderr and validates every operation
count/checksum before emitting raw samples. Run inside an independently admitted
disposable sandbox with no network, read-only source, resource limits and trusted
tools. It exercises Clang baseline, ThinLTO and PGO; BOLT is not part of this
script. A container shares its host kernel and is not a native OS comparison.
No script installs tools or resolves dependencies. The compiler-shell integration
test uses synthetic tool fixtures and checks its sample contract; actual compiler
qualification still requires the independently admitted native toolchain. The
allocator matrix test requires explicit trusted local paths.

Store evidence separately with exact source/tree, toolchain and image digests,
and resource observations. Existing securityscan/verifier authority owns
signed OPA and license coverage. Unresolved inventories fail closed. Existing
trusted controllers own artifact substitution, resource admission and signed
generation activation; this directory is intentionally not wired into them.
