//go:build !windows

package claudesessions

import (
	"os"
	"testing"
)

const systemSearchPath = "/usr/bin:/bin"

// writeFakeNPM writes an npm that records each attempt, lays down the SDK
// package under --prefix ($3), and fails its first run.
func writeFakeNPM(t *testing.T, path string) {
	t.Helper()
	script := `#!/bin/sh
if [ "$1" = view ]; then cat "$TRACE_DIR/latest"; exit; fi
for spec; do :; done
printf 'attempt\n' >> "$TRACE_DIR/attempts"
mkdir -p "$3/node_modules/@anthropic-ai/claude-agent-sdk"
printf 'fixture' > "$3/node_modules/@anthropic-ai/claude-agent-sdk/sdk.mjs"
printf '{"version":"%s"}' "${spec##*@}" > "$3/node_modules/@anthropic-ai/claude-agent-sdk/package.json"
if [ ! -f "$TRACE_DIR/retry" ]; then touch "$TRACE_DIR/retry"; exit 1; fi
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}
