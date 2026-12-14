package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	githubLatestReleaseAPI = "https://api.github.com/repos/OrdalieTech/orb/releases/latest"
	githubReleasesURL      = "https://github.com/OrdalieTech/orb/releases/latest"
	updatePollInterval     = 30 * time.Minute
	updateFocusCooldown    = 15 * time.Minute
	updateDismissSnooze    = 24 * time.Hour
)

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type desktopPrefs struct {
	AutoUpdate     bool   `json:"auto_update"`
	DismissedVer   string `json:"dismissed_ver,omitempty"`
	DismissedUntil int64  `json:"dismissed_until,omitempty"`
}

type updateState struct {
	prefs         desktopPrefs
	prefsLoaded   bool
	checking      bool
	updating      bool
	latest        string
	releaseURL    string
	assets        []releaseAsset
	status        string
	err           string
	lastChecked   time.Time
	autoStarted   bool
	needsDownload bool
	pollerStarted bool
}

func prefsFile() string {
	tf := tilesFile()
	if tf == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(tf), "desktop-prefs.json")
}

func loadDesktopPrefs(path string) desktopPrefs {
	var p desktopPrefs
	if path == "" {
		return p
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func saveDesktopPrefs(path string, p desktopPrefs) error {
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (a *app) ensurePrefs() {
	if a.upd.prefsLoaded {
		return
	}
	a.upd.prefsLoaded = true
	a.upd.prefs = loadDesktopPrefs(prefsFile())
}

func (a *app) setAutoUpdate(on bool) {
	a.ensurePrefs()
	a.upd.prefs.AutoUpdate = on
	_ = saveDesktopPrefs(prefsFile(), a.upd.prefs)
}

func (a *app) dismissUpdateReminder() {
	a.ensurePrefs()
	a.upd.prefs.DismissedVer = a.latestKnownVersion()
	a.upd.prefs.DismissedUntil = time.Now().Add(updateDismissSnooze).Unix()
	_ = saveDesktopPrefs(prefsFile(), a.upd.prefs)
}

func shouldRemindUpdate(current, latest string, prefs desktopPrefs, now time.Time) bool {
	if current == "" || latest == "" || !newer(latest, current) {
		return false
	}
	if prefs.DismissedVer == latest && prefs.DismissedUntil > now.Unix() {
		return false
	}
	return true
}

func (a *app) shouldRemindUpdate() bool {
	a.ensurePrefs()
	return shouldRemindUpdate(a.currentOrbVersion(), a.latestKnownVersion(), a.upd.prefs, time.Now())
}

func (a *app) currentOrbVersion() string {
	for _, m := range a.o.home.Machines {
		if m.Self && m.Version != "" {
			return m.Version
		}
	}
	return ""
}

func (a *app) latestKnownVersion() string {
	if a.upd.latest != "" && (a.o.state.Latest == "" || newer(a.upd.latest, a.o.state.Latest)) {
		return a.upd.latest
	}
	return a.o.state.Latest
}

func (a *app) updateAvailable() bool {
	cur := a.currentOrbVersion()
	lat := a.latestKnownVersion()
	return cur != "" && lat != "" && newer(lat, cur)
}

func (a *app) syncUpdateMenuItem() {
	if a.menuCheckUpdates == nil {
		return
	}
	if a.updateAvailable() {
		v := a.latestKnownVersion()
		a.menuCheckUpdates.SetLabel("Update to Orb " + v + "…")
		a.menuCheckUpdates.SetBadge(v)
	} else {
		a.menuCheckUpdates.SetLabel("Check for Updates…")
		a.menuCheckUpdates.SetBadge("")
	}
}

func (a *app) startUpdatePolling() {
	if a.upd.pollerStarted {
		return
	}
	a.upd.pollerStarted = true
	a.checkForUpdates(false)
	go func() {
		tk := time.NewTicker(updatePollInterval)
		defer tk.Stop()
		for range tk.C {
			if a.o == nil || a.o.win == nil {
				return
			}
			a.o.win.Update(func() { a.checkForUpdates(false) })
		}
	}()
}

func (a *app) checkForUpdatesIfStale() {
	if a.upd.checking {
		return
	}
	if a.latestKnownVersion() == "" || time.Since(a.upd.lastChecked) >= updateFocusCooldown {
		a.checkForUpdates(false)
	}
}

func (a *app) checkForUpdatesInteractive() {
	// Clear snooze so an explicit check always surfaces an available update cleanly.
	a.ensurePrefs()
	a.upd.prefs.DismissedUntil = 0
	a.checkForUpdates(true)
}

func (a *app) checkForUpdates(interactive ...bool) {
	showFeedback := len(interactive) > 0 && interactive[0]
	if a.upd.checking {
		return
	}
	a.upd.checking = true
	a.upd.err = ""
	a.upd.lastChecked = time.Now()
	if showFeedback {
		a.upd.status = "Checking for updates…"
		a.say("Checking for updates…")
	}
	if a.o != nil && a.o.state.Up {
		a.o.send("version.check")
	}
	go func() {
		client := &http.Client{Timeout: 10 * time.Second}
		req, err := http.NewRequest("GET", githubLatestReleaseAPI, nil)
		if err != nil {
			a.o.win.Update(func() {
				a.upd.checking = false
				a.upd.err = err.Error()
				if showFeedback {
					a.say("Update check failed: " + err.Error())
				}
				a.bumpData()
			})
			return
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "orb-desktop")
		resp, err := client.Do(req)
		if err != nil {
			a.o.win.Update(func() {
				a.upd.checking = false
				a.upd.err = err.Error()
				if showFeedback {
					a.say("Update check failed: " + err.Error())
				}
				a.bumpData()
			})
			return
		}
		defer resp.Body.Close()
		var rel struct {
			TagName string         `json:"tag_name"`
			HTMLURL string         `json:"html_url"`
			Assets  []releaseAsset `json:"assets"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
			a.o.win.Update(func() {
				a.upd.checking = false
				a.upd.err = err.Error()
				if showFeedback {
					a.say("Update check failed: " + err.Error())
				}
				a.bumpData()
			})
			return
		}
		ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
		a.o.win.Update(func() {
			defer a.bumpData()
			a.upd.checking = false
			if ver != "" {
				a.upd.latest = ver
			}
			if rel.HTMLURL != "" {
				a.upd.releaseURL = rel.HTMLURL
			}
			a.upd.assets = rel.Assets
			a.syncUpdateMenuItem()
			if a.updateAvailable() {
				a.upd.status = "Orb " + a.latestKnownVersion() + " is available"
				if showFeedback {
					a.say("Orb " + a.latestKnownVersion() + " is available")
				}
			} else if ver != "" {
				a.upd.status = "Up to date (" + ver + ")"
				if showFeedback {
					a.say("Orb is up to date (" + ver + ")")
				}
			} else {
				a.upd.status = "Checked"
			}
		})
	}()
}

// pickDesktopAsset selects a matching desktop bundle asset from a GitHub release.
func pickDesktopAsset(assets []releaseAsset, goos, goarch string) (releaseAsset, bool) {
	archAliases := []string{goarch}
	if goarch == "arm64" {
		archAliases = append(archAliases, "aarch64")
	}
	if goarch == "amd64" {
		archAliases = append(archAliases, "x86_64")
	}
	var exts []string
	switch goos {
	case "darwin":
		exts = []string{".app.zip", ".zip", ".dmg"}
	case "linux":
		exts = []string{"desktop.tar.gz", ".appimage"}
	case "windows":
		exts = []string{"desktop.zip", ".exe"}
	}
	for _, ext := range exts {
		for _, a := range assets {
			low := strings.ToLower(a.Name)
			if !strings.HasSuffix(low, ext) {
				continue
			}
			if goos == "darwin" && !strings.Contains(low, "desktop") && !strings.Contains(low, "macos") && !strings.HasSuffix(low, ".dmg") && !strings.HasSuffix(low, ".app.zip") {
				continue
			}
			if !strings.Contains(low, goos) && !(goos == "darwin" && (strings.Contains(low, "macos") || strings.HasSuffix(low, ".dmg"))) {
				continue
			}
			for _, arch := range archAliases {
				if strings.Contains(low, arch) || strings.Contains(low, "universal") {
					return a, true
				}
			}
		}
	}
	return releaseAsset{}, false
}

// appBundlePath returns the enclosing *.app bundle path when exe is inside a macOS app bundle.
func appBundlePath(exe string) string {
	clean := filepath.Clean(exe)
	const marker = ".app/Contents/MacOS/"
	if idx := strings.Index(clean, marker); idx > 0 {
		return clean[:idx+len(".app")]
	}
	return ""
}

func (a *app) runUpdate() {
	if a.upd.updating {
		return
	}
	targetVer := a.latestKnownVersion()
	a.upd.updating = true
	a.upd.err = ""
	a.upd.needsDownload = false
	a.upd.status = "Updating Orb CLI and restarting Mitosis…"
	then(a.o, func(result string, err error) {
		if err != nil {
			a.upd.updating = false
			a.upd.err = err.Error()
			a.upd.status = ""
			a.say("Update failed: " + err.Error())
			return
		}
		if !strings.HasPrefix(result, "updated to ") {
			a.upd.updating = false
			a.upd.status = result
			return
		}
		a.upd.status = "Orb CLI updated"
		asset, hasAsset := pickDesktopAsset(a.upd.assets, runtime.GOOS, runtime.GOARCH)
		exe, exeErr := os.Executable()
		if hasAsset && exeErr == nil && runtime.GOOS == "darwin" {
			if bundle := appBundlePath(exe); bundle != "" {
				a.upd.status = "Downloading Orb " + targetVer + "…"
				go a.installMacDesktopAsset(asset, bundle, targetVer)
				return
			}
		}
		// Local checkout build fallback when running from a source build directory.
		if exeErr == nil && targetVer != "" {
			buildSh := filepath.Join(filepath.Dir(exe), "build.sh")
			if _, stErr := os.Stat(buildSh); stErr == nil {
				a.upd.status = "Rebuilding desktop app…"
				go func() {
					cmd := exec.Command("sh", buildSh, targetVer)
					cmd.Dir = filepath.Dir(buildSh)
					out, err := cmd.CombinedOutput()
					a.o.win.Update(func() {
						defer a.bumpData()
						a.upd.updating = false
						if err != nil {
							a.upd.err = fmt.Sprintf("build.sh failed: %s", strings.TrimSpace(string(out)))
							return
						}
						a.upd.status = "Updated · restart app to use new desktop build"
						a.say("Orb updated")
					})
				}()
				return
			}
		}
		a.upd.updating = false
		if !hasAsset {
			a.upd.needsDownload = true
			a.upd.status = "CLI & Mitosis updated · open release for desktop app"
			a.say("CLI & Mitosis updated")
			return
		}
		a.upd.status = "Orb updated · Mitosis restarted"
		a.say("Orb updated")
	}, "update", "machine", a.o.state.Self)
}

func (a *app) installMacDesktopAsset(asset releaseAsset, bundle, targetVer string) {
	fail := func(msg string) {
		a.o.win.Update(func() {
			defer a.bumpData()
			a.upd.updating = false
			a.upd.needsDownload = true
			a.upd.err = msg
			a.upd.status = "CLI updated · desktop swap failed"
			a.say("Desktop update failed: " + msg)
		})
	}
	tmp, err := os.MkdirTemp("", "orb-desktop-update-*")
	if err != nil {
		fail(err.Error())
		return
	}
	defer os.RemoveAll(tmp)

	archivePath := filepath.Join(tmp, asset.Name)
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Get(asset.URL)
	if err != nil {
		fail(err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(fmt.Sprintf("HTTP %d downloading %s", resp.StatusCode, asset.Name))
		return
	}
	f, err := os.Create(archivePath)
	if err != nil {
		fail(err.Error())
		return
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		_ = f.Close()
		fail(err.Error())
		return
	}
	_ = f.Close()
	gotHash := hex.EncodeToString(h.Sum(nil))
	if wantHash := a.fetchExpectedSHA256(client, asset.Name); wantHash != "" && !strings.EqualFold(gotHash, wantHash) {
		fail("checksum mismatch for " + asset.Name)
		return
	}

	extractDir := filepath.Join(tmp, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		fail(err.Error())
		return
	}
	var newApp string
	low := strings.ToLower(asset.Name)
	switch {
	case strings.HasSuffix(low, ".zip"):
		if out, err := exec.Command("ditto", "-xk", archivePath, extractDir).CombinedOutput(); err != nil {
			fail(fmt.Sprintf("unzip failed: %s", strings.TrimSpace(string(out))))
			return
		}
		newApp = findAppBundle(extractDir)
	case strings.HasSuffix(low, ".dmg"):
		mountDir := filepath.Join(tmp, "mnt")
		_ = os.MkdirAll(mountDir, 0o755)
		if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mountDir, archivePath).CombinedOutput(); err != nil {
			fail(fmt.Sprintf("dmg mount failed: %s", strings.TrimSpace(string(out))))
			return
		}
		defer func() { _ = exec.Command("hdiutil", "detach", mountDir, "-quiet").Run() }()
		mountedApp := findAppBundle(mountDir)
		if mountedApp != "" {
			staged := filepath.Join(extractDir, filepath.Base(bundle))
			if out, err := exec.Command("ditto", mountedApp, staged).CombinedOutput(); err != nil {
				fail(fmt.Sprintf("copy from dmg failed: %s", strings.TrimSpace(string(out))))
				return
			}
			newApp = staged
		}
	}
	if newApp == "" {
		fail("archive did not contain Orb.app")
		return
	}

	// Atomically swap the running .app bundle and relaunch.
	backup := bundle + ".old"
	_ = os.RemoveAll(backup)
	if err := os.Rename(bundle, backup); err != nil {
		fail("cannot replace " + bundle + ": " + err.Error())
		return
	}
	if err := os.Rename(newApp, bundle); err != nil {
		_ = os.Rename(backup, bundle)
		fail("cannot move new app into place: " + err.Error())
		return
	}
	_ = os.RemoveAll(backup)

	a.o.win.Update(func() {
		defer a.bumpData()
		a.upd.updating = false
		a.upd.status = "Updated to Orb " + targetVer + " · restarting…"
		a.say("Restarting into Orb " + targetVer + "…")
	})
	_ = exec.Command("open", "-n", bundle).Start()
	time.AfterFunc(400*time.Millisecond, func() { mygo.App.Quit() })
}

func (a *app) fetchExpectedSHA256(client *http.Client, assetName string) string {
	for _, x := range a.upd.assets {
		if x.Name == assetName+".sha256" || x.Name == "checksums.txt" {
			resp, err := client.Get(x.URL)
			if err != nil {
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			_ = resp.Body.Close()
			for _, line := range strings.Split(string(body), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 1 && x.Name == assetName+".sha256" && len(fields[0]) == 64 {
					return fields[0]
				}
				if len(fields) >= 2 && (fields[1] == assetName || strings.TrimPrefix(fields[1], "*") == assetName) {
					return fields[0]
				}
			}
		}
	}
	return ""
}

func openURL(u string) { _ = mygo.Shell.OpenExternal(u) }

func findAppBundle(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

func (a *app) maybeAutoUpdate() {
	a.ensurePrefs()
	if !a.upd.prefs.AutoUpdate || a.upd.autoStarted || a.upd.updating || !a.o.state.Up {
		return
	}
	if !a.updateAvailable() {
		return
	}
	// Only auto-update when no conversation is actively busy.
	for _, t := range a.o.state.Tabs {
		if t.Busy {
			return
		}
	}
	a.upd.autoStarted = true
	a.runUpdate()
}
