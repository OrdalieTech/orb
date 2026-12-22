//go:build !js && !wasm

package persistent

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/proctree"
	"github.com/OrdalieTech/orb/internal/toolenv"
)

// RunVerification executes the operator-configured verification command in an isolated process tree
// with the tool env allowlist, bounded output, and full descendant cleanup on timeout or cancel.
func RunVerification(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult {
	checkedAt := time.Now().UnixMilli()
	if timeout <= 0 {
		timeout = DefaultVerifyTimeoutSecs * time.Second
	}
	if cwd == "" {
		cwd = "."
	}
	timeoutSecs := timeout.Seconds()
	var out cappedBuffer
	out.limit = verifyOutputLimitBytes

	code, err := proctree.Run(ctx, proctree.Command{
		Script:  command,
		Dir:     cwd,
		Env:     toolenv.Environ(),
		Timeout: &timeoutSecs,
		Shell:   func() (proctree.Shell, error) { return proctree.FindShell("", os.Getenv) },
		OnData: func(_ bool, chunk []byte) error {
			_, _ = out.Write(chunk)
			return nil
		},
	})
	res := VerificationResult{
		CheckedAt: checkedAt,
		Output:    strings.TrimSpace(out.String()),
	}
	if err == nil {
		res.ExitCode = code
		res.Passed = code == 0
		return res
	}
	res.ExitCode = -1
	var pErr *proctree.Error
	if errors.As(err, &pErr) {
		switch pErr.Kind {
		case proctree.Timeout:
			res.TimedOut = true
			res.Error = "verification timed out"
			return res
		case proctree.Aborted:
			res.Error = "verification cancelled"
			return res
		}
	}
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
