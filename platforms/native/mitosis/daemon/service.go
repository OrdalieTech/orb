package daemon

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/platforms/native"
	nativemitosis "github.com/OrdalieTech/orb/platforms/native/mitosis"
)

// A machine's Mitosis should outlive the session that started it and the machine's reboots:
// `orb mitosis service install` runs it as a systemd user service on Linux and a launchd agent on
// macOS, both restarting it when it crashes. Elsewhere Orb starts the Mitosis whenever it needs it.

// Supervised reports whether this platform can run the Mitosis as a service.
func Supervised() bool { return runtime.GOOS == "linux" || runtime.GOOS == "darwin" }

func UnitName(profile string) string {
	if profile == "personal" {
		return "orb-mitosis.service"
	}
	return "orb-mitosis-" + profile + ".service"
}

func label(profile string) string {
	return "tech.ordalie." + strings.TrimSuffix(UnitName(profile), ".service")
}

// unitEnv is the environment a unit keeps: PATH, and the directories this Orb runs on.
var unitEnv = []string{"PATH", "ORB_MITOSIS_HOME", "ORB_STATE_HOME", "ORB_AGENT_DIR"}

// unit restarts a crashed Mitosis, however often, but not a deliberately stopped one (`orb
// mitosis stop` exits cleanly). It carries PATH so the Orbs it starts for peers find the owner's
// tools.
func unit(exe, profile string, args []string, env map[string]string) string {
	command := systemdQuote(exe, true)
	for _, arg := range args {
		command += " " + systemdQuote(arg, true)
	}
	lines := []string{"[Unit]", "Description=Orb Mitosis (" + profile + ")", "Wants=network-online.target", "After=network-online.target", "StartLimitIntervalSec=0", "",
		"[Service]", "ExecStart=" + command, "Restart=on-failure", "RestartSec=2"}
	for _, k := range unitEnv {
		if v := env[k]; v != "" {
			lines = append(lines, "Environment="+systemdQuote(k+"="+v, false))
		}
	}
	return strings.Join(append(lines, "", "[Install]", "WantedBy=default.target", ""), "\n")
}

// plist is unit's launchd agent: it starts at login and restarts a Mitosis that did not exit
// cleanly, logging where `orb mitosis start` does.
func plist(exe, profile string, args []string, env map[string]string, log string) string {
	s := func(v string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(v))
		return "<string>" + b.String() + "</string>"
	}
	out := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key>` + s(label(profile)) + `
<key>ProgramArguments</key><array>` + s(exe)
	for _, arg := range args {
		out += s(arg)
	}
	out += `</array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>StandardOutPath</key>` + s(log) + `
