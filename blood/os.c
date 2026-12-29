// Narrow POSIX, zlib and libdeflate bindings. All WP, SSH and SQL behavior lives in Blood.
#define _GNU_SOURCE
#if defined(__APPLE__) && !defined(_DARWIN_C_SOURCE)
#define _DARWIN_C_SOURCE
#endif
#define _POSIX_C_SOURCE 200809L
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <signal.h>
#include <stdint.h>
#include <sys/wait.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <unistd.h>
#include <zlib.h>
#include <libdeflate.h>
#include <pthread.h>
#ifdef __linux__
#include <sched.h>
#endif

// The main thread alone owns SSH and partial-file cleanup. Both the
// compressor and Blood's lazily started pool inherit the blocked mask.
static int block_cleanup_signals(sigset_t *saved) {
    sigset_t mask;
    sigemptyset(&mask);
    sigaddset(&mask, SIGINT);
    sigaddset(&mask, SIGTERM);
    sigaddset(&mask, SIGHUP);
    return pthread_sigmask(SIG_BLOCK, &mask, saved);
}

static _Thread_local sigset_t before_scan;
int wpsb_begin_scan(void) { return block_cleanup_signals(&before_scan); }
void wpsb_end_scan(void) { pthread_sigmask(SIG_SETMASK, &before_scan, NULL); }

static char *filename(const char *p, uint64_t n) {
    if (!n || n >= PATH_MAX || memchr(p, 0, n)) return NULL;
    return strndup(p, n);
}

int wpsb_chmod(const char *p, uint64_t n, uint32_t mode) {
    char *name = filename(p, n);
    if (!name) return -1;
    int result = chmod(name, mode);
    free(name);
    return result;
}

int wpsb_symlink(const char *p, uint64_t n) {
    char *name = filename(p, n);
    struct stat s;
    if (!name) return -1;
    int result = lstat(name, &s) == 0 && S_ISLNK(s.st_mode);
    free(name);
    return result;
}

void wpsb_no_core(void) {
    struct rlimit limit;
    if (!getrlimit(RLIMIT_CORE, &limit)) {
        limit.rlim_cur = 0;
        (void)setrlimit(RLIMIT_CORE, &limit);
    }
}

// gzread permits transparent plaintext input and ignores arbitrary data
// after a member. A staged dump must validate every member before import.
enum { GZIP_BUFFER = 131072, STREAM_EXPORT = 3 };
enum { BLOCK_SIZE = 256 * 1024 };

// Compress only the rewritten export. Each block is a complete gzip
// member with its own CRC and length. Staging validates every member.
typedef struct {
    int fd;
    struct libdeflate_compressor *codec;
    size_t capacity, used;
    unsigned char pending[BLOCK_SIZE];
    unsigned char encoded[];
} export_sink;

static export_sink *open_export(int fd) {
    struct libdeflate_compressor *codec = libdeflate_alloc_compressor(2);
    if (!codec) return NULL;
    size_t capacity = libdeflate_gzip_compress_bound(codec, BLOCK_SIZE);
    export_sink *s = calloc(1, sizeof(*s) + capacity);
    if (!s) { libdeflate_free_compressor(codec); return NULL; }
    s->fd = fd;
    s->codec = codec;
    s->capacity = capacity;
    return s;
}

static int emit_block(export_sink *s, const unsigned char *data, size_t size) {
    size_t n = libdeflate_gzip_compress(s->codec, data, size, s->encoded, s->capacity);
    if (!n) return -1;
    for (size_t pos = 0; pos < n;) {
        ssize_t written = write(s->fd, s->encoded + pos, n - pos);
        if (written < 0 && errno == EINTR) continue;
        if (written <= 0) return -1;
        pos += written;
    }
    return 0;
}

static int write_export(export_sink *s, const unsigned char *data, size_t len) {
    while (len) {
        size_t n = BLOCK_SIZE - s->used;
        if (n > len) n = len;
        if (n == BLOCK_SIZE) {
            if (emit_block(s, data, n)) return -1;
        } else {
            memcpy(s->pending + s->used, data, n);
            s->used += n;
            if (s->used == BLOCK_SIZE) {
                s->used = 0;
                if (emit_block(s, s->pending, BLOCK_SIZE)) return -1;
            }
        }
        data += n;
        len -= n;
    }
    return 0;
}

