// The orb linked into the iOS app (platforms/ios/core): runs `orb mitosis run` (with in-process
// local agent hosting + embedded iSH-ARM64 Linux) and `orb app` over two pipes, in [home], until
// its input closes. Returns its exit code.
int OrbApp(const char *home, const char *deviceName, const char *bundlePath, int in, int out);

// Writes the current embedded Linux setup/boot status into buf (empty once ready).
int OrbLinuxStatus(char *buf, int cap);
