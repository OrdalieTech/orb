// Freestanding Linux AArch64 PID-1 supervisor for Orb's embedded iSH runtime.
// Compiled with: clang -target aarch64-linux-gnu -fuse-ld=lld -nostdlib -static -O2
// Zero external dependencies; multiplexes non-PTY bash exec sessions and interactive PTYs
// over framed binary stdin (fd 0) / stdout (fd 1) pipes to Orb's Go core.

#include <stdint.h>
#include <stddef.h>

// Linux AArch64 syscall numbers (asm-generic/unistd.h)
#define SYS_dup3         24
#define SYS_fcntl        25
#define SYS_ioctl        29
#define SYS_chdir        49
#define SYS_openat       56
#define SYS_close        57
#define SYS_pipe2        59
#define SYS_read         63
#define SYS_write        64
#define SYS_ppoll        73
#define SYS_exit_group   94
#define SYS_kill         129
#define SYS_rt_sigaction 134
#define SYS_setpgid      154
#define SYS_setsid       157
#define SYS_clone        220
#define SYS_execve       221
#define SYS_wait4        260

#define AT_FDCWD         (-100)
#define O_RDONLY         0
#define O_WRONLY         1
#define O_RDWR           2
#define O_NOCTTY         0x100
#define O_NONBLOCK       0x800
#define O_CLOEXEC        0x80000

#define F_GETFL          3
#define F_SETFL          4

#define SIGINT           2
#define SIGKILL          9
#define SIGPIPE          13
#define SIGTERM          15
#define SIGCHLD          17

#define WNOHANG          1
#define EINTR            4
#define EAGAIN           11

#define POLLIN           0x0001
#define POLLERR          0x0008
#define POLLHUP          0x0010
#define POLLNVAL         0x0020

#define TIOCSCTTY        0x540e
#define TIOCSWINSZ       0x5414
#define TIOCGPTN         0x80045430UL
#define TIOCSPTLCK       0x40045431UL

#define SA_RESTART       0x10000000UL
#define SA_NOCLDSTOP     0x00000001UL

// Wire opcodes
#define OP_EXEC          1
#define OP_PTY           2
#define OP_WRITE         3
#define OP_RESIZE        4
#define OP_KILL          5
#define OP_SHUTDOWN      6

#define OP_READY         0x80
#define OP_DATA          0x81
#define OP_EXIT          0x82
#define OP_ERR           0x83

#define MAX_SESSIONS     32
#define MAX_PAYLOAD      (256 * 1024)
#define MAX_ENV          128

struct pollfd {
    int32_t fd;
    int16_t events;
    int16_t revents;
};

struct timespec {
    int64_t tv_sec;
    int64_t tv_nsec;
};

struct winsize {
    uint16_t ws_row;
    uint16_t ws_col;
    uint16_t ws_xpixel;
    uint16_t ws_ypixel;
};

struct k_sigaction {
    void (*sa_handler)(int);
    uint64_t sa_flags;
    void (*sa_restorer)(void);
    uint64_t sa_mask;
};

static inline long sc6(long n, long a0, long a1, long a2, long a3, long a4, long a5) {
    register long x8 __asm__("x8") = n;
    register long x0 __asm__("x0") = a0;
    register long x1 __asm__("x1") = a1;
    register long x2 __asm__("x2") = a2;
    register long x3 __asm__("x3") = a3;
    register long x4 __asm__("x4") = a4;
    register long x5 __asm__("x5") = a5;
    __asm__ volatile("svc #0"
                     : "+r"(x0)
                     : "r"(x8), "r"(x1), "r"(x2), "r"(x3), "r"(x4), "r"(x5)
                     : "memory", "cc");
    return x0;
}

