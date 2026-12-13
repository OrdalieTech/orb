package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/mitosis/view"
	nativemitosis "github.com/OrdalieTech/orb/platforms/native/mitosis"
	"github.com/OrdalieTech/orb/platforms/native/selfupdate"
	transport "github.com/OrdalieTech/orb/platforms/native/tailcat"
)

// runApp serves the view every Orb app draws (mitosis/view) as JSON lines: intents on stdin,
// state, rows and replies on stdout. It runs over this machine's Mitosis, the CLI's own.
func runApp(ctx context.Context, args []string, streams cliStreams) int {
	flags := flag.NewFlagSet("orb app", flag.ContinueOnError)
	flags.SetOutput(streams.Stderr)
	profile := flags.String("profile", "personal", "Mitosis profile")
	name := flags.String("name", "this device", "what the app calls this machine")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if err := startMitosis(ctx, *profile, true); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	dir, err := nativemitosis.Dir(*profile)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	exe, err := os.Executable()
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	call, done := mitosisOwner(ctx, *profile)
	defer done()
	cwd, _ := cliWorkingDir(streams)
	tabs, names, hues, prefs := filepath.Join(dir, "app-tabs.json"), filepath.Join(dir, "app-names.json"), filepath.Join(dir, "app-hues.json"), filepath.Join(dir, "app-prefs.json")
	saved, _ := os.ReadFile(tabs)
	named, _ := os.ReadFile(names)
	hued, _ := os.ReadFile(hues)
	prefData, _ := os.ReadFile(prefs)
	out := json.NewEncoder(streams.Stdout)
	runFn := func(ctx context.Context, args ...string) (string, error) {
		if platformLocalRunner != nil && platformLocalRunner.RunCLI != nil {
			var combined syncBuffer
			if code := platformLocalRunner.RunCLI(ctx, cwd, false, args, strings.NewReader(""), &combined, &combined); code != 0 {
				return combined.String(), errors.New(combined.String())
			}
			return combined.String(), nil
		}
		out, err := exec.CommandContext(ctx, exe, args...).CombinedOutput()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = errors.New(string(out))
		}
		return string(out), err
	}
	writeFile := func(name string, data []byte) (string, error) {
		citesDir := filepath.Join(cwd, "cites")
		if err := os.MkdirAll(citesDir, 0o755); err != nil {
			return "", err
		}
		base := filepath.Base(name)
		if base == "" || base == "." || base == "/" {
			base = "attachment"
		}
		target := filepath.Join(citesDir, fmt.Sprintf("%d-%s", time.Now().UnixMilli(), base))
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return "", err
		}
		return target, nil
	}
	appCtx, appCancel := context.WithCancel(ctx)
	defer appCancel()
	app := view.New(appCtx, view.Options{
		Call:      call,
		Run:       runFn,
		ReadFile:  os.ReadFile,
		WriteFile: writeFile,
		FetchCode: transport.Fetch, // the short code `orb mitosis` prints, read through the relay
		Tabs:      saved,
		SaveTabs:  func(b []byte) { _ = os.WriteFile(tabs, b, 0o600) },
		Names:     named,
		SaveNames: func(b []byte) { _ = os.WriteFile(names, b, 0o600) },
		Hues:      hued,
		SaveHues:  func(b []byte) { _ = os.WriteFile(hues, b, 0o600) },
		Prefs:     prefData,
		SavePrefs: func(b []byte) { _ = os.WriteFile(prefs, b, 0o600) },
		Latest: func(ctx context.Context) string {
			tag, _ := selfupdate.LatestTag(ctx, version, http.DefaultClient, latestReleaseURL, 20*time.Second)
			return selfupdate.Plain(tag)
		},
		Name: *name,
		CWD:  cwd,
		Emit: func(m any) { _ = out.Encode(m) },
	})
	lines := bufio.NewScanner(streams.Stdin)
	lines.Buffer(make([]byte, 64<<10), protocol.MaxFrame+1024)
	for lines.Scan() {
		app.Do(lines.Bytes())
	}
	return 0
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
