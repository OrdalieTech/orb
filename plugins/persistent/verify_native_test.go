//go:build !js && !wasm

package persistent

import (
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/engine"
)

func localBash(cwd string) (engine.AgentTool, error) { return tools.NewBashTool(cwd, nil), nil }

func TestVerificationKeepsSecretsOut(t *testing.T) {
	t.Setenv("ORB_TOOL_ENV", "PATH")
	t.Setenv("PERSISTENT_TEST_SECRET", "top-secret-value")
	got := runVerification(t.Context(), localBash, `printf "secret=%s" "$PERSISTENT_TEST_SECRET"`, t.TempDir(), 5*time.Second)
	if !got.Passed || got.Output != "secret=" {
		t.Fatalf("%+v", got)
	}
}

func TestVerificationTimesOutWithItsChildren(t *testing.T) {
	began := time.Now()
	got := runVerification(t.Context(), localBash, `sleep 2 & wait`, t.TempDir(), 120*time.Millisecond)
	if got.Passed || !strings.Contains(got.Output, "timed out") || time.Since(began) > 1200*time.Millisecond {
		t.Fatalf("after %s: %+v", time.Since(began), got)
	}
}
