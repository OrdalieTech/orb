// Minimal C FFI bridge between Orb's iOS Go core and embedded iSH-ARM64.
// Kept strictly in platforms/ios/ so cgo never touches Orb's portable packages (P2).
#ifndef ORB_ISH_H
#define ORB_ISH_H

#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

// Mount the fakefs rootfs at /. Must be called first, once per process.
int orb_ish_mount_fakefs(const char *rootfs_path);

// Become PID 1 inside the iSH kernel.
int orb_ish_become_init(void);

// Mount /proc, /dev/pts, and /tmp inside the guest rootfs.
int orb_ish_mount_kernel_fs(void);

// Mount a real host directory (e.g. the iOS app's Documents/workspace) at
// guest_mountpoint (e.g. "/workspace"), creating the mountpoint if needed.
int orb_ish_mount_realfs(const char *host_dir, const char *guest_mountpoint);

// Write a file inside the mounted guest rootfs with the given octal mode.
int orb_ish_write_file(const char *path, const unsigned char *bytes, size_t len, int mode);

// Install host-owned fds as init's stdin, stdout, and stderr. Kernel takes ownership.
int orb_ish_install_pipe_stdio(int in_rd, int out_wr, int err_wr);

// chdir the init task.
int orb_ish_chdir(const char *path);

// Exec a program in the init task. argv_packed and envp_packed are concatenated
// NUL-terminated strings ending with an extra empty NUL terminator.
int orb_ish_execve(const char *path,
                   size_t argc, const char *argv_packed,
                   size_t envc, const char *envp_packed);

// Start the init task on a detached kernel pthread.
int orb_ish_task_start(void);

typedef void (*orb_ish_exit_cb)(int code);
void orb_ish_register_exit_hook(orb_ish_exit_cb cb);

#ifdef __cplusplus
}
#endif

#endif