static int close_export(export_sink *s, int failed) {
    if (!failed && s->used) failed = emit_block(s, s->pending, s->used);
    libdeflate_free_compressor(s->codec);
    if (close(s->fd)) failed = -1;
    free(s);
    return failed;
}

#ifdef __linux__
// One producer and one consumer. A slot stays occupied while compression
// runs, so a slow disk applies backpressure with at most two blocks held.
// The worker never borrows a Blood buffer.
typedef struct {
    pthread_mutex_t lock;
    pthread_cond_t changed;
    pthread_t thread;
    export_sink *writer;
    unsigned head, count, size[2];
    int done, failed;
    unsigned char data[2][BLOCK_SIZE];
} export_queue;

static void *compress_export(void *arg) {
    export_queue *q = arg;
    pthread_mutex_lock(&q->lock);
    for (;;) {
        while (!q->count && !q->done) pthread_cond_wait(&q->changed, &q->lock);
        if (!q->count) break;
        unsigned i = q->head;
        pthread_mutex_unlock(&q->lock);
        int rc = write_export(q->writer, q->data[i], q->size[i]);
        pthread_mutex_lock(&q->lock);
        q->failed = rc != 0;
        q->head ^= 1;
        q->count--;
        pthread_cond_signal(&q->changed);
        if (q->failed) break;
    }
    pthread_mutex_unlock(&q->lock);
    return NULL;
}

// Fall back to the same synchronous writer if resources are limited.
static export_queue *start_compression(export_sink *writer) {
    cpu_set_t cpus;
    if (sched_getaffinity(0, sizeof(cpus), &cpus) || CPU_COUNT(&cpus) < 2) return NULL;
    export_queue *q = calloc(1, sizeof(*q));
    if (!q) return NULL;
    q->writer = writer;
    if (pthread_mutex_init(&q->lock, NULL)) goto release;
    if (pthread_cond_init(&q->changed, NULL)) goto destroy_lock;
    // Keep ControlMaster signal cleanup on the main thread.
    sigset_t saved;
    if (!block_cleanup_signals(&saved)) {
        int rc = pthread_create(&q->thread, NULL, compress_export, q);
        pthread_sigmask(SIG_SETMASK, &saved, NULL);
        if (!rc) return q;
    }
    pthread_cond_destroy(&q->changed);
destroy_lock:
    pthread_mutex_destroy(&q->lock);
release:
    free(q);
    return NULL;
}

static int enqueue(export_queue *q, const unsigned char *buf, unsigned len) {
    pthread_mutex_lock(&q->lock);
    while (len) {
        while (q->count == 2 && !q->failed) pthread_cond_wait(&q->changed, &q->lock);
        if (q->failed) break;
        unsigned i = (q->head + q->count) & 1;
        unsigned n = len < BLOCK_SIZE ? len : BLOCK_SIZE;
        memcpy(q->data[i], buf, n);
        q->size[i] = n;
        q->count++;
        pthread_cond_signal(&q->changed);
        buf += n;
        len -= n;
    }
    pthread_mutex_unlock(&q->lock);
    return len ? -1 : 0;
}

static int finish_compression(export_queue *q) {
    pthread_mutex_lock(&q->lock);
    q->done = 1;
    pthread_cond_signal(&q->changed);
    pthread_mutex_unlock(&q->lock);
    if (pthread_join(q->thread, NULL)) return Z_ERRNO;
    int rc = close_export(q->writer, q->failed);
    pthread_cond_destroy(&q->changed);
    pthread_mutex_destroy(&q->lock);
    free(q);
    return rc;
}
#endif

typedef struct {
    int fd;
    gzFile writer;
    export_sink *sink;
    z_stream reader;
    int end_of_member;
#ifdef __linux__
    size_t before_start;
    export_queue *queue;
#endif
    unsigned char input[];
} dump_file;

static int refill(dump_file *file) {
    ssize_t n;
    do {
        n = read(file->fd, file->input, GZIP_BUFFER);
    } while (n < 0 && errno == EINTR);
    if (n <= 0) return (int)n;
    file->reader.next_in = file->input;
    file->reader.avail_in = (unsigned)n;
    return (int)n;
}

// Only one streamed export is active. Keep the path armed through
// close and sync until the owner has renamed or removed the partial.
static char partial_path[PATH_MAX];
static volatile sig_atomic_t partial_active;

