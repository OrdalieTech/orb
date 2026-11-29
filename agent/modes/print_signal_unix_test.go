//go:build !windows

package modes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
)

func TestRunPrintModeSubprocessExitsWithSignalCode(t *testing.T) {
	root := t.TempDir()
	ready := filepath.Join(root, "ready")
	command := exec.Command(os.Args[0], "-test.run=^TestRunPrintModeSignalHelper$")
	command.Env = append(os.Environ(),
		"ORB_PRINT_SIGNAL_HELPER=1",
		"ORB_PRINT_SIGNAL_READY="+ready,
	)
	output := &lockedBuffer{}
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})

	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper did not become ready: %s", output.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := command.Wait()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() != 143 {
		t.Fatalf("wait error = %v, output = %q", err, output.String())
	}
	if output.String() != "" {
		t.Fatalf("signal shutdown output = %q", output.String())
	}
}

func TestRunPrintModeSignalHelper(t *testing.T) {
	if os.Getenv("ORB_PRINT_SIGNAL_HELPER") != "1" {
		t.Skip("subprocess helper")
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("unused")})
	session := newPrintAgent(provider)
	session.Subscribe(func(ctx context.Context, _ engine.AgentEvent) error {
		if err := os.WriteFile(os.Getenv("ORB_PRINT_SIGNAL_READY"), []byte("ready"), 0o600); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
	code := RunPrintMode(context.Background(), session, PrintModeOptions{
		InitialMessage: "block",
	})
	os.Exit(code)
}

// Ctrl+C runs print mode's shutdown: the tool commands it started, which run
// in their own process groups and outlive a killed parent, are killed with it.
func TestRunPrintModeInterruptKillsToolCommands(t *testing.T) {
	if signal.Ignored(os.Interrupt) {
		t.Skip("SIGINT is inherited ignored, which print mode keeps")
	}
	root := t.TempDir()
	ready, pidFile := filepath.Join(root, "ready"), filepath.Join(root, "pid")
	command := exec.Command(os.Args[0], "-test.run=^TestRunPrintModeInterruptHelper$")
	command.Env = append(os.Environ(), "ORB_PRINT_SIGNAL_HELPER=1", "ORB_PRINT_SIGNAL_READY="+ready, "ORB_PRINT_SIGNAL_PID="+pidFile)
	output := &lockedBuffer{}
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for _, err := os.Stat(ready); err != nil; _, err = os.Stat(ready) {
		if time.Now().After(deadline) {
			t.Fatalf("helper did not become ready: %s", output.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	if err := command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err = command.Wait()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() != 130 {
		t.Fatalf("wait error = %v, output = %q", err, output.String())
	}
	// The killed command is reaped by init, so it can linger briefly as a zombie.
	for syscall.Kill(child, 0) == nil {
		if stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", child)); err == nil && strings.Contains(string(stat), ") Z ") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tool command %d outlived the interrupted print mode", child)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunPrintModeInterruptHelper(t *testing.T) {
	if os.Getenv("ORB_PRINT_SIGNAL_HELPER") != "1" {
		t.Skip("subprocess helper")
	}
	pidFile := os.Getenv("ORB_PRINT_SIGNAL_PID")
	go func() {
		_, _ = tools.NewLocalBashOperations().Exec(context.Background(), "echo $$ > '"+pidFile+"'; exec sleep 60", t.TempDir(), tools.BashExecOptions{})
	}()
	for _, err := os.Stat(pidFile); err != nil; _, err = os.Stat(pidFile) {
		time.Sleep(10 * time.Millisecond)
	}
	TestRunPrintModeSignalHelper(t)
}

type lockedBuffer struct {
	mu     sync.Mutex
	buffer []byte
}

func (buffer *lockedBuffer) Write(value []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	buffer.buffer = append(buffer.buffer, value...)
	return len(value), nil
}

func (buffer *lockedBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return string(buffer.buffer)
}
