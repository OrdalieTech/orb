//go:build !windows

package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestMigrationProcessExitsDuringInspection(t *testing.T) {
	process := exec.Command("sleep", "30")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Process.Kill(); _ = process.Wait() })
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -axo ]; then echo '%d %d orb'; else exit 1; fi\n", os.Getuid(), process.Process.Pid)
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	previous := procfs
	procfs = filepath.Join(bin, "no-procfs")
	t.Cleanup(func() { procfs = previous })
	if err := RequireOfflineMigration(context.Background(), bin); err == nil {
		t.Fatal("allowed migration without inspecting a live process")
	}
	_ = process.Process.Kill()
	_ = process.Wait()
	if err := RequireOfflineMigration(context.Background(), bin); err != nil {
		t.Fatal("exited process blocked migration:", err)
	}
}

// A migration blocked by an Orb still on the previous version
// offers to stop it, and continues once it has exited.
func TestMigrationOffersToStopTheOldOrb(t *testing.T) {
	process := exec.Command("sleep", "30")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = process.Wait(); close(done) }()
	t.Cleanup(func() { _ = process.Process.Kill(); <-done })
	pid := process.Process.Pid
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\n-axo) echo '%d %d orb';;\n-o) echo 'orb --old';;\n*) kill -0 %d 2>/dev/null || exit 1; echo 'orb HOME=/home';;\nesac\n", os.Getuid(), pid, pid)
	if err := os.WriteFile(filepath.Join(bin, "ps"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/bin:/usr/bin")
	t.Setenv("ORB_AGENT_DIR", "")
	previous := procfs
	procfs = filepath.Join(bin, "no-procfs")
	t.Cleanup(func() { procfs = previous })
	var offered string
	answer := false
	confirm := func(offeredPID int, command string) bool {
		offered = fmt.Sprint(offeredPID, " ", command)
		return answer
	}
	if err := StopLegacyWriters(context.Background(), bin, confirm); err == nil || offered != fmt.Sprint(pid, " orb --old") {
		t.Fatalf("declined: %v %q", err, offered)
	}
	answer = true
	if err := StopLegacyWriters(context.Background(), bin, confirm); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Fatal("the old Orb still runs")
	}
}

// A child this process started without anyone waiting on it, as one an earlier image started
// before Exec, is listed among its children and reaped once it exits, instead of staying a zombie.
func TestReapInheritedCollectsAnOrphanedChild(t *testing.T) {
	process, err := os.StartProcess("/bin/sh", []string{"sh", "-c", "exit 0"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	pid := process.Pid
	if !slices.Contains(children(os.Getpid()), pid) {
		t.Fatalf("children of %d lack %d", os.Getpid(), pid)
	}
	done := make(chan struct{})
	go func() { reap(t.Context(), []int{pid}, 10*time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the exited child was never reaped")
	}
	// Reaped, it is no longer a zombie answering signals.
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("pid %d after reaping: %v", pid, err)
	}
}

// Without procfs, ps lists the children.
func TestChildrenWithoutProcfs(t *testing.T) {
	previous := procfs
	procfs = filepath.Join(t.TempDir(), "no-procfs")
	t.Cleanup(func() { procfs = previous })
	process, err := os.StartProcess("/bin/sh", []string{"sh", "-c", "sleep 5"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Kill(); _, _ = process.Wait() })
	if !slices.Contains(children(os.Getpid()), process.Pid) {
		t.Fatalf("ps children of %d lack %d", os.Getpid(), process.Pid)
	}
}