static inline long sc0(long n) { return sc6(n, 0, 0, 0, 0, 0, 0); }
static inline long sc1(long n, long a0) { return sc6(n, a0, 0, 0, 0, 0, 0); }
static inline long sc2(long n, long a0, long a1) { return sc6(n, a0, a1, 0, 0, 0, 0); }
static inline long sc3(long n, long a0, long a1, long a2) { return sc6(n, a0, a1, a2, 0, 0, 0); }
static inline long sc4(long n, long a0, long a1, long a2, long a3) { return sc6(n, a0, a1, a2, a3, 0, 0); }
static inline long sc5(long n, long a0, long a1, long a2, long a3, long a4) { return sc6(n, a0, a1, a2, a3, a4, 0); }

void *memcpy(void *dst, const void *src, size_t n) {
    uint8_t *d = (uint8_t *)dst;
    const uint8_t *s = (const uint8_t *)src;
    for (size_t i = 0; i < n; i++) d[i] = s[i];
    return dst;
}

void *memset(void *dst, int c, size_t n) {
    uint8_t *d = (uint8_t *)dst;
    for (size_t i = 0; i < n; i++) d[i] = (uint8_t)c;
    return dst;
}

static size_t cstrlen(const char *s) {
    size_t n = 0;
    while (s[n]) n++;
    return n;
}

static uint16_t rd16(const uint8_t *p) {
    return (uint16_t)p[0] | ((uint16_t)p[1] << 8);
}

static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

static void wr32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)(v & 0xff);
    p[1] = (uint8_t)((v >> 8) & 0xff);
    p[2] = (uint8_t)((v >> 16) & 0xff);
    p[3] = (uint8_t)((v >> 24) & 0xff);
}

static int write_all(int fd, const void *buf, size_t len) {
    const uint8_t *p = (const uint8_t *)buf;
    while (len > 0) {
        long r = sc3(SYS_write, fd, (long)p, (long)len);
        if (r == -EINTR) continue;
        if (r <= 0) return -1;
        p += r;
        len -= (size_t)r;
    }
    return 0;
}

static void send_frame(uint8_t op, uint32_t id, const void *data, uint32_t len) {
    uint8_t hdr[9];
    hdr[0] = op;
    wr32(hdr + 1, id);
    wr32(hdr + 5, len);
    (void)write_all(1, hdr, 9);
    if (len > 0 && data != NULL) {
        (void)write_all(1, data, len);
    }
}

static void send_err(uint32_t id, const char *msg) {
    send_frame(OP_ERR, id, msg, (uint32_t)cstrlen(msg));
}

static void send_exit(uint32_t id, int32_t code) {
    uint8_t buf[4];
    wr32(buf, (uint32_t)code);
    send_frame(OP_EXIT, id, buf, 4);
}

static void set_nonblock(int fd) {
    long fl = sc3(SYS_fcntl, fd, F_GETFL, 0);
    if (fl >= 0) {
        (void)sc3(SYS_fcntl, fd, F_SETFL, fl | O_NONBLOCK);
    }
}

struct session {
    int active;
    uint32_t id;
    int pid;
    int fd;        // stdout/stderr pipe read end, or pty master fd
    int is_pty;
    int exited;
    int exit_code;
};

static struct session g_sessions[MAX_SESSIONS];
static uint8_t g_inbuf[MAX_PAYLOAD + 16];
static size_t g_inlen = 0;
static uint8_t g_io_buf[16384];
static char g_cwd_buf[4096];
static char g_cmd_buf[MAX_PAYLOAD + 1];
static char g_env_buf[65536];
static char *g_envp[MAX_ENV + 1];

static struct session *find_session(uint32_t id) {
    for (int i = 0; i < MAX_SESSIONS; i++) {
        if (g_sessions[i].active && g_sessions[i].id == id) return &g_sessions[i];
    }
    return NULL;
}

static struct session *alloc_session(uint32_t id) {
    for (int i = 0; i < MAX_SESSIONS; i++) {
        if (!g_sessions[i].active) {
            memset(&g_sessions[i], 0, sizeof(g_sessions[i]));
            g_sessions[i].active = 1;
            g_sessions[i].id = id;
            g_sessions[i].fd = -1;
            return &g_sessions[i];
        }
    }
    return NULL;
}

