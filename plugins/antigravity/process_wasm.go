//go:build js || wasip1

package antigravity

import (
	"context"
	"errors"
)

var errWASMUnsupported = errors.New("antigravity requires a native machine running `agy` (connect to a paired macOS/Linux/Windows peer over Mitosis, or use a Gemini API key in standalone browser/WASM)")

func findAgyBinary([]string) (string, error) { return "", errWASMUnsupported }

func spawnAgyACP(string, []string) (*acpProcess, error) { return nil, errWASMUnsupported }

func runAgy(context.Context, []string, ...string) (string, string, error) {
	return "", "", errWASMUnsupported
}

func runSignIn(context.Context, []string, func(string), <-chan string) error {
	return errWASMUnsupported
}
