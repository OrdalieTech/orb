//go:build !js && !wasip1

package antigravity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/internal/proctree"
	"github.com/OrdalieTech/orb/internal/toolenv"
)

// findAgyBinary locates the unmodified official `agy` binary using only the explicit env.
func findAgyBinary(env []string) (string, error) {
	if p, err := toolenv.LookPath("agy", env); err == nil && p != "" {
		return p, nil
	}
	exe := "agy"
	if runtime.GOOS == "windows" {
		exe = "agy.exe"
	}
	var candidates []string
	if home := homeDir(env); home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", exe),
			filepath.Join(home, "bin", exe),
			filepath.Join(home, ".antigravity", "bin", exe),
		)
	}
	if runtime.GOOS != "windows" {
		candidates = append(candidates,
			filepath.Join("/opt/homebrew/bin", exe),
			filepath.Join("/usr/local/bin", exe),
		)
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand, nil
		}
	}
	return "", errors.New("antigravity CLI (`agy`) not found on PATH; install it with `curl -fsSL https://antigravity.google/cli/install.sh | bash` (or `brew install antigravity-cli`), then sign in with `agy login`")
}

// tail keeps the last bytes written to it: what agy said before it stopped.
type tail struct {
	mu   sync.Mutex
	data []byte
}

func (t *tail) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data = append(t.data, data...)
	if extra := len(t.data) - 4<<10; extra > 0 {
		t.data = append([]byte(nil), t.data[extra:]...)
	}
	return len(data), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(bytes.ToValidUTF8(t.data, nil)))
}

func spawnAgyACP(cwd string, env []string) (*acpProcess, error) {
	bin, err := findAgyBinary(env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "acp", "--cli_dir_name", settingsName)
	cmd.Dir, cmd.Env = cwd, env
	proctree.Isolate(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("antigravity: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("antigravity: stdout pipe: %w", err)
	}
	stderr := &tail{}
	cmd.Stderr = stderr
	// A shell agy leaves behind holds its stderr; Wait must not wait for it.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("antigravity: start agy: %w", err)
	}
	return &acpProcess{
		stdin: stdin, stdout: stdout, stderr: stderr.String,
		close: sync.OnceFunc(func() {
			_ = stdin.Close()
			kill := time.AfterFunc(1500*time.Millisecond, func() { _ = proctree.Kill(cmd.Process.Pid) })
			_ = cmd.Wait()
			kill.Stop()
		}),
	}, nil
}

// runAgy runs one agy command to its end and returns what it printed.
func runAgy(ctx context.Context, env []string, args ...string) (stdout, stderr string, err error) {
	bin, err := findAgyBinary(env)
	if err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var out bytes.Buffer
	failed := &tail{}
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &out, failed, time.Second
	err = cmd.Run()
	return out.String(), failed.String(), err
}

// runSignIn runs agy's own sign-in: heard gets what it prints, its questions among them, and each
// answer goes back as a line.
func runSignIn(ctx context.Context, env []string, heard func(output string), answers <-chan string) error {
	bin, err := findAgyBinary(env)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "login", "--no-browser")
	cmd.Env, cmd.WaitDelay = env, time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	cmd.Stdout = &hearing{heard}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		for {
			select {
			case answer := <-answers:
				_, _ = io.WriteString(stdin, answer+"\n")
			case <-ctx.Done():
				return
			}
		}
	}()
	return cmd.Wait()
}

type hearing struct{ heard func(string) }

func (h *hearing) Write(output []byte) (int, error) {
	h.heard(string(output))
	return len(output), nil
}