static void build_envp(const uint8_t *raw, size_t len) {
    if (len >= sizeof(g_env_buf)) len = sizeof(g_env_buf) - 1;
    memcpy(g_env_buf, raw, len);
    g_env_buf[len] = '\0';
    int n = 0;
    size_t pos = 0;
    while (pos < len && n < MAX_ENV) {
        if (g_env_buf[pos] != '\0') {
            g_envp[n++] = &g_env_buf[pos];
        }
        while (pos < len && g_env_buf[pos] != '\0') pos++;
        pos++;
    }
    if (n == 0) {
        g_envp[n++] = "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";
        g_envp[n++] = "HOME=/workspace";
        g_envp[n++] = "TMPDIR=/tmp";
        g_envp[n++] = "TERM=xterm-256color";
        g_envp[n++] = "LANG=C.UTF-8";
        g_envp[n++] = "SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt";
    }
    g_envp[n] = NULL;
}

static void format_pts_path(char *out, uint32_t num) {
    const char *pfx = "/dev/pts/";
    int i = 0;
    while (pfx[i]) { out[i] = pfx[i]; i++; }
    char tmp[16];
    int t = 0;
    if (num == 0) tmp[t++] = '0';
    else {
        while (num > 0) { tmp[t++] = (char)('0' + (num % 10)); num /= 10; }
    }
    while (t > 0) out[i++] = tmp[--t];
    out[i] = '\0';
}

static void close_extra_fds(void) {
    for (int i = 0; i < MAX_SESSIONS; i++) {
        if (g_sessions[i].active && g_sessions[i].fd >= 3) {
            (void)sc1(SYS_close, g_sessions[i].fd);
        }
    }
}

static void handle_exec(uint32_t id, const uint8_t *p, uint32_t len) {
    if (len < 6) { send_err(id, "bad exec payload"); return; }
    uint16_t cwd_len = rd16(p);
    uint16_t cmd_len = rd16(p + 2);
    uint16_t env_len = rd16(p + 4);
    if ((uint32_t)(6 + cwd_len + cmd_len + env_len) > len) {
        send_err(id, "truncated exec payload");
        return;
    }
    struct session *s = alloc_session(id);
    if (!s) { send_err(id, "too many sessions"); return; }

    size_t cl = cwd_len < sizeof(g_cwd_buf) - 1 ? cwd_len : sizeof(g_cwd_buf) - 1;
    memcpy(g_cwd_buf, p + 6, cl);
    g_cwd_buf[cl] = '\0';

    size_t ml = (size_t)cmd_len;
    if (ml >= sizeof(g_cmd_buf)) ml = sizeof(g_cmd_buf) - 1;
    memcpy(g_cmd_buf, p + 6 + cwd_len, ml);
    g_cmd_buf[ml] = '\0';

    build_envp(p + 6 + cwd_len + cmd_len, env_len);

    int fds[2];
    if (sc2(SYS_pipe2, (long)fds, O_CLOEXEC) < 0) {
        s->active = 0;
        send_err(id, "pipe2 failed");
        return;
    }

    long pid = sc5(SYS_clone, SIGCHLD, 0, 0, 0, 0);
    if (pid < 0) {
        (void)sc1(SYS_close, fds[0]);
        (void)sc1(SYS_close, fds[1]);
        s->active = 0;
        send_err(id, "fork failed");
        return;
    }
    if (pid == 0) {
        // Child
        (void)sc0(SYS_setsid);
        (void)sc2(SYS_setpgid, 0, 0);
        (void)sc1(SYS_close, fds[0]);
        close_extra_fds();
        int devnull = (int)sc4(SYS_openat, AT_FDCWD, (long)"/dev/null", O_RDONLY, 0);
        if (devnull >= 0) {
            (void)sc3(SYS_dup3, devnull, 0, 0);
            if (devnull > 2) (void)sc1(SYS_close, devnull);
        }
        (void)sc3(SYS_dup3, fds[1], 1, 0);
        (void)sc3(SYS_dup3, fds[1], 2, 0);
        if (fds[1] > 2) (void)sc1(SYS_close, fds[1]);
        if (g_cwd_buf[0]) {
            (void)sc1(SYS_chdir, (long)g_cwd_buf);
        }
        char *argv[4];
        argv[0] = "/bin/bash";
        argv[1] = "-c";
        argv[2] = g_cmd_buf;
        argv[3] = NULL;
        (void)sc3(SYS_execve, (long)"/bin/bash", (long)argv, (long)g_envp);
        argv[0] = "/bin/sh";
        (void)sc3(SYS_execve, (long)"/bin/sh", (long)argv, (long)g_envp);
        (void)sc1(SYS_exit_group, 127);
    }

    (void)sc1(SYS_close, fds[1]);
    set_nonblock(fds[0]);
    s->pid = (int)pid;
    s->fd = fds[0];
    s->is_pty = 0;
}

