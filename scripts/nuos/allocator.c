#define _POSIX_C_SOURCE 200809L
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>
#include <inttypes.h>

int main(void) {
    struct timespec start, end;
    uint64_t checksum = 0;
    const unsigned operations = 200000;
    if (clock_gettime(CLOCK_MONOTONIC, &start)) return 1;
    for (unsigned i = 0; i < operations; ++i) {
        size_t size = 16 + i % 1024;
        volatile unsigned char *p = malloc(size);
        if (!p) return 2;
        p[0] = (unsigned char)(i % 256);
        p[size - 1] = p[0];
        checksum += p[size - 1];
        free((void *)p);
    }
    if (clock_gettime(CLOCK_MONOTONIC, &end)) return 3;
    int64_t elapsed = (end.tv_sec - start.tv_sec) * INT64_C(1000000000) + end.tv_nsec - start.tv_nsec;
    if (elapsed <= 0) return 4;
    printf("operations=%u checksum=%" PRIu64 " elapsed_ns=%" PRId64 "\n", operations, checksum, elapsed);
    return 0;
}
