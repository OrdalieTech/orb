//go:build !js && !wasip1

package antigravity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/proctree"
	"github.com/OrdalieTech/orb/internal/toolenv"
)

type acpProcess struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	close  func() error
}

type processSpawner func(ctx context.Context, cwd string, env []string, skipPermissions bool) (*acpProcess, error)

// findAgyBinary locates the unmodified official `agy` binary using only the explicit env.
func findAgyBinary(env []string) (string, error) {
	if p, err := toolenv.LookPath("agy", env); err == nil && p != "" {
		return p, nil
	}
	exe := "agy"
	if runtime.GOOS == "windows" {
		exe = "agy.exe"
	}
	home := envValue(env, "HOME")
	if home == "" && runtime.GOOS == "windows" {
		home = envValue(env, "USERPROFILE")
	}
	var candidates []string
	if home != "" {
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
	return "", errors.New("antigravity CLI (`agy`) not found on PATH; install via `curl -fsSL https://antigravity.google/cli/install.sh | bash` (or `brew install antigravity-cli`), then sign in with `agy acp --login`")
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, prefix); ok {
			return v
		}
	}
	return ""
}

func spawnAgyACP(ctx context.Context, cwd string, env []string, skipPermissions bool) (*acpProcess, error) {
	bin, err := findAgyBinary(env)
	if err != nil {
		return nil, err
	}
	args := []string{"acp"}
	if skipPermissions {
		args = append(args, "--dangerously-skip-permissions")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	proctree.Isolate(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("antigravity: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("antigravity: stdout pipe: %w", err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("antigravity: start agy acp: %w", err)
	}
	return &acpProcess{
		stdin:  stdin,
		stdout: stdout,
		close: func() error {
			_ = stdin.Close()
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				return err
			case <-time.After(1500 * time.Millisecond):
				if cmd.Process != nil {
					_ = proctree.Kill(cmd.Process.Pid)
				}
				return <-done
			}
		},
	}, nil
}