static void handle_pty(uint32_t id, const uint8_t *p, uint32_t len) {
    if (len < 8) { send_err(id, "bad pty payload"); return; }
    uint16_t cols = rd16(p);
    uint16_t rows = rd16(p + 2);
    uint16_t cwd_len = rd16(p + 4);
    uint16_t env_len = rd16(p + 6);
    if ((uint32_t)(8 + cwd_len + env_len) > len) {
        send_err(id, "truncated pty payload");
        return;
    }
    struct session *s = alloc_session(id);
    if (!s) { send_err(id, "too many sessions"); return; }

    size_t cl = cwd_len < sizeof(g_cwd_buf) - 1 ? cwd_len : sizeof(g_cwd_buf) - 1;
    memcpy(g_cwd_buf, p + 8, cl);
    g_cwd_buf[cl] = '\0';
    build_envp(p + 8 + cwd_len, env_len);

    int master = (int)sc4(SYS_openat, AT_FDCWD, (long)"/dev/ptmx", O_RDWR | O_NOCTTY | O_CLOEXEC, 0);
    if (master < 0) {
        s->active = 0;
        send_err(id, "open /dev/ptmx failed");
        return;
    }
    int unlock = 0;
    (void)sc3(SYS_ioctl, master, TIOCSPTLCK, (long)&unlock);
    uint32_t ptn = 0;
    if (sc3(SYS_ioctl, master, (long)TIOCGPTN, (long)&ptn) < 0) {
        (void)sc1(SYS_close, master);
        s->active = 0;
        send_err(id, "TIOCGPTN failed");
        return;
    }
    struct winsize ws;
    ws.ws_col = cols > 0 ? cols : 80;
    ws.ws_row = rows > 0 ? rows : 24;
    ws.ws_xpixel = 0;
    ws.ws_ypixel = 0;
    (void)sc3(SYS_ioctl, master, TIOCSWINSZ, (long)&ws);

    char pts_path[32];
    format_pts_path(pts_path, ptn);

    long pid = sc5(SYS_clone, SIGCHLD, 0, 0, 0, 0);
    if (pid < 0) {
        (void)sc1(SYS_close, master);
        s->active = 0;
        send_err(id, "fork failed");
        return;
    }
    if (pid == 0) {
        (void)sc0(SYS_setsid);
        (void)sc1(SYS_close, master);
        close_extra_fds();
        int slave = (int)sc4(SYS_openat, AT_FDCWD, (long)pts_path, O_RDWR, 0);
        if (slave < 0) (void)sc1(SYS_exit_group, 126);
        (void)sc3(SYS_ioctl, slave, TIOCSCTTY, 0);
        (void)sc3(SYS_ioctl, slave, TIOCSWINSZ, (long)&ws);
        (void)sc3(SYS_dup3, slave, 0, 0);
        (void)sc3(SYS_dup3, slave, 1, 0);
        (void)sc3(SYS_dup3, slave, 2, 0);
        if (slave > 2) (void)sc1(SYS_close, slave);
        if (g_cwd_buf[0]) (void)sc1(SYS_chdir, (long)g_cwd_buf);
        char *argv[2];
        argv[0] = "-bash";
        argv[1] = NULL;
        (void)sc3(SYS_execve, (long)"/bin/bash", (long)argv, (long)g_envp);
        argv[0] = "-sh";
        (void)sc3(SYS_execve, (long)"/bin/sh", (long)argv, (long)g_envp);
        (void)sc1(SYS_exit_group, 127);
    }

    set_nonblock(master);
    s->pid = (int)pid;
    s->fd = master;
    s->is_pty = 1;
}

