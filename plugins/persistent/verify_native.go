//go:build !js && !wasm

package persistent

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/proctree"
)

// RunVerification executes the operator-configured verification command in a dedicated process tree,
// bounded by timeout and ctx cancellation.
func RunVerification(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult {
	checkedAt := time.Now().UnixMilli()
	if timeout <= 0 {
		timeout = DefaultVerifyTimeoutSecs * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(runCtx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(runCtx, "sh", "-c", command)
	}
	if cwd != "" {
		cmd.Dir = cwd
	}
	proctree.Isolate(cmd)

	var out cappedBuffer
	out.limit = verifyOutputLimitBytes
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	res := VerificationResult{
		CheckedAt: checkedAt,
		Output:    strings.TrimSpace(out.String()),
	}
	if err == nil {
		res.Passed = true
		res.ExitCode = 0
		return res
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
		res.ExitCode = -1
		res.Error = "verification timed out"
		return res
	}
	if ctx.Err() != nil {
		res.ExitCode = -1
		res.Error = "verification cancelled"
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res
	}
	res.ExitCode = -1
	res.Error = err.Error()
	return res
}

type cappedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
			b.truncated = true
		}
	} else {
		b.truncated = true
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	s := strings.ToValidUTF8(b.buf.String(), "")
	if b.truncated {
		return s + "\n[output truncated]"
	}
	return s
}
