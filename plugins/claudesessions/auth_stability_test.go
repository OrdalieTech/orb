package claudesessions

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
)

// TestAuthStatusExtractsJSONAndAmbientPreservesLoginOnTransientError verifies:
//   - authStatus extracts JSON cleanly even if the Claude CLI prints a warning/notice prefix.
//   - ambientStatus NEVER wipes a previously confirmed LoggedIn=true state on transient CLI errors.
//   - AccountHealthy rejects missing or signed-out directories and preserves confirmed logins on transient errors.
func TestAuthStatusExtractsJSONAndAmbientPreservesLoginOnTransientError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script mock")
	}
	dir := t.TempDir()
	modeFile := filepath.Join(dir, "mode")
	binDir := filepath.Join(dir, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeBin := filepath.Join(binDir, "claude")
	script := `#!/bin/sh
mode=$(cat "` + modeFile + `" 2>/dev/null || echo "ok")
if [ "$mode" = "noisy" ]; then
  echo "Warning: update available"
  echo '{"loggedIn":true,"email":"u@example.com","subscriptionType":"max"}'
  exit 0
fi
if [ "$mode" = "fail" ]; then
  echo "transient keychain lock" >&2
  exit 1
fi
if [ "$mode" = "out" ]; then
  echo '{"loggedIn":false}'
  exit 1
fi
echo '{"loggedIn":true,"email":"u@example.com","subscriptionType":"max"}'
`
	if err := os.WriteFile(claudeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. executable() finds ~/.local/bin/claude even with minimal systemd/LaunchAgent PATH!
	minEnv := []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
	resolved, err := executable("claude", minEnv)
	if err != nil || resolved != claudeBin {
		t.Fatalf("executable(claude) with minimal PATH = %q, %v; want %q", resolved, err, claudeBin)
	}

	// 2. authStatus extracts JSON despite leading warning notice.
	_ = os.WriteFile(modeFile, []byte("noisy"), 0o644)
	st, err := authStatus(t.Context(), claudeBin, minEnv)
	if err != nil || !st.LoggedIn || st.Email != "u@example.com" {
		t.Fatalf("authStatus(noisy) = %+v, %v", st, err)
	}

	// 3. ambientStatus preserves confirmed LoggedIn=true across transient CLI failure,
	//    and only flips to false on a clean JSON {"loggedIn":false}.
	settings, err := config.NewSettingsManager(dir, config.WithAgentDir(filepath.Join(dir, "agent")))
	if err != nil {
		t.Fatal(err)
	}
	ambient.Lock()
	ambient.status = claudeStatus{}
	ambient.checked = time.Time{}
	ambient.pending = nil
	ambient.Unlock()

	p := newProvider(settings, filepath.Join(dir, "agent"), minEnv)
	if got := p.ambientStatus(t.Context()); !got.LoggedIn {
		t.Fatalf("initial ambientStatus = %+v, want LoggedIn=true", got)
	}
	// Force recheck during a transient failure -> MUST preserve LoggedIn=true!
	_ = os.WriteFile(modeFile, []byte("fail"), 0o644)
	ambient.Lock()
	ambient.checked = time.Now().Add(-time.Minute)
	ambient.Unlock()
	_ = p.ambientStatus(t.Context())
	time.Sleep(150 * time.Millisecond)
	if got := p.ambientStatus(t.Context()); !got.LoggedIn {
		t.Fatalf("transient CLI failure wiped ambientStatus: %+v", got)
	}
	// Clean JSON {"loggedIn":false} DOES flip to false!
	_ = os.WriteFile(modeFile, []byte("out"), 0o644)
	ambient.Lock()
	ambient.checked = time.Now().Add(-time.Minute)
	ambient.Unlock()
	_ = p.ambientStatus(t.Context())
	time.Sleep(150 * time.Millisecond)
	if got := p.ambientStatus(t.Context()); got.LoggedIn {
		t.Fatalf("clean loggedIn=false did not flip ambientStatus: %+v", got)
	}

	// 4. AccountHealthy: missing dir -> false; signed-out dir -> false; signed-in dir -> true!
	if healthy, known := AccountHealthy(t.Context(), settings, minEnv, filepath.Join(dir, "nonexistent")); healthy || !known {
		t.Fatal("a missing directory is not known to be signed out")
	}
	accDir := filepath.Join(dir, "acc1")
	_ = os.MkdirAll(accDir, 0o700)
	if healthy, known := AccountHealthy(t.Context(), settings, minEnv, accDir); healthy || !known {
		t.Fatal("a signed-out directory is not known to be signed out")
	}
	dirCache.Lock()
	delete(dirCache.entries, accDir)
	dirCache.Unlock()
	_ = os.WriteFile(modeFile, []byte("fail"), 0o644)
	if healthy, known := AccountHealthy(t.Context(), settings, minEnv, accDir); healthy || known {
		t.Fatal("a CLI that failed to answer says the account is signed out")
	}
	dirCache.Lock()
	delete(dirCache.entries, accDir)
	dirCache.Unlock()
	_ = os.WriteFile(modeFile, []byte("ok"), 0o644)
	if healthy, _ := AccountHealthy(t.Context(), settings, minEnv, accDir); !healthy {
		t.Fatal("AccountHealthy returned false for signed-in directory")
	}
}