static void handle_frame(uint8_t op, uint32_t id, const uint8_t *p, uint32_t len) {
    switch (op) {
    case OP_EXEC:
        handle_exec(id, p, len);
        break;
    case OP_PTY:
        handle_pty(id, p, len);
        break;
    case OP_WRITE: {
        struct session *s = find_session(id);
        if (s && s->fd >= 0 && len > 0) {
            long r;
            do {
                r = sc3(SYS_write, s->fd, (long)p, (long)len);
            } while (r == -EINTR);
        }
        break;
    }
    case OP_RESIZE: {
        struct session *s = find_session(id);
        if (s && s->fd >= 0 && s->is_pty && len >= 4) {
            struct winsize ws;
            ws.ws_col = rd16(p);
            ws.ws_row = rd16(p + 2);
            ws.ws_xpixel = 0;
            ws.ws_ypixel = 0;
            (void)sc3(SYS_ioctl, s->fd, TIOCSWINSZ, (long)&ws);
        }
        break;
    }
    case OP_KILL: {
        struct session *s = find_session(id);
        if (s && s->pid > 0) {
            (void)sc2(SYS_kill, -s->pid, SIGKILL);
            (void)sc2(SYS_kill, s->pid, SIGKILL);
        }
        break;
    }
    case OP_SHUTDOWN:
        for (int i = 0; i < MAX_SESSIONS; i++) {
            if (g_sessions[i].active && g_sessions[i].pid > 0) {
                (void)sc2(SYS_kill, -g_sessions[i].pid, SIGKILL);
            }
        }
        (void)sc1(SYS_exit_group, 0);
        break;
    }
}

static void drain_session(struct session *s) {
    if (!s->active || s->fd < 0) return;
    for (;;) {
        long n = sc3(SYS_read, s->fd, (long)g_io_buf, sizeof(g_io_buf));
        if (n > 0) {
            send_frame(OP_DATA, s->id, g_io_buf, (uint32_t)n);
            continue;
        }
        if (n == -EINTR) continue;
        if (n == -EAGAIN) break;
        // EOF or error (e.g. EIO on PTY slave close)
        (void)sc1(SYS_close, s->fd);
        s->fd = -1;
        break;
    }
}

static void reap_children(void) {
    for (;;) {
        int32_t status = 0;
        long pid = sc4(SYS_wait4, -1, (long)&status, WNOHANG, 0);
        if (pid <= 0) break;
        for (int i = 0; i < MAX_SESSIONS; i++) {
            if (g_sessions[i].active && g_sessions[i].pid == (int)pid) {
                g_sessions[i].exited = 1;
                int sig = status & 0x7f;
                g_sessions[i].exit_code = sig ? (128 + sig) : ((status >> 8) & 0xff);
                break;
            }
        }
    }
    for (int i = 0; i < MAX_SESSIONS; i++) {
        struct session *s = &g_sessions[i];
        if (!s->active || !s->exited) continue;
        if (s->fd >= 0) drain_session(s);
        // Once child exited and pipe/pty drained or closed, finalize.
        if (s->fd < 0 || s->is_pty) {
            if (s->fd >= 0) {
                (void)sc1(SYS_close, s->fd);
                s->fd = -1;
            }
            uint32_t sid = s->id;
            int code = s->exit_code;
            s->active = 0;
            send_exit(sid, code);
        }
    }
}

