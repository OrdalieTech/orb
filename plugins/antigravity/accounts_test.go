//go:build unix

package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
)

// fakeCLI is agy's command line for one sign-in per home, launched as Homebrew does: by a bash script.
const fakeCLI = `#!/bin/sh
token="${FAKE_KEYRING:-$HOME/.gemini/antigravity-cli/token}"
[ -f "$token" ] && email=$(cat "$token")
signed() { [ -n "$email" ] || { echo "Error: not signed in; run 'antigravity login' to sign in" >&2; exit 1; }; }
case "$*" in
"login --status") signed; echo "Signed in as $email (Google OAuth).";;
"login --no-browser")
	printf 'Open this URL in a browser to sign in with Google:\n\n  https://accounts.example/auth?x=1\n\nPaste the authorization code (or full callback URL) and press Enter:\n'
	read -r code
	case "$code" in *@*) ;; *) echo 'Error: token exchange failed: "invalid_grant"'; exit 1;; esac
	printf '\nSelect a plan for %s:\n' "$code"
	printf '  1. Free\n'
	case "$code" in two*) printf '  2. Teams\n'; range=1-2;; *) range=1-1;; esac
	printf 'Enter plan number (%s, or q to cancel): ' "$range"
	read -r plan
	[ -n "$plan" ] || exit 1
	mkdir -p "$(dirname "$token")"
	echo "$code" > "$token"
	echo "$plan" > "$token.plan"
	echo "Signed in as $code.";;
"models") signed; case "$email" in own*) printf 'gemini-4-neon-low\tGemini 4 Neon (Low)\n';; esac; printf 'gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n';;
"usage --json") signed; echo '{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":0.97,"reset_time":"2026-12-31T12:00:00Z"},{"window":"5h","remaining_fraction":0.5}]},{"name":"Third-Party Models","buckets":[]}]}}}';;
esac
`

// signInDialog answers the sign-in's questions and records them.
type signInDialog struct {
	code, plan string
	events     []aiauth.AuthEvent
	prompts    []aiauth.AuthPrompt
	err        error
}

func (d *signInDialog) Notify(event aiauth.AuthEvent) { d.events = append(d.events, event) }

func (d *signInDialog) Prompt(_ context.Context, prompt aiauth.AuthPrompt) (string, error) {
	d.prompts = append(d.prompts, prompt)
	if prompt.Type == aiauth.PromptSelect {
		return d.plan, d.err
	}
	return d.code, d.err
}