<key>StandardErrorPath</key>` + s(log) + `
<key>EnvironmentVariables</key><dict>`
	for _, k := range unitEnv {
		if v := env[k]; v != "" {
			out += "<key>" + k + "</key>" + s(v)
		}
	}
	return out + "</dict>\n</dict></plist>\n"
}

// systemdQuote quotes a value for a unit file: systemd reads % as a specifier everywhere, and $
// as a variable in commands, so both are doubled to stay literal.
func systemdQuote(s string, command bool) string {
	s = strings.ReplaceAll(strconv.Quote(s), "%", "%%")
	if command {
		s = strings.ReplaceAll(s, "$", "$$")
	}
	return s
}

func servicePath(profile string) (string, error) {
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		return filepath.Join(home, "Library", "LaunchAgents", label(profile)+".plist"), err
	}
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "systemd", "user", UnitName(profile)), err
}

// Installed reports whether this profile's Mitosis already runs as a service.
func Installed(profile string) bool {
	path, err := servicePath(profile)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func run(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

// systemctl reaches the user manager through XDG_RUNTIME_DIR, which a non-login shell (sudo -u,
// some SSH setups) leaves unset; the manager's directory is fixed per user.
func systemctl(ctx context.Context, args ...string) error {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		_ = os.Setenv("XDG_RUNTIME_DIR", "/run/user/"+strconv.Itoa(os.Getuid()))
	}
	return run(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

// StartService starts the installed service.
func StartService(ctx context.Context, profile string) error {
	if runtime.GOOS == "darwin" {
		return run(ctx, "launchctl", "kickstart", domain()+"/"+label(profile))
	}
	return systemctl(ctx, "start", UnitName(profile))
}

// Install writes and starts the service. The returned note says what is left for the
// owner, if anything (lingering, which may need sudo).
func Install(ctx context.Context, state *native.State, profile string) (string, error) {
	if !Supervised() {
		return "", errors.New("the Mitosis service is for Linux and macOS; elsewhere Orb starts Mitosis when it needs it")
	}
	// The service manager must answer before anything changes: a Mitosis started by hand keeps
	// running when there is none (a container without a user bus).
	probe := func() error { return systemctl(ctx, "daemon-reload") }
	if runtime.GOOS == "darwin" {
		probe = func() error { return run(ctx, "launchctl", "print", domain()) }
	}
	if err := probe(); err != nil {
		return "", fmt.Errorf("no service manager for this user (%w); run orb mitosis start after each reboot", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	path, err := servicePath(profile)
	if err != nil {
		return "", err
	}
	dir, err := nativemitosis.Dir(profile)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	env := map[string]string{}
	for _, k := range unitEnv {
		env[k] = os.Getenv(k)
	}
	text := unit(exe, profile, runArgs(state, profile), env)
	if runtime.GOOS == "darwin" {
		text = plist(exe, profile, runArgs(state, profile), env, filepath.Join(dir, "service.log"))
	}
	if err = os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "", err
	}
	// A Mitosis started by hand holds the socket; it hands over to the service.
	if c, err := Admin(ctx, state, profile); err == nil {
		if c.Call(ctx, "stop", struct{}{}, nil) == nil {
			_ = WaitStopped(ctx, c)
		}
		_ = c.Close()
	}
	// The service is an explicit start: a stop marker from before no longer applies.
	_ = state.Write(ctx, filepath.Join(dir, "stopped"), nil)
	if runtime.GOOS == "darwin" {
		_ = run(ctx, "launchctl", "bootout", domain()+"/"+label(profile))
		err = run(ctx, "launchctl", "bootstrap", domain(), path)
	} else if err = systemctl(ctx, "daemon-reload"); err == nil {
		err = systemctl(ctx, "enable", "--now", UnitName(profile))
	}
	if err != nil {
		return "", err
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if c, err := Admin(ctx, state, profile); err == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(deadline) {
			if runtime.GOOS == "darwin" {
				return "", errors.New("the service did not start; see " + filepath.Join(dir, "service.log"))
			}
			return "", errors.New("the service did not start; see: journalctl --user -u " + UnitName(profile))
		}
	}
	if runtime.GOOS == "darwin" {
		return "", nil
	}
	// Without lingering, systemd stops user services when the owner's last session ends.
	u, err := user.Current()
	if err != nil {
		return "", nil
	}
	if out, _ := exec.CommandContext(ctx, "loginctl", "show-user", u.Username, "-p", "Linger", "--value").Output(); strings.TrimSpace(string(out)) == "yes" {
		return "", nil
	}
	if exec.CommandContext(ctx, "loginctl", "enable-linger", u.Username).Run() == nil {
		return "", nil
	}
	return "To keep it running while you are logged out, run: sudo loginctl enable-linger " + u.Username, nil
}

func Remove(ctx context.Context, profile string) error {
	path, err := servicePath(profile)
	if err != nil {
		return err
	}
	if _, err = os.Stat(path); err != nil {
		return errors.New("no Mitosis service is installed")
	}
	if runtime.GOOS == "darwin" {
		_ = run(ctx, "launchctl", "bootout", domain()+"/"+label(profile))
		return os.Remove(path)
	}
	_ = systemctl(ctx, "disable", "--now", UnitName(profile))
	if err = os.Remove(path); err != nil {
		return err
	}
	return systemctl(ctx, "daemon-reload")
}