void wpsb_export_done(void) { partial_active = 0; }

uint64_t wpsb_zopen(const char *p, uint64_t n, int write_mode) {
    char *name = filename(p, n);
    if (!name) return 0;
    int flags = write_mode == 2 ? O_APPEND | O_WRONLY : write_mode ? O_CREAT | O_EXCL | O_WRONLY : O_RDONLY;
    int fd = open(name, flags | O_CLOEXEC | O_NOFOLLOW, 0600);
    if (fd < 0) { free(name); return 0; }
    if (write_mode == STREAM_EXPORT) {
        memcpy(partial_path, name, n + 1);
        partial_active = 1;
    }
    free(name);
    dump_file *file = calloc(1, sizeof(*file) + (write_mode ? 0 : GZIP_BUFFER));
    if (!file) goto failed;
    file->fd = fd;
    if (write_mode == STREAM_EXPORT) {
        file->sink = open_export(fd);
        if (!file->sink) goto failed;
#ifdef __linux__
        file->before_start = BLOCK_SIZE;
#endif
    } else if (write_mode) {
        file->writer = gzdopen(fd, write_mode == 2 ? "ab1" : "wb1");
        if (!file->writer) goto failed;
        gzbuffer(file->writer, GZIP_BUFFER);
    } else {
        if (inflateInit2(&file->reader, 15 + 16) != Z_OK) goto failed;
        if (refill(file) <= 0 || file->input[0] != 0x1f ||
            (file->reader.avail_in > 1 && file->input[1] != 0x8b)) {
            inflateEnd(&file->reader);
            goto failed;
        }
    }
    return (uintptr_t)file;
failed:
    close(fd);
    if (write_mode == STREAM_EXPORT) {
        unlink(partial_path);
        wpsb_export_done();
    }
    free(file);
    return 0;
}

int wpsb_zread(uint64_t id, unsigned char *buf, uint64_t len) {
    dump_file *file = (dump_file *)(uintptr_t)id;
    if (!file || file->writer || file->sink || len > INT_MAX) return -1;
    z_stream *s = &file->reader;
    unsigned count = 0;
    while (count < len) {
        if (!s->avail_in) {
            int n = refill(file);
            if (n < 0 || (!n && !file->end_of_member)) return -1;
            if (!n) break;
        }
        // inflateReset keeps unread input, which may already contain the
        // next header. gzip-only mode rejects any non-member suffix.
        if (file->end_of_member) {
            if (inflateReset(s) != Z_OK) return -1;
            file->end_of_member = 0;
        }
        s->next_out = buf + count;
        s->avail_out = (unsigned)len - count;
        int rc = inflate(s, Z_NO_FLUSH);
        count = (unsigned)len - s->avail_out;
        s->next_out = NULL;
        if (rc == Z_STREAM_END) file->end_of_member = 1;
        else if (rc != Z_OK) return -1;
    }
    return (int)count;
}

int wpsb_zwrite(uint64_t id, const unsigned char *buf, uint64_t len) {
    dump_file *file = (dump_file *)(uintptr_t)id;
    if (!file || (!file->writer && !file->sink) || len > INT_MAX) return -1;
#ifdef __linux__
    if (file->before_start) {
        file->before_start -= len < file->before_start ? len : file->before_start;
        if (!file->before_start) file->queue = start_compression(file->sink);
    }
    if (file->queue) return enqueue(file->queue, buf, (unsigned)len);
#endif
    if (file->sink) return write_export(file->sink, buf, len);
    return gzwrite(file->writer, buf, (unsigned)len) == (int)len ? 0 : -1;
}

int wpsb_zclose(uint64_t id) {
    dump_file *file = (dump_file *)(uintptr_t)id;
    if (!file) return -1;
    int rc;
    if (file->sink) {
#ifdef __linux__
        if (file->queue) {
            rc = finish_compression(file->queue);
            free(file);
            return rc;
        }
#endif
        rc = close_export(file->sink, 0);
    } else if (file->writer) {
        rc = gzclose(file->writer);
    } else {
        rc = inflateEnd(&file->reader);
        if (close(file->fd)) rc = Z_ERRNO;
    }
    free(file);
    return rc;
}

