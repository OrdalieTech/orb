package antigravity

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/internal/filelock"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/plugins/usage"
)

// An added Google account is a home directory of its own: agy keeps one sign-in per home. The official
// CLI signs in there and keeps the credential; Orb only chooses the home agy runs with. Everything but
// the sign-in is the user's own through symlinks, agy's conversations included, so a conversation goes
// on when the account changes. The user's own agy sign-in is the account with no home of its own.

// accountHeader carries an account's home from its credential to the driver; it never reaches a
// network request.
const accountHeader = "x-orb-antigravity-home"

// settingsName is the settings directory Orb's agy uses beside the user's own.
const settingsName = "orb"

func accountsDir(agentDir string) string { return filepath.Join(agentDir, "plugins", Name, "accounts") }

// accountHome is the home a stored account's agy runs with.
func accountHome(credential *aiauth.Credential) string {
	var home string
	if credential != nil {
		_ = json.Unmarshal(credential.Extra["antigravityHome"], &home)
	}
	return home
}

func homeDir(env []string) string {
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	return toolenv.Get(env, key)
}

// dataDir is where the agy of env keeps its state.
func dataDir(env []string) string { return filepath.Join(homeDir(env), ".gemini", "antigravity-cli") }

// agyEnv is the environment agy runs with for an account, "" being the user's own sign-in, once the
// files that run needs are in place.
func agyEnv(env []string, account string) ([]string, error) {
	own := homeDir(env)
	if own == "" {
		return nil, errors.New("antigravity needs a home directory")
	}
	source := filepath.Join(dataDir(env), "settings.json")
	if account == "" {
		return env, writeSettings(source, dataDir(env), "")
	}
	gemini, shell := filepath.Join(account, ".gemini"), filepath.Join(account, ".orb-shell")
	data := filepath.Join(gemini, "antigravity-cli")
	for _, dir := range []string{data, shell} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	link := func(target, name string) {
		if _, err := os.Lstat(name); err != nil {
			_ = os.Symlink(target, name)
		}
	}
	entries, err := os.ReadDir(own)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		// ponytail: macOS finds the login keychain in Library, where agy would share the user's sign-in; an
		// MCP server of agy's that keeps its state there starts afresh under an added account.
		if name := entry.Name(); name != ".gemini" && name != "Library" {
			link(filepath.Join(own, name), filepath.Join(account, name))
		}
	}
	for _, name := range []string{"config", "GEMINI.md"} {
		link(filepath.Join(own, ".gemini", name), filepath.Join(gemini, name))
	}
	for _, name := range []string{"brain", "conversations", "implicit", "annotations", "media_cas"} {
		if err := os.MkdirAll(filepath.Join(dataDir(env), name), 0o700); err != nil {
			return nil, err
		}
		link(filepath.Join(dataDir(env), name), filepath.Join(data, name))
	}
	link(filepath.Join(dataDir(env), "conversation_summaries.db"), filepath.Join(data, "conversation_summaries.db"))
	if err := writeSettings(source, data, filepath.Join(data, "settings.json")); err != nil {
		return nil, err
	}

	// The commands agy runs are the user's: their shell takes back what only agy has to see. A script
	// that launches agy itself, as Homebrew's does, reads these files too and must not.
	var restore strings.Builder
	for _, name := range []string{"HOME", "ZDOTDIR", "BASH_ENV", "DBUS_SESSION_BUS_ADDRESS", "SSH_CONNECTION"} {
		value := toolenv.Get(env, name)
		if name == "HOME" {
			value = own
		}
		if value == "" {
			restore.WriteString("unset " + name + "\n")
		} else {
			restore.WriteString("export " + name + "='" + strings.ReplaceAll(value, "'", `'\''`) + "'\n")
		}
	}
	for name, file := range map[string][2]string{
		".zshenv":  {"ZSH_EXECUTION_STRING", `[ ! -f "${ZDOTDIR:-$HOME}/.zshenv" ] || . "${ZDOTDIR:-$HOME}/.zshenv"`},
		"bash.env": {"BASH_EXECUTION_STRING", `[ ! -f "$BASH_ENV" ] || . "$BASH_ENV"`},
	} {
		if err := writeIfChanged(filepath.Join(shell, name), []byte("if [ -n \"${"+file[0]+"+set}\" ]; then\n"+restore.String()+file[1]+"\nfi\n")); err != nil {
			return nil, err
		}
	}
	env = slices.Clone(env)
	for name, value := range map[string]string{
		"HOME": account, "ZDOTDIR": shell, "BASH_ENV": filepath.Join(shell, "bash.env"),
		// The system keyring holds the user's own sign-in. agy keeps a file in the home instead when it
		// finds no session bus on Linux, or over SSH on macOS, which otherwise asks for a keychain.
		"DBUS_SESSION_BUS_ADDRESS": "disabled:",
		"SSH_CONNECTION":           cmp.Or(toolenv.Get(env, "SSH_CONNECTION"), "127.0.0.1 0 127.0.0.1 22"),
	} {
		env = toolenv.Set(env, name, value)
	}
	return env, nil
}

