#include "orb_ish.h"

#include <errno.h>
#include <stddef.h>
#include <string.h>
#include <sys/stat.h>

#include "misc.h"
#include "kernel/calls.h"
#include "kernel/fs.h"
#include "kernel/init.h"
#include "kernel/task.h"
#include "fs/dev.h"
#include "fs/devices.h"
#include "fs/fd.h"
#include "fs/path.h"
#include "fs/real.h"

extern void (*exit_hook)(struct task *task, int code);

static orb_ish_exit_cb g_exit_cb = NULL;

static void orb_exit_trampoline(struct task *t, int code) {
    if (t == NULL || t->parent != NULL)
        return;
    orb_ish_exit_cb cb = g_exit_cb;
    if (cb != NULL)
        cb(code);
}

int orb_ish_mount_fakefs(const char *rootfs_path) {
    if (rootfs_path == NULL)
        return -EINVAL;
    return mount_root(&fakefs, rootfs_path);
}

int orb_ish_become_init(void) {
    return become_first_process();
}

int orb_ish_mount_kernel_fs(void) {
    if (current == NULL)
        return -EINVAL;
    int err = do_mount(&procfs, "proc", "/proc", "", 0);
    if (err < 0 && err != -EBUSY)
        return err;
    generic_mkdirat(AT_PWD, "/dev", 0755);
    generic_mknodat(AT_PWD, "/dev/null", S_IFCHR | 0666, dev_make(1, 3));
    generic_mknodat(AT_PWD, "/dev/zero", S_IFCHR | 0666, dev_make(1, 5));
    generic_mknodat(AT_PWD, "/dev/random", S_IFCHR | 0666, dev_make(1, 8));
    generic_mknodat(AT_PWD, "/dev/urandom", S_IFCHR | 0666, dev_make(1, 9));
    generic_mknodat(AT_PWD, "/dev/tty", S_IFCHR | 0666, dev_make(5, 0));
    generic_mknodat(AT_PWD, "/dev/ptmx", S_IFCHR | 0666,
                    dev_make(TTY_ALTERNATE_MAJOR, DEV_PTMX_MINOR));
    generic_mkdirat(AT_PWD, "/dev/pts", 0755);
    err = do_mount(&devptsfs, "devpts", "/dev/pts", "", 0);
    if (err < 0 && err != -EBUSY)
        return err;
    generic_mkdirat(AT_PWD, "/dev/shm", 01777);
    (void)do_mount(&tmpfs, "tmpfs", "/dev/shm", "", 0);
    generic_mkdirat(AT_PWD, "/tmp", 01777);
    (void)do_mount(&tmpfs, "tmpfs", "/tmp", "", 0);
    return 0;
}

int orb_ish_mount_realfs(const char *host_dir, const char *guest_mountpoint) {
    if (current == NULL || host_dir == NULL || guest_mountpoint == NULL)
        return -EINVAL;
    generic_mkdirat(AT_PWD, guest_mountpoint, 0755);
    return do_mount(&realfs, host_dir, guest_mountpoint, "", 0);
}

int orb_ish_write_file(const char *path, const unsigned char *bytes, size_t len, int mode) {
    if (current == NULL || path == NULL || (bytes == NULL && len > 0))
        return -EINVAL;
    struct fd *fd = generic_open(path, O_CREAT_ | O_WRONLY_ | O_TRUNC_, mode);
    if (IS_ERR(fd))
        return (int)PTR_ERR(fd);
    size_t written = 0;
    while (written < len) {
        ssize_t n = fd->ops->write(fd, bytes + written, len - written);
        if (n < 0) {
            fd_close(fd);
            return (int)n;
        }
        if (n == 0)
            break;
        written += (size_t)n;
    }
    int rc = fd_close(fd);
    if (rc < 0)
        return rc;
    return (written == len) ? 0 : -EIO;
}

int orb_ish_install_pipe_stdio(int in_rd, int out_wr, int err_wr) {
    return create_piped_stdio_from_fds(in_rd, out_wr, err_wr);
}

int orb_ish_chdir(const char *path) {
    if (current == NULL || path == NULL)
        return -EINVAL;
    struct fd *pwd = generic_open(path, O_RDONLY_, 0);
    if (IS_ERR(pwd))
        return (int)PTR_ERR(pwd);
    fs_chdir(current->fs, pwd);
    return 0;
}

int orb_ish_execve(const char *path,
                   size_t argc, const char *argv_packed,
                   size_t envc, const char *envp_packed) {
    if (current == NULL || path == NULL || argv_packed == NULL)
        return -EINVAL;
    (void)envc;
    return do_execve(path, argc, argv_packed, envp_packed);
}

int orb_ish_task_start(void) {
    if (current == NULL)
        return -EINVAL;
    task_start(current);
    return 0;
}

void orb_ish_register_exit_hook(orb_ish_exit_cb cb) {
    g_exit_cb = cb;
    exit_hook = (cb != NULL) ? orb_exit_trampoline : NULL;
}
