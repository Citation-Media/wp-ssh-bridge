// Linux-only native test. Include the bindings so the test can check the
// actual worker selection without exposing implementation details via FFI.
#include "../blood/os.c"
#include <assert.h>
#include <stdio.h>

static void check_chunks(int threaded, unsigned trial) {
    const unsigned sizes[] = {
        7, 1, 19965, BLOCK_SIZE - 1, BLOCK_SIZE + 1,
        320, 3 * BLOCK_SIZE + 17, 3476, BLOCK_SIZE, 1
    };
    const unsigned count = sizeof(sizes) / sizeof(sizes[0]);
    unsigned char *data = malloc(4 * BLOCK_SIZE);
    assert(data);
    const char *path = "export.gz";
    uint64_t file = wpsb_zopen(path, strlen(path), STREAM_EXPORT);
    assert(file);
    for (unsigned i = 0; i < count; i++) {
        unsigned n = sizes[(i + trial) % count];
        for (unsigned j = 0; j < n; j++) data[j] = (j * 17 + i * (j + 13)) % 251;
        assert(!wpsb_zwrite(file, data, n));
        // Blood is free to reuse its output buffer immediately.
        memset(data, 0x7f, n);
    }
    assert(!!((dump_file *)(uintptr_t)file)->queue == threaded);
    assert(!wpsb_zclose(file));
    wpsb_export_done();

    file = wpsb_zopen(path, strlen(path), 0);
    assert(file);
    for (unsigned i = 0; i < count; i++) {
        unsigned n = sizes[(i + trial) % count];
        assert(wpsb_zread(file, data, n) == (int)n);
        for (unsigned j = 0; j < n; j++) assert(data[j] == (j * 17 + i * (j + 13)) % 251);
    }
    assert(!wpsb_zread(file, data, 12));
    assert(!wpsb_zclose(file));
    assert(!unlink(path));
    free(data);
}

int main(void) {
    cpu_set_t allowed;
    assert(!sched_getaffinity(0, sizeof(allowed), &allowed));
    int threaded = CPU_COUNT(&allowed) > 1;
    char dir[] = "/tmp/wpsb-compression.XXXXXX";
    assert(mkdtemp(dir) && !chdir(dir));
    for (unsigned i = 0; i < 10; i++) check_chunks(threaded, i);
    assert(!chdir("/") && !rmdir(dir));
    printf("10 chunk permutations passed (%s)\n", threaded ? "threaded" : "synchronous");
}
