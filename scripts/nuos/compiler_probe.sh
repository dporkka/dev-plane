#!/bin/sh
# Advisory compile/run probe for an already admitted local toolchain.
set -eu
src=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)/allocator.c
command -v timeout >/dev/null
exec timeout -k 5 60 sh -s "$src" <<'NUOS_PROBE'
set -eu
src=$1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
cp "$src" "$tmp/allocator.c"
src="$tmp/allocator.c"
sample() {
    value=$("./$1" 2>sample.stderr)
    test ! -s sample.stderr
    printf '%s\n' "$value" | awk 'NR != 1 || $0 !~ /^operations=200000 checksum=25493856 elapsed_ns=[1-9][0-9]*$/ { bad=1 } END { if (bad || NR != 1) exit 1 }'
    printf '%s\n' "$value"
}
clang --version | head -1
sha256sum "$src"
clang -std=c11 -O2 -Wall -Wextra -Werror "$src" -o baseline
sha256sum baseline
sample baseline >/dev/null
echo BASELINE
for i in 1 2 3 4 5 6 7; do sample baseline; done
clang -std=c11 -O2 -Wall -Wextra -Werror -flto=thin -fuse-ld=lld "$src" -o thin
sha256sum thin
sample thin >/dev/null
echo THINLTO
for i in 1 2 3 4 5 6 7; do sample thin; done
clang -std=c11 -O2 -Wall -Wextra -Werror -fprofile-instr-generate "$src" -o train
(
    LLVM_PROFILE_FILE="$tmp/train.profraw"
    export LLVM_PROFILE_FILE
    sample train >/dev/null
)
test -s "$tmp/train.profraw"
llvm-profdata merge -output="$tmp/train.profdata" "$tmp/train.profraw"
clang -std=c11 -O2 -Wall -Wextra -Werror -fprofile-instr-use="$tmp/train.profdata" "$src" -o pgo
sha256sum pgo train.profdata
sample pgo >/dev/null
echo PGO
for i in 1 2 3 4 5 6 7; do sample pgo; done
NUOS_PROBE
