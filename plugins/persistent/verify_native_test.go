//go:build !js && !wasm

package persistent

import (
	"strings"
	"testing"
	"time"
)

func TestRunVerificationRespectsToolEnvAllowlist(t *testing.T) {
	t.Setenv("ORB_TOOL_ENV", "PATH")
	t.Setenv("PERSISTENT_TEST_SECRET", "top-secret-value")

	res := RunVerification(t.Context(), `printf "secret=%s" "$PERSISTENT_TEST_SECRET"`, t.TempDir(), 5*time.Second)
	if !res.Passed {
		t.Fatalf("verify failed: %+v", res)
	}
	if strings.Contains(res.Output, "top-secret-value") {
		t.Fatalf("excluded secret leaked into verification output: %q", res.Output)
	}
}

func TestRunVerificationKillsDescendantsOnTimeout(t *testing.T) {
	start := time.Now()
	res := RunVerification(t.Context(), `sleep 2 & wait`, t.TempDir(), 120*time.Millisecond)
	elapsed := time.Since(start)
	if res.Passed || !res.TimedOut {
		t.Fatalf("expected timeout result, got %+v", res)
	}
	if elapsed > 1200*time.Millisecond {
		t.Fatalf("verification blocked waiting on descendant after timeout: elapsed=%v", elapsed)
	}
}