// writeSettings gives Orb's agy the user's settings, except that it asks Orb about every call. An added
// account keeps the Google Cloud project of its own sign-in, which account names the settings of.
func writeSettings(source, data, account string) error {
	read := func(path string) map[string]any {
		settings := map[string]any{}
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &settings)
		}
		return settings
	}
	settings := read(source)
	if account != "" {
		delete(settings, "gcp")
		if project, ok := read(account)["gcp"]; ok {
			settings["gcp"] = project
		}
	}
	settings["toolPermission"] = "strict"
	if permissions, ok := settings["permissions"].(map[string]any); ok {
		delete(permissions, "allow")
	}
	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Join(data, settingsName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeIfChanged(filepath.Join(dir, "settings.json"), content)
}

func writeIfChanged(path string, content []byte) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, content) {
		return nil
	}
	return filelock.WriteFile(path, content, 0o600)
}

// answer is something agy says in a process of its own, which takes it seconds: it is asked once at a
// time, and what it said serves meanwhile.
type answer[T any] struct {
	mu      sync.Mutex
	value   T
	known   bool
	err     error
	next    time.Time     // when to ask again
	pending chan struct{} // closed when the question under way ends
}

// get returns agy's answer, asked again once it is older than fresh. current waits for that; otherwise
// only the first answer is waited for. A question that fails leaves the last answer standing.
func (a *answer[T]) get(ctx context.Context, fresh time.Duration, current bool, ask func(context.Context) (T, error)) (T, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil && !time.Now().Before(a.next) {
		done := make(chan struct{})
		// From when it is asked: what expires meanwhile stays to be asked again.
		a.pending, a.next = done, time.Now().Add(fresh)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			value, err := ask(ctx)
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.err = err; err == nil {
				a.value, a.known = value, true
			} else {
				a.next = time.Now().Add(10 * time.Second)
			}
			a.pending = nil
			close(done)
		}()
	}
	if pending := a.pending; pending != nil && (current || !a.known) {
		a.mu.Unlock()
		select {
		case <-pending:
		case <-ctx.Done():
		}
		a.mu.Lock()
	}
	switch {
	case a.known:
		return a.value, nil
	case a.err != nil:
		return a.value, a.err
	}
	return a.value, ctx.Err()
}

// expire has the next get ask again.
func (a *answer[T]) expire() {
	a.mu.Lock()
	a.next = time.Time{}
	a.mu.Unlock()
}

type signIn struct {
	in    bool
	email string
}

// account is what agy last said about one home's sign-in.
type account struct {
	signIn answer[signIn]
	quota  answer[usage.Snapshot]
}

var known struct {
	sync.Mutex
	accounts map[string]*account // by the home agy runs with
}

func accountAt(env []string, home string) *account {
	home = cmp.Or(home, homeDir(env))
	known.Lock()
	defer known.Unlock()
	if known.accounts[home] == nil {
		if known.accounts == nil {
			known.accounts = map[string]*account{}
		}
		known.accounts[home] = &account{}
	}
	return known.accounts[home]
}

var signedInAs = regexp.MustCompile(`Signed in as (\S+)`)

// signedIn says who agy is signed in as in home. An error means agy could not say.
func signedIn(ctx context.Context, env []string, home string, current bool) (signIn, error) {
	return accountAt(env, home).signIn.get(ctx, 30*time.Second, current, func(ctx context.Context) (signIn, error) {
		if _, err := findAgyBinary(env); err != nil {
			return signIn{}, nil
		}
		run := env
		if home != "" {
			if info, err := os.Stat(home); err != nil || !info.IsDir() {
				return signIn{}, nil
			}
			var err error
			if run, err = agyEnv(env, home); err != nil {
				return signIn{}, err
			}
		}
		stdout, stderr, err := runAgy(ctx, run, "login", "--status")
		if err != nil {
			if strings.Contains(stdout+stderr, "not signed in") {
				return signIn{}, nil
			}
			return signIn{}, err
		}
		status := signIn{in: true}
		if found := signedInAs.FindStringSubmatch(stdout + stderr); found != nil {
			status.email = found[1]
		}
		return status, nil
	})
}

// ownLabel names the user's own agy sign-in when agy gives no email.
const ownLabel = "Antigravity CLI"

// AmbientAccount is the user's own agy sign-in as an account row, or false when there is none.
func AmbientAccount(ctx context.Context, env []string) (label, email string, ok bool) {
	status, err := signedIn(ctx, env, "", false)
	return cmp.Or(status.email, ownLabel), status.email, err == nil && status.in
}

