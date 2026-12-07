//go:build js || wasip1

package antigravity

import (
	"context"
	"errors"
	"io"
)

type acpProcess struct {
	stdin  io.WriteCloser
	stdout io.ReadCloser
	close  func() error
}

type processSpawner func(ctx context.Context, cwd string, env []string, skipPermissions bool) (*acpProcess, error)

var errWASMUnsupported = errors.New("antigravity requires a native machine running `agy` (connect to a paired macOS/Linux/Windows peer over Mitosis, or use a Gemini API key in standalone browser/WASM)")

func findAgyBinary([]string) (string, error) {
	return "", errWASMUnsupported
}

func spawnAgyACP(context.Context, string, []string, bool) (*acpProcess, error) {
	return nil, errWASMUnsupported
}
