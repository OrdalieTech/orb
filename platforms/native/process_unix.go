//go:build !windows

package native

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"golang.org/x/sys/unix"
)

// DetachedProcAttr starts a daemon outside this process's session.
func DetachedProcAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// Exec replaces this process with path.
func Exec(path string, argv, environment []string) error {
	return unix.Exec(path, argv, environment)
}

// ReapInherited waits, until ctx ends, on the children this process had when it began: an earlier
// image of it that replaced itself with Exec started them, and no one else waits on them, so each
// would stay a zombie once it exits (a Mitosis daemon restarted in place kept a dozen). Call it
// before this process starts any child of its own.
func ReapInherited(ctx context.Context) {
	if pids := children(os.Getpid()); len(pids) > 0 {
		go reap(ctx, pids, 5*time.Second)
	}
}

// reap collects each of pids as it exits, checking every interval, until all are gone or ctx ends.
func reap(ctx context.Context, pids []int, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		pids = slices.DeleteFunc(pids, func(pid int) bool {
			var status syscall.WaitStatus
			got, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
			return got == pid || err != nil // reaped, or not this process's child any more
		})
		if len(pids) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// children lists the processes whose parent is parent: from procfs where there is one, else ps.
func children(parent int) []int {
	var pids []int
	if entries, err := os.ReadDir(procfs); err == nil {
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			stat, err := os.ReadFile(filepath.Join(procfs, entry.Name(), "stat"))
			end := bytes.LastIndexByte(stat, ')')
			if err != nil || end < 0 {
				continue
			}
			// After the command in parentheses: state, then the parent's pid.
			if fields := strings.Fields(string(stat[end+1:])); len(fields) > 1 && fields[1] == strconv.Itoa(parent) {
				pids = append(pids, pid)
			}
		}
		return pids
	}
	output, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(output), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[1] == strconv.Itoa(parent) {
			if pid, err := strconv.Atoi(fields[0]); err == nil {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// procfs is replaced in tests to exercise the ps path on Linux.
var procfs = "/proc"

// RequireOfflineMigration refuses while another Orb process of this user
// selects the same agent directory, as a RunningError.
func RequireOfflineMigration(ctx context.Context, agentDir string) error {
	// Sandboxed iOS apps run strictly single-process with no /bin/ps or external legacy writers.
	if runtime.GOOS == "ios" {
		return nil
	}
	processes, probe := orbProcessesFromPS, processEnvironmentFromPS
	// Slim container images ship no ps; Linux exposes the same facts in procfs.
	if _, err := os.Stat(filepath.Join(procfs, "self", "environ")); err == nil {
		processes, probe = orbProcessesFromProcfs, processEnvironmentFromProcfs
	}
	pids, err := processes(ctx)
	if err != nil {
		return errors.New("cannot verify that legacy Orb writers are stopped")
	}
	for _, pid := range pids {
		environment, probeErr := probe(ctx, pid)
		if probeErr != nil {
			// Only an Orb past the database cutover hides its environment (teamenv.Hide), and one
			// exiting has no environment left to read while it still answers a signal: neither
			// is a legacy writer.
			if errors.Is(probeErr, fs.ErrPermission) || errors.Is(probeErr, syscall.ESRCH) || errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				continue
			}
			return errors.New("cannot inspect a running Orb process before migration")
		}
		configured := os.Getenv(config.EnvAgentDir)
		if configured != "" && !strings.Contains(environment, config.EnvAgentDir+"="+configured+" ") && !strings.HasSuffix(strings.TrimSpace(environment), config.EnvAgentDir+"="+configured) {
			continue
		}
		if configured == "" && strings.Contains(environment, config.EnvAgentDir+"=") {
			continue
		}
		return RunningError{pid}
	}
	return nil
}

// stopProcess asks another Orb to exit and waits for it, up to ten seconds.
func stopProcess(pid int) error {
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for range 100 {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("Orb process %d did not exit", pid) //nolint:staticcheck // Product name.
}

// describeProcess is the command line another Orb runs, for the user to recognize it.
func describeProcess(pid int) string {
	output, _ := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	return strings.TrimSpace(string(output))
}

func isOrbProcess(uid, pid int, command string) bool {
	name := filepath.Base(command)
	return uid == os.Getuid() && pid != os.Getpid() && (name == "orb" || strings.HasPrefix(name, "orb-"))
}

func orbProcessesFromPS(ctx context.Context) ([]int, error) {
	output, err := exec.CommandContext(ctx, "ps", "-axo", "uid=,pid=,comm=").Output()
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		uid, _ := strconv.Atoi(fields[0])
		pid, _ := strconv.Atoi(fields[1])
		if isOrbProcess(uid, pid, strings.Join(fields[2:], " ")) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

func processEnvironmentFromPS(ctx context.Context, pid int) (string, error) {
	output, err := exec.CommandContext(ctx, "ps", "eww", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	return string(output), err
}

func orbProcessesFromProcfs(context.Context) ([]int, error) {
	entries, err := os.ReadDir(procfs)
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		// Like ps uid=, the owner of /proc/<pid> is the process's effective user.
		info, statErr := os.Stat(filepath.Join(procfs, entry.Name()))
		command, readErr := os.ReadFile(filepath.Join(procfs, entry.Name(), "comm"))
		status, statusErr := os.ReadFile(filepath.Join(procfs, entry.Name(), "stat"))
		if statErr != nil || readErr != nil || statusErr != nil {
			continue // The process exited during the scan.
		}
		// A zombie writes nothing and hides its environment; ps lists it as <defunct>.
		if end := bytes.LastIndexByte(status, ')'); end < 0 || end+2 >= len(status) || status[end+2] == 'Z' || status[end+2] == 'X' {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if ok && isOrbProcess(int(stat.Uid), pid, strings.TrimSpace(string(command))) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

func processEnvironmentFromProcfs(_ context.Context, pid int) (string, error) {
	data, err := os.ReadFile(filepath.Join(procfs, strconv.Itoa(pid), "environ"))
	return strings.ReplaceAll(string(data), "\x00", " "), err
}
