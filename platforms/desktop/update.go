package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const githubLatestReleaseAPI = "https://api.github.com/repos/OrdalieTech/orb/releases/latest"
const githubReleasesURL = "https://github.com/OrdalieTech/orb/releases/latest"

type desktopPrefs struct {
	AutoUpdate bool `json:"auto_update"`
}

type updateState struct {
	prefs         desktopPrefs
	prefsLoaded   bool
	checking      bool
	updating      bool
	latest        string
	releaseURL    string
	status        string
	err           string
	dismissedPill bool
	autoStarted   bool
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

func (a *app) checkForUpdates() {
	if a.upd.checking {
		return
	}
	a.upd.checking = true
	a.upd.err = ""
	a.upd.status = "Checking for updates…"
	go func() {
		client := &http.Client{Timeout: 8 * time.Second}
		req, err := http.NewRequest("GET", githubLatestReleaseAPI, nil)
		if err != nil {
			a.o.win.Update(func() {
				a.upd.checking = false
				a.upd.err = err.Error()
				a.upd.status = ""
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
				a.upd.status = ""
			})
			return
		}
		defer resp.Body.Close()
		var rel struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
			a.o.win.Update(func() {
				a.upd.checking = false
				a.upd.err = err.Error()
				a.upd.status = ""
			})
			return
		}
		ver := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
		a.o.win.Update(func() {
			a.upd.checking = false
			if ver != "" {
				a.upd.latest = ver
			}
			a.upd.releaseURL = rel.HTMLURL
			if a.updateAvailable() {
				a.upd.status = "Orb " + a.latestKnownVersion() + " is available"
			} else if ver != "" {
				a.upd.status = "Up to date (" + ver + ")"
			} else {
				a.upd.status = "Checked"
			}
		})
	}()
}

func (a *app) runUpdate() {
	if a.upd.updating {
		return
	}
	a.upd.updating = true
	a.upd.err = ""
	a.upd.status = "Updating Orb CLI and restarting Mitosis…"
	then(a.o, func(_ struct{}, err error) {
		if err != nil {
			a.upd.updating = false
			a.upd.err = err.Error()
			a.upd.status = ""
			a.say("Update failed: " + err.Error())
			return
		}
		a.upd.status = "Orb CLI updated"
		// If running from a source checkout with build.sh, rebuild desktop; otherwise open release URL if needed.
		if exe, err := os.Executable(); err == nil {
			buildSh := filepath.Join(filepath.Dir(exe), "build.sh")
			if _, stErr := os.Stat(buildSh); stErr == nil {
				a.upd.status = "Rebuilding desktop app…"
				go func() {
					cmd := exec.Command("sh", buildSh)
					cmd.Dir = filepath.Dir(buildSh)
					out, err := cmd.CombinedOutput()
					a.o.win.Update(func() {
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
		a.upd.status = "Orb CLI updated · Mitosis restarted"
		a.say("Orb updated")
	}, "update", "machine", a.o.state.Self)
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