int wpsb_sync(const char *p, uint64_t n) {
    char *name = filename(p, n);
    if (!name) return -1;
    int fd = open(name, O_RDWR | O_CLOEXEC | O_NOFOLLOW);
    free(name);
    if (fd < 0) return -1;
    int rc = fsync(fd);
    return close(fd) || rc;
}

// Inflate a single gzip member from the SSH channel. Never keep a borrowed
// Blood buffer across a call. Z_STREAM_END verifies both length and CRC.
uint64_t wpsb_decoder(void) {
    z_stream *s = calloc(1, sizeof(*s));
    if (!s) return 0;
    if (inflateInit2(s, 15 + 16) != Z_OK) { free(s); return 0; }
    return (uintptr_t)s;
}

int wpsb_decode(uint64_t id, const unsigned char *src, uint64_t n,
                unsigned char *dst, uint64_t size, uint64_t *counts, uint64_t count) {
    if (n > UINT_MAX || size > UINT_MAX || count != 2) return -1;
    z_stream *s = (z_stream *)(uintptr_t)id;
    s->next_in = (unsigned char *)src;
    s->avail_in = (unsigned)n;
    s->next_out = dst;
    s->avail_out = (unsigned)size;
    int rc = inflate(s, Z_NO_FLUSH);
    counts[0] = n - s->avail_in;
    counts[1] = size - s->avail_out;
    s->next_in = s->next_out = NULL;
    if (rc == Z_STREAM_END) return 1;
    return rc == Z_OK && (counts[0] || counts[1]) ? 0 : -1;
}

void wpsb_decoder_end(uint64_t id) {
    z_stream *s = (z_stream *)(uintptr_t)id;
    inflateEnd(s);
    free(s);
}

// A detached ControlMaster survives the CLI. Prepare its shutdown command
// before connecting, so the handler only needs async-signal-safe POSIX calls.
// The CLI has at most two logins (a provider's pull and push endpoints).

static volatile sig_atomic_t active;
static struct {
    char *program, *dir, *socket, *host;
} cleanup[2];

static void interrupted(int sig) {
    if (partial_active) unlink(partial_path);
    for (sig_atomic_t i = 0; i < active; i++) {
        pid_t pid = fork();
        if (pid == 0) {
            alarm(5);
            char *argv[] = {"ssh", "-S", cleanup[i].socket, "-O", "exit", "--", cleanup[i].host, NULL};
            execv(cleanup[i].program, argv);
            _exit(127);
        }
        if (pid > 0) {
            while (waitpid(pid, NULL, 0) < 0 && errno == EINTR) {}
        }
        unlink(cleanup[i].socket);
        rmdir(cleanup[i].dir);
    }
    // SA_RESETHAND has already restored the default action.
    kill(getpid(), sig);
}

void wpsb_on_signal(const char *prog, uint64_t np, const char *dir, uint64_t nd,
                    const char *sock, uint64_t ns, const char *host, uint64_t nh) {
    sig_atomic_t i = active;
    if (i >= 2 || !np || prog[0] != '/') return;
    cleanup[i].program = filename(prog, np);
    cleanup[i].dir = filename(dir, nd);
    cleanup[i].socket = filename(sock, ns);
    cleanup[i].host = filename(host, nh);
    if (!cleanup[i].program || !cleanup[i].dir || !cleanup[i].socket || !cleanup[i].host) {
        free(cleanup[i].program); free(cleanup[i].dir);
        free(cleanup[i].socket); free(cleanup[i].host);
        return;
    }
    active = i + 1;
    if (i == 0) {
        struct sigaction action = {0};
        action.sa_handler = interrupted;
        action.sa_flags = SA_RESETHAND;
        sigemptyset(&action.sa_mask);
        sigaddset(&action.sa_mask, SIGINT);
        sigaddset(&action.sa_mask, SIGTERM);
        sigaddset(&action.sa_mask, SIGHUP);
        sigaction(SIGINT, &action, NULL);
        sigaction(SIGTERM, &action, NULL);
        sigaction(SIGHUP, &action, NULL);
    }
}

void wpsb_disarm(void) {
    sig_atomic_t n = active;
    active = 0;
    for (sig_atomic_t i = 0; i < n; i++) {
        free(cleanup[i].program); free(cleanup[i].dir);
        free(cleanup[i].socket); free(cleanup[i].host);
    }
}
