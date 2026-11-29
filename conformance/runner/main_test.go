package runner_test

import (
	"os"
	"testing"
)

// TestMain keeps the user-level skill homes of whoever runs the tests (Claude Code sets
// CLAUDE_CONFIG_DIR, for one) out of the resource loaders the fixtures compare against upstream.
func TestMain(m *testing.M) {
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "OPENCODE_CONFIG_DIR", "GEMINI_CLI_HOME", "COPILOT_HOME", "COPILOT_SKILLS_DIRS"} {
		_ = os.Unsetenv(name)
	}
	os.Exit(m.Run())
}