// SignedOutMessage is what an account is paused with when agy says it is signed out.
const SignedOutMessage = "Antigravity is signed out"

// SignedOut reports whether agy says a stored account is signed out; not knowing is false.
func SignedOut(ctx context.Context, env []string, credential *aiauth.Credential) bool {
	home := accountHome(credential)
	if home == "" {
		return false
	}
	status, err := signedIn(ctx, env, home, true)
	return err == nil && !status.in
}

// Usage reads the plan limits of the account auth selects. Asking takes agy ten seconds and a process
// of its own, so an account is read again only after a turn on it, or ten minutes.
func Usage(env []string) func(context.Context, aiauth.ModelAuth) (usage.Snapshot, error) {
	return func(ctx context.Context, auth aiauth.ModelAuth) (usage.Snapshot, error) {
		home := selectedHome(auth.Headers)
		return accountAt(env, home).quota.get(ctx, 10*time.Minute, true, func(ctx context.Context) (usage.Snapshot, error) {
			run, err := agyEnv(env, home)
			if err != nil {
				return usage.Snapshot{}, err
			}
			stdout, stderr, err := runAgy(ctx, run, "usage", "--json")
			if err != nil {
				return usage.Snapshot{}, errors.New(cmp.Or(lastLine(stderr), err.Error()))
			}
			return parseQuota(stdout)
		})
	}
}

