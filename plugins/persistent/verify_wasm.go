//go:build js || wasm

package persistent

import (
	"context"
	"time"
)

// RunVerification reports that shell verification gates are unavailable under WASM.
func RunVerification(_ context.Context, _, _ string, _ time.Duration) VerificationResult {
	return VerificationResult{
		Passed:    false,
		ExitCode:  -1,
		CheckedAt: time.Now().UnixMilli(),
		Error:     "verification commands are unavailable in this runtime",
	}
}