static void process_stdin(void) {
    for (;;) {
        if (g_inlen >= sizeof(g_inbuf)) {
            g_inlen = 0; // guard overflow
        }
        long n = sc3(SYS_read, 0, (long)(g_inbuf + g_inlen), (long)(sizeof(g_inbuf) - g_inlen));
        if (n == -EINTR) continue;
        if (n == -EAGAIN) break;
        if (n <= 0) {
            // Host closed stdin: shut down cleanly.
            handle_frame(OP_SHUTDOWN, 0, NULL, 0);
        }
        g_inlen += (size_t)n;
        while (g_inlen >= 9) {
            uint8_t op = g_inbuf[0];
            uint32_t id = rd32(g_inbuf + 1);
            uint32_t len = rd32(g_inbuf + 5);
            if (len > MAX_PAYLOAD) {
                // Corrupt stream: exit
                (void)sc1(SYS_exit_group, 2);
            }
            if (g_inlen < 9 + (size_t)len) break;
            handle_frame(op, id, g_inbuf + 9, len);
            size_t total = 9 + (size_t)len;
            if (g_inlen > total) {
                memcpy(g_inbuf, g_inbuf + total, g_inlen - total);
            }
            g_inlen -= total;
        }
    }
}

static void sig_noop(int sig) { (void)sig; }

void supervisor_main(void) {
    struct k_sigaction sa;
    memset(&sa, 0, sizeof(sa));
    sa.sa_handler = (void (*)(int))1; // SIG_IGN
    (void)sc4(SYS_rt_sigaction, SIGPIPE, (long)&sa, 0, 8);
    sa.sa_handler = sig_noop;
    sa.sa_flags = SA_NOCLDSTOP;
    (void)sc4(SYS_rt_sigaction, SIGCHLD, (long)&sa, 0, 8);

    set_nonblock(0);
    send_frame(OP_READY, 0, NULL, 0);

    struct pollfd pfds[MAX_SESSIONS + 1];
    int map[MAX_SESSIONS + 1];

    for (;;) {
        reap_children();

        int nfds = 0;
        pfds[nfds].fd = 0;
        pfds[nfds].events = POLLIN;
        pfds[nfds].revents = 0;
        map[nfds] = -1;
        nfds++;

        int has_active = 0;
        for (int i = 0; i < MAX_SESSIONS; i++) {
            if (g_sessions[i].active) {
                has_active = 1;
                if (g_sessions[i].fd >= 0) {
                    pfds[nfds].fd = g_sessions[i].fd;
                    pfds[nfds].events = POLLIN;
                    pfds[nfds].revents = 0;
                    map[nfds] = i;
                    nfds++;
                }
            }
        }

        // Sleep indefinitely with zero idle wakeups when no Linux child is active; while children
        // run, keep a 100ms ppoll ceiling for timely exit reaping under iSH.
        struct timespec ts;
        ts.tv_sec = 0;
        ts.tv_nsec = 100000000;
        long timeout_ptr = has_active ? (long)&ts : 0;
        long r = sc5(SYS_ppoll, (long)pfds, nfds, timeout_ptr, 0, 8);
        if (r > 0) {
            if (pfds[0].revents & (POLLIN | POLLHUP | POLLERR)) {
                process_stdin();
            }
            for (int j = 1; j < nfds; j++) {
                if (pfds[j].revents & (POLLIN | POLLHUP | POLLERR | POLLNVAL)) {
                    int idx = map[j];
                    if (idx >= 0 && g_sessions[idx].active) {
                        drain_session(&g_sessions[idx]);
                    }
                }
            }
        }
    }
}

__attribute__((naked, noreturn)) void _start(void) {
    __asm__ volatile(
        "mov x29, #0\n"
        "mov x30, #0\n"
        "bl supervisor_main\n"
        "mov x0, #0\n"
        "mov x8, #94\n"
        "svc #0\n"
    );
}