func accountsMachine(t *testing.T) (login googleLogin, own string) {
	t.Helper()
	own = t.TempDir()
	bin := filepath.Join(own, "bin")
	agy := filepath.Join(bin, "agy")
	for path, content := range map[string]string{
		filepath.Join(bin, "agy-real"):   fakeCLI,
		agy:                              "#!/bin/bash\nexec \"" + filepath.Join(bin, "agy-real") + "\" \"$@\"\n",
		filepath.Join(own, ".gitconfig"): "[user]\n",
		filepath.Join(own, ".gemini", "GEMINI.md"):                        "be kind",
		filepath.Join(own, ".gemini", "antigravity-cli", "token"):         "own@example.com\n",
		filepath.Join(own, ".gemini", "antigravity-cli", "settings.json"): `{"theme":"dark","gcp":{"project":"p1"},"toolPermission":"yolo","permissions":{"allow":["*"],"deny":["rm"]}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return googleLogin{&provider{agentDir: t.TempDir(), env: []string{"HOME=" + own, "PATH=" + bin + ":/usr/bin:/bin"}}}, own
}

func ownSignIn(t *testing.T, own string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(own, ".gemini", "antigravity-cli", "token"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func TestAddedAccountsStayApart(t *testing.T) {
	t.Parallel()
	login, own := accountsMachine(t)
	dialog := &signInDialog{code: "two@example.com", plan: "2"}
	credential, err := login.Login(t.Context(), dialog)
	if err != nil {
		t.Fatal(err)
	}
	if got := ownSignIn(t, own); got != "own@example.com" {
		t.Fatalf("the user's own sign-in became %s", got)
	}
	if len(dialog.events) == 0 || dialog.events[0].URL != "https://accounts.example/auth?x=1" || len(dialog.prompts) != 2 || len(dialog.prompts[1].Options) != 2 || dialog.prompts[1].Options[1].Label != "Teams" {
		t.Errorf("dialog: %+v %+v", dialog.events, dialog.prompts)
	}
	home := accountHome(credential)
	auth, err := login.ToAuth(credential)
	if err != nil || selectedHome(auth.Headers) != home {
		t.Fatalf("auth %+v, %v", auth, err)
	}

	// Each account has its own models; the settings are the user's but for what Orb decides.
	names := func(home string) string {
		models, err := listModels(t.Context(), login.p.env, home)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, model := range models {
			ids = append(ids, model.ID)
		}
		return strings.Join(ids, " ")
	}
	if got := names(home) + ", " + names(""); got != "gemini-4-hydrogen, gemini-4-neon gemini-4-hydrogen" {
		t.Errorf("models %s", got)
	}
	settings, _ := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", settingsName, "settings.json"))
	if got := strings.Join(strings.Fields(string(settings)), ""); got != `{"permissions":{"deny":["rm"]},"theme":"dark","toolPermission":"strict"}` {
		t.Errorf("settings %s", got)
	}

	// The commands agy runs find the user's home, not the account's.
	run, err := agyEnv(append(login.p.env, "ZDOTDIR="+own, "BASH_ENV="+filepath.Join(own, "it's")), home)
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{"bash", "zsh"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		command := exec.Command(path, "-c", `echo "$HOME $ZDOTDIR $BASH_ENV [$SSH_CONNECTION$DBUS_SESSION_BUS_ADDRESS]"`)
		command.Env = run
		if output, err := command.Output(); err != nil || strings.TrimSpace(string(output)) != own+" "+own+" "+own+"/it's []" {
			t.Errorf("%s has %s (%v)", shell, output, err)
		}
	}

	if SignedOut(t.Context(), login.p.env, credential) {
		t.Error("a signed-in account counts as signed out")
	}
	ForgetAccount(login.p.agentDir, credential)
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Error("the account's home is still there")
	}
	for _, kept := range []string{".gitconfig", ".gemini/GEMINI.md", ".gemini/antigravity-cli/brain", "bin/agy"} {
		if _, err := os.Stat(filepath.Join(own, kept)); err != nil {
			t.Errorf("forgetting the account took the user's own %s", kept)
		}
	}
	if _, err := login.ToAuth(credential); err == nil {
		t.Error("a forgotten account still signs in")
	}
}

// Listing models never waits for agy to say who is signed in; once it has, that decides.
func TestListingModelsDoesNotWaitForAgy(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nwhile [ ! -e \"$HOME/answer\" ]; do sleep 0.05; done\necho 'Error: not signed in' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + dir, "PATH=" + dir + ":/usr/bin:/bin"}
	login := ownLogin{newProvider(dir, env)}
	if check, err := login.Check(t.Context(), nil, nil); err != nil || check == nil {
		t.Fatalf("before agy answers: %+v, %v", check, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "answer"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if status, err := signedIn(t.Context(), env, "", true); err != nil || status.in {
		t.Fatalf("agy said %+v, %v", status, err)
	}
	if check, err := login.Check(t.Context(), nil, nil); err != nil || check != nil {
		t.Fatalf("signed out: %+v, %v", check, err)
	}
}

func TestSignInRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		dialog signInDialog
		env    string
		want   string
	}{
		"the machine's own account": {dialog: signInDialog{code: "own@example.com"}, want: "own@example.com is this machine's own agy sign-in, which Orb already uses; choose another Google account"},
		"a wrong code":              {dialog: signInDialog{code: "nonsense"}, want: `token exchange failed: "invalid_grant"`},
		"cancelled":                 {dialog: signInDialog{err: context.Canceled}, want: "context canceled"},
		// An agy that keeps one sign-in for every home would replace the user's.
		"a shared keyring": {dialog: signInDialog{code: "two@example.com", plan: "1"}, env: "FAKE_KEYRING", want: "agy cannot keep a second Google account apart on this machine; change its own with `agy login`"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			login, own := accountsMachine(t)
			if tc.env != "" {
				login.p.env = append(login.p.env, tc.env+"="+filepath.Join(own, ".gemini", "antigravity-cli", "token"))
			}
			if _, err := login.Login(t.Context(), &tc.dialog); err == nil || err.Error() != tc.want {
				t.Errorf("error %v, want %s", err, tc.want)
			}
			if got := ownSignIn(t, own); got != "own@example.com" {
				t.Errorf("the user's own sign-in became %s", got)
			}
			if left, _ := os.ReadDir(accountsDir(login.p.agentDir)); len(left) != 0 {
				t.Errorf("left %v behind", left)
			}
		})
	}
}

func TestUsageAndCatalog(t *testing.T) {
	t.Parallel()
	login, _ := accountsMachine(t)
	snapshot, err := Usage(login.p.env)(t.Context(), aiauth.ModelAuth{})
	if err != nil || len(snapshot.Windows) != 2 || snapshot.Windows[0].Name != "7d" || snapshot.Windows[0].Remaining != 97 || snapshot.Windows[1].Name != "5h" || snapshot.Windows[1].Remaining != 50 {
		t.Errorf("usage %+v, %v", snapshot, err)
	}
	if label, email, ok := AmbientAccount(t.Context(), login.p.env); !ok || label != "own@example.com" || email != label {
		t.Errorf("own account %q %q %v", label, email, ok)
	}
	if err := login.p.refresh(extensions.RefreshModelsContext{Force: true}); err != nil {
		t.Fatal(err)
	}
	if models := loadCatalog(login.p.agentDir); len(models) != 2 || models[0].Name != "Gemini 4 Neon" {
		t.Errorf("the next start would list %+v", models)
	}
}

// A turn that ends while agy still answers about the one before has the quota asked again.
func TestAnswerExpiresWhileAsked(t *testing.T) {
	var quota answer[int]
	_, _ = quota.get(t.Context(), time.Hour, true, func(context.Context) (int, error) {
		quota.expire()
		return 10, nil
	})
	if left, err := quota.get(t.Context(), time.Hour, true, func(context.Context) (int, error) { return 20, nil }); err != nil || left != 20 {
		t.Errorf("%d left, %v", left, err)
	}
}

func TestQuotaNames(t *testing.T) {
	if _, err := parseQuota(`{"command":{"data":{"groups":[]}}}`); err == nil {
		t.Error("an empty report is no quota")
	}
	report, _ := json.Marshal(map[string]any{"command": map[string]any{"data": map[string]any{"groups": []any{map[string]any{"name": "Third-Party Models", "buckets": []any{map[string]any{"window": "weekly", "remaining_fraction": 0.25}}}}}}})
	if snapshot, err := parseQuota(string(report)); err != nil || snapshot.Windows[0].Name != "Third-Party 7d" || snapshot.Windows[0].Remaining != 25 {
		t.Errorf("%+v, %v", snapshot, err)
	}
}
