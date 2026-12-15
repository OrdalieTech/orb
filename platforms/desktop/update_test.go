package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUpdateAcceptsMitosisStatus(t *testing.T) {
	o := testOrb(State{Self: self, Up: true}, Home{}, nil)
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] == "update" {
			return "updated to 0.34.7 · reconnecting", nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1080, 760)
	frames(tt, o)
	a.runUpdate()
	until(t, tt, o, "update complete", func() bool { return !a.upd.updating })
	if a.upd.err != "" || !a.upd.needsDownload || a.upd.status != "CLI: updated to 0.34.7 · reconnecting" {
		t.Fatalf("string reply: %q, error %q", a.upd.status, a.upd.err)
	}
}

func TestPickDesktopAsset(t *testing.T) {
	assets := []releaseAsset{
		{Name: "orb_0.31.1_darwin_arm64.tar.gz", URL: "https://example.com/cli.tar.gz"},
		{Name: "orb_0.31.1_darwin_arm64_desktop.zip", URL: "https://example.com/mac-arm64.zip"},
		{Name: "orb_0.31.1_darwin_amd64.dmg", URL: "https://example.com/mac-amd64.dmg"},
		{Name: "orb_0.31.1_linux_amd64_desktop.tar.gz", URL: "https://example.com/linux.tar.gz"},
	}
	got, ok := pickDesktopAsset(assets, "darwin", "arm64")
	if !ok || got.Name != "orb_0.31.1_darwin_arm64_desktop.zip" {
		t.Fatalf("darwin/arm64 = (%+v, %v), want desktop zip", got, ok)
	}
	got, ok = pickDesktopAsset(assets, "darwin", "amd64")
	if !ok || got.Name != "orb_0.31.1_darwin_amd64.dmg" {
		t.Fatalf("darwin/amd64 = (%+v, %v), want dmg", got, ok)
	}
	got, ok = pickDesktopAsset(assets, "linux", "amd64")
	if !ok || got.Name != "orb_0.31.1_linux_amd64_desktop.tar.gz" {
		t.Fatalf("linux/amd64 = (%+v, %v), want linux desktop tar.gz", got, ok)
	}
	if _, ok := pickDesktopAsset(assets[:1], "darwin", "arm64"); ok {
		t.Fatal("should not mistake CLI tarball for desktop asset")
	}
}

func TestAppBundlePath(t *testing.T) {
	if got := appBundlePath("/Applications/Orb.app/Contents/MacOS/orb-desktop"); got != "/Applications/Orb.app" {
		t.Fatalf("appBundlePath = %q, want /Applications/Orb.app", got)
	}
	if got := appBundlePath("/usr/local/bin/orb-desktop"); got != "" {
		t.Fatalf("non-bundle path = %q, want empty", got)
	}
}

func TestShouldRemindUpdateSnooze(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	if !shouldRemindUpdate("0.31.0", "0.31.1", desktopPrefs{}, now) {
		t.Fatal("should remind when newer version is out")
	}
	snoozed := desktopPrefs{DismissedVer: "0.31.1", DismissedUntil: now.Add(12 * time.Hour).Unix()}
	if shouldRemindUpdate("0.31.0", "0.31.1", snoozed, now) {
		t.Fatal("should suppress while snooze is active for same version")
	}
	if !shouldRemindUpdate("0.31.0", "0.31.2", snoozed, now) {
		t.Fatal("should immediately remind when an even newer version ships")
	}
	if !shouldRemindUpdate("0.31.0", "0.31.1", snoozed, now.Add(25*time.Hour)) {
		t.Fatal("should remind again once 24h snooze expires")
	}
}

func TestRunUpdateShowsReplyWithoutDownload(t *testing.T) {
	for _, reply := range []string{"already current", "a development build; update it by hand", "download failed"} {
		t.Run(reply, func(t *testing.T) {
			o := testOrb(State{Self: self, Up: true}, Home{Machines: []Machine{{ID: self, Self: true, Version: "0.34.7"}}}, nil)
			a := testApp(t, o)
			a.upd.latest = "0.34.8"
			fakeView(t, o, func(in map[string]any) (any, error) {
				if in["do"] == "update" {
					return reply, nil
				}
				return nil, nil
			})
			tt := ui.NewTester(a.view, 1080, 760)
			frames(tt, o)
			a.runUpdate()
			until(t, tt, o, "update complete", func() bool { return !a.upd.updating })
			if a.upd.needsDownload || a.upd.err != "" || a.upd.status != reply || a.notice != reply {
				t.Fatalf("download=%t error=%q status=%q notice=%q", a.upd.needsDownload, a.upd.err, a.upd.status, a.notice)
			}
		})
	}
}

func TestMacAppMenuHasCheckForUpdates(t *testing.T) {
	a := testApp(t, testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil))
	m := a.menu()
	if m == nil {
		t.Fatal("menu() returned nil")
	}
	item := m.ItemByID("check-updates")
	if item == nil {
		t.Fatal("macOS Orb app menu missing check-updates item")
	}
	if item.Label != "Check for Updates…" {
		t.Fatalf("check-updates label = %q, want Check for Updates…", item.Label)
	}
}
