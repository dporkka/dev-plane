/* SPDX-License-Identifier: MIT */
#define _GNU_SOURCE
#include <dlfcn.h>
#include <inttypes.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

enum { batch = 1024, rounds = 128, max_threads = 4 };
static void *(*allocate)(size_t);
static void (*release)(void *);
struct job { unsigned id; uint64_t checksum; int failed; };

static void *worker(void *arg) {
    struct job *j = arg;
    unsigned char *ptr[batch];
    for (unsigned r = 0; r < rounds; ++r) {
        unsigned i = 0;
        for (; i < batch; ++i) {
            size_t size = 32 + (i * 53 + r * 17 + j->id * 7) % 2048;
            ptr[i] = allocate(size);
            if (!ptr[i]) {
                j->failed = 1;
                while (i) release(ptr[--i]);
                return NULL;
            }
            memset(ptr[i], (int)((i + r + j->id) & 255), size);
        }
        for (i = 0; i < batch; ++i) {
            /* Four complete byte cycles per batch; verify actual stored bytes. */
            j->checksum += ((volatile unsigned char *)ptr[i])[0];
            release(ptr[i]);
        }
    }
    return NULL;
}

static int same_provider(void *symbol, const char *expected) {
    Dl_info info;
    if (!symbol || !dladdr(symbol, &info) || !info.dli_fname) return 0;
    char *actual = realpath(info.dli_fname, NULL);
    char *wanted = realpath(expected, NULL);
    int match = actual && wanted && !strcmp(actual, wanted);
    free(actual);
    free(wanted);
    return match;
}

int main(int argc, char **argv) {
    if (argc != 4 || strlen(argv[1]) != 1 || argv[1][0] < '1' || argv[1][0] > '4') return 2;
    const char *mode = argv[2], *expected = argv[3];
    void *handle = RTLD_DEFAULT;
    const char *a = "malloc", *f = "free";
    if (!strcmp(mode, "mimalloc")) {
        handle = dlopen(expected, RTLD_NOW | RTLD_LOCAL);
        if (!handle) return 4;
        a = "mi_malloc";
        f = "mi_free";
    } else if (strcmp(mode, "default") && strcmp(mode, "jemalloc")) {
        return 4;
    }
    allocate = (void *(*)(size_t))dlsym(handle, a);
    release = (void (*)(void *))dlsym(handle, f);
    if (!same_provider((void *)allocate, expected) || !same_provider((void *)release, expected)) return 5;
    unsigned n = (unsigned)(argv[1][0] - '0'), started = 0;
    pthread_t threads[max_threads];
    struct job jobs[max_threads] = {0};
    struct timespec begin, end;
    if (clock_gettime(CLOCK_MONOTONIC, &begin)) return 3;
    for (unsigned i = 0; i < n; ++i) {
        jobs[i].id = i;
        if (pthread_create(&threads[i], NULL, worker, &jobs[i])) break;
        ++started;
    }
    uint64_t sum = 0;
    int failed = started != n;
    for (unsigned i = 0; i < started; ++i) {
        if (pthread_join(threads[i], NULL)) return 3;
        failed |= jobs[i].failed;
        sum += jobs[i].checksum;
    }
    if (clock_gettime(CLOCK_MONOTONIC, &end)) return 3;
    uint64_t count = (uint64_t)n * batch * rounds;
    int64_t elapsed = (end.tv_sec - begin.tv_sec) * INT64_C(1000000000) + end.tv_nsec - begin.tv_nsec;
    if (failed || sum != count * 255 / 2 || elapsed <= 0) return 3;
    printf("operations=%" PRIu64 " checksum=%" PRIu64 " elapsed_ns=%" PRId64 "\n", count, sum, elapsed);
    if (handle != RTLD_DEFAULT) dlclose(handle);
    return 0;
}