func parseQuota(report string) (usage.Snapshot, error) {
	var reply struct {
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window    string    `json:"window"`
						Remaining *float64  `json:"remaining_fraction"`
						Reset     time.Time `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal([]byte(report), &reply); err != nil {
		return usage.Snapshot{}, usage.ErrUnavailable
	}
	snapshot := usage.Snapshot{Windows: []usage.Window{}, CheckedAt: time.Now()}
	for _, group := range reply.Command.Data.Groups {
		for _, bucket := range group.Buckets {
			if bucket.Remaining == nil {
				continue
			}
			name := bucket.Window
			if name == "weekly" {
				name = "7d"
			}
			if kind, _, _ := strings.Cut(group.Name, " "); kind != "Gemini" {
				name = kind + " " + name
			}
			snapshot.Windows = append(snapshot.Windows, usage.Window{Name: name, Remaining: 100 * *bucket.Remaining, ResetsAt: bucket.Reset})
		}
	}
	if len(snapshot.Windows) == 0 {
		return usage.Snapshot{}, usage.ErrUnavailable
	}
	return snapshot, nil
}

func selectedHome[H ~map[string]*string](headers H) string {
	if home := headers[accountHeader]; home != nil {
		return *home
	}
	return ""
}

// ForgetAccount deletes the home of a removed or replaced account, its sign-in included; what it links
// to is the user's and stays. agy is not asked to sign out, which could end the user's other sign-ins
// to that Google account.
func ForgetAccount(agentDir string, credential *aiauth.Credential) {
	if home := accountHome(credential); home != "" && filepath.Dir(home) == accountsDir(agentDir) {
		_ = os.RemoveAll(home)
	}
}

// googleLogin adds a Google account: a new home agy signs in to.
type googleLogin struct{ p *provider }

func (googleLogin) Name() string       { return "Google account" }
func (googleLogin) LoginLabel() string { return "Sign in with Google" }

var (
	signInURL  = regexp.MustCompile(`https://\S+\s`)
	planChoice = regexp.MustCompile(`(?m)^ *(\d+)\. (.+)$`)
)

func (login googleLogin) Login(ctx context.Context, interaction aiauth.AuthInteraction) (*aiauth.Credential, error) {
	if _, err := findAgyBinary(login.p.env); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		return nil, errors.New("on Windows agy keeps one sign-in per user: run `agy login` to change it")
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	home := filepath.Join(accountsDir(login.p.agentDir), hex.EncodeToString(id))
	credential, err := login.into(ctx, home, interaction)
	if err != nil {
		_ = os.RemoveAll(home)
	}
	return credential, err
}

func (login googleLogin) into(ctx context.Context, home string, interaction aiauth.AuthInteraction) (*aiauth.Credential, error) {
	env, err := agyEnv(login.p.env, home)
	if err != nil {
		return nil, err
	}
	// A new home is signed out. Where it isn't, agy looks elsewhere and would replace the user's own sign-in.
	if before, err := signedIn(ctx, login.p.env, home, true); err != nil || before.in {
		return nil, errors.New("agy cannot keep a second Google account apart on this machine; change its own with `agy login`")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan string, 1)
	ask := func(prompt aiauth.AuthPrompt) {
		go func() {
			if reply, err := interaction.Prompt(ctx, prompt); err == nil {
				interaction.Notify(aiauth.AuthEvent{Type: aiauth.EventProgress, Message: "Signing in to Antigravity…"})
				answers <- strings.TrimSpace(reply)
			} else {
				cancel()
			}
		}()
	}
	// said is what agy printed since its last question.
	said, shown := "", false
	err = runSignIn(ctx, env, func(output string) {
		said += output
		if url := signInURL.FindString(said); url != "" && !shown {
			said, shown = "", true
			interaction.Notify(aiauth.AuthEvent{Type: aiauth.EventAuthURL, URL: strings.TrimSpace(url), Instructions: "Choose the Google account to add, then paste the code Google shows."})
			ask(aiauth.AuthPrompt{Type: aiauth.PromptManualCode, Message: "Paste the code shown after signing in", Placeholder: "code"})
		} else if strings.Contains(said, "Enter plan number") {
			var plans []aiauth.PromptOption
			for _, choice := range planChoice.FindAllStringSubmatch(said, -1) {
				plans = append(plans, aiauth.PromptOption{ID: choice[1], Label: choice[2]})
			}
			said = ""
			if len(plans) == 1 {
				answers <- plans[0].ID
			} else {
				ask(aiauth.AuthPrompt{Type: aiauth.PromptSelect, Message: "Which plan should this account use?", Options: plans})
			}
		}
	}, answers)
	if ctx.Err() != nil {
		return nil, context.Canceled
	}
	if err != nil {
		return nil, errors.New(cmp.Or(strings.TrimPrefix(lastLine(said), "Error: "), err.Error()))
	}
	accountAt(login.p.env, home).signIn.expire()
	status, err := signedIn(ctx, login.p.env, home, true)
	if err != nil || !status.in {
		return nil, errors.New("agy did not finish signing in")
	}
	if _, own, _ := AmbientAccount(ctx, login.p.env); own != "" && own == status.email {
		return nil, errors.New(own + " is this machine's own agy sign-in, which Orb already uses; choose another Google account")
	}
	credential := &aiauth.Credential{Type: aiauth.CredentialOAuth, Expires: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()}
	for name, value := range map[string]string{"antigravityHome": home, "email": status.email} {
		raw, _ := json.Marshal(value)
		credential.SetExtra(name, raw)
	}
	return credential, nil
}

// Refresh keeps the credential as is: agy refreshes its own sign-in.
func (googleLogin) Refresh(_ context.Context, credential *aiauth.Credential) (*aiauth.Credential, error) {
	return credential, nil
}

func (googleLogin) ToAuth(credential *aiauth.Credential) (aiauth.ModelAuth, error) {
	home := accountHome(credential)
	if info, err := os.Stat(home); home == "" || err != nil || !info.IsDir() {
		return aiauth.ModelAuth{}, errors.New("this Google account was signed in on another machine; sign in again here")
	}
	return aiauth.ModelAuth{Headers: map[string]*string{accountHeader: &home}}, nil
}

// ownLogin is the user's own agy sign-in, used when no account is selected; Orb cannot add or remove it.
type ownLogin struct{ p *provider }

func (ownLogin) Name() string { return "Antigravity CLI sign-in" }

func (login ownLogin) Resolve(ctx context.Context, _ aiauth.AuthContext, credential *aiauth.Credential) (*aiauth.AuthResult, error) {
	if credential != nil {
		return nil, nil
	}
	if label, _, ok := AmbientAccount(ctx, login.p.env); ok {
		return &aiauth.AuthResult{Source: label}, nil
	}
	return nil, nil
}

// Check does not wait for agy, which takes seconds to say who is signed in and would hold up every
// start: until it has said, an installed agy counts, and a turn finds out.
func (login ownLogin) Check(ctx context.Context, _ aiauth.AuthContext, credential *aiauth.Credential) (*aiauth.AuthCheck, error) {
	if _, err := findAgyBinary(login.p.env); err != nil || credential != nil {
		return nil, nil //nolint:nilerr // Without agy there is no sign-in.
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	status, err := signedIn(ctx, login.p.env, "", false)
	if !status.in && !errors.Is(err, context.Canceled) {
		return nil, nil //nolint:nilerr // agy cannot say.
	}
	return &aiauth.AuthCheck{Source: cmp.Or(status.email, ownLabel), Type: aiauth.CredentialOAuth}, nil
}

// listModels asks agy for the models of an account.
func listModels(ctx context.Context, env []string, home string) ([]ai.Model, error) {
	run, err := agyEnv(env, home)
	if err != nil {
		return nil, err
	}
	stdout, stderr, err := runAgy(ctx, run, "models")
	if err != nil {
		return nil, errors.New(cmp.Or(lastLine(stderr), err.Error()))
	}
	var available []availableModel
	for line := range strings.Lines(stdout) {
		if id, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			available = append(available, availableModel{ID: id, Name: name})
		}
	}
	if models := groupModels(available); len(models) > 0 {
		return models, nil
	}
	return nil, errors.New("agy listed no model")
}
