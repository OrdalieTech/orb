//go:build !windows

package claudesessions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
)

type memoryDocument struct {
	mu   sync.Mutex
	data []byte
}

func (d *memoryDocument) Read(context.Context) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.data...), nil
}

func (d *memoryDocument) Update(_ context.Context, change func([]byte) ([]byte, error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next, err := change(append([]byte(nil), d.data...))
	if err == nil {
		d.data = next
	}
	return err
}

// twoAccounts is a Claude conversation on the first of two accounts, each running in its own
// directory; refuse makes Claude turn one down.
type twoAccounts struct {
	*agent.SessionRuntime
	store *accounts.Store
	ids   [2]string
	dirs  [2]string
}

func (c *twoAccounts) refuse(t *testing.T, account int, refusal string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.dirs[account], "refusal"), []byte(refusal), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c *twoAccounts) say(t *testing.T, text string) (reply, failure string) {
	t.Helper()
	if err := c.Prompt(t.Context(), "plain-fixture "+text); err != nil {
		t.Fatal(err)
	}
	messages := c.State().Messages
	last, ok := messages[len(messages)-1].(*ai.AssistantMessage)
	if !ok {
		t.Fatalf("no reply: %#v", messages[len(messages)-1])
	}
	raw, _ := json.Marshal(last.Content)
	if last.ErrorMessage != nil {
		failure = *last.ErrorMessage
	}
	return string(raw), failure
}

func (c *twoAccounts) paused(t *testing.T, account int) *accounts.Pause {
	t.Helper()
	paused, err := c.store.Paused(Name, c.ids[account])
	if err != nil {
		t.Fatal(err)
	}
	return paused
}

func orbless(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
	return nil, errors.New("Claude's turns never reach a provider stream")
}

func onTwoAccounts(t *testing.T, offered bool) *twoAccounts {
	t.Helper()
	c := &twoAccounts{store: accounts.NewStoreWithDocument(&memoryDocument{}, nil)}
	var dir string
	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), c.store)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterProvider(extensions.Provider{ID: Name, Name: "Claude", Auth: aiauth.ProviderAuth{OAuth: claudeLogin{}},
		GetModels: func() ([]ai.Model, error) { return []ai.Model{{ID: "default", Provider: Name, API: Name}}, nil },
		Stream:    engine.StreamFn(orbless), StreamSimple: engine.StreamFn(orbless),
	}); err != nil {
		t.Fatal(err)
	}
	c.SessionRuntime, _, dir = shared(t, false, nil, func(cfg *agent.SessionRuntimeConfig) {
		cfg.Failover = agent.AccountFailover{Store: c.store, Offered: offered, Select: func(provider, id string) { _ = c.store.Select(context.Background(), provider, id) }}
		cfg.GetRequestAuth = cfg.Failover.Auth(func(ctx context.Context, _ ai.ProviderID) (*engine.RequestAuth, error) {
			id, err := c.store.ActiveID(ctx, Name)
			for i := range c.ids {
				if c.ids[i] == id {
					return &engine.RequestAuth{Headers: map[string]*string{accountDirHeader: &c.dirs[i]}}, err
				}
			}
			return nil, err
		}, registry, nil)
	})
	for i, name := range []string{"second", "first"} {
		i = 1 - i
		c.dirs[i] = filepath.Join(accountsDir(dir), name)
		credential := &aiauth.Credential{Type: aiauth.CredentialOAuth}
		for key, value := range map[string]string{"claudeConfigDir": c.dirs[i], "email": name + "@example.com"} {
			raw, _ := json.Marshal(value)
			credential.SetExtra(key, raw)
		}
		if err := os.MkdirAll(c.dirs[i], 0o700); err != nil {
			t.Fatal(err)
		}
		added, err := c.store.Add(t.Context(), Name, "", credential)
		if err != nil {
			t.Fatal(err)
		}
		c.ids[i] = added.ID
	}
	t.Cleanup(func() { c.Dispose(); awaitHosts(c.dirs[0]); awaitHosts(c.dirs[1]) })
	if err := c.SetModel(t.Context(), ai.Model{ID: "default", Provider: Name, API: Name}); err != nil {
		t.Fatal(err)
	}
	return c
}

const expired = `{"error":"authentication_failed","text":"Failed to authenticate: this login reached its time limit and cannot be renewed"}`

func spent(kind string, reset time.Time) string {
	return fmt.Sprintf(`{"error":"rate_limit","text":"You've hit your limit","limits":{"status":"rejected","rateLimitType":%q,"resetsAt":%d}}`, kind, reset.Unix())
}

// A login that expired mid-conversation: the same message is answered on the other account, which
// still has the whole conversation, and later turns stay there.
func TestARefusedPromptIsAnsweredOnTheNextAccount(t *testing.T) {
	c := onTwoAccounts(t, false)
	if _, failure := c.say(t, "remember mandarine"); failure != "" {
		t.Fatal(failure)
	}
	c.refuse(t, 0, expired)
	reply, failure := c.say(t, "which word?")
	if failure != "" || strings.Count(reply, "remember mandarine") != 1 || strings.Contains(reply, "time limit") {
		t.Fatalf("reply = %s, failure %q", reply, failure)
	}
	if paused := c.paused(t, 0); paused == nil || paused.Reason != accounts.PauseRefused || !strings.Contains(paused.Message, "time limit") {
		t.Fatalf("the refused account is not paused: %#v", paused)
	}
	// Signed in again and chosen, the first account finds the message once and no trace of the refusal.
	if err := os.Remove(filepath.Join(c.dirs[0], "refusal")); err != nil {
		t.Fatal(err)
	}
	if err := c.store.Select(t.Context(), Name, c.ids[0]); err != nil {
		t.Fatal(err)
	}
	if reply, failure = c.say(t, "and now?"); failure != "" || strings.Count(reply, "which word?") != 1 || strings.Contains(reply, "time limit") {
		t.Fatalf("the conversation did not go on: %s, %q", reply, failure)
	}
	prompts := 0
	for _, message := range c.State().Messages {
		if raw, _ := json.Marshal(message); strings.Contains(string(raw), `"role":"user"`) {
			prompts++
		}
	}
	if prompts != 3 {
		t.Fatalf("%d prompts in the conversation, want 3", prompts)
	}
}

func TestAReachedLimitMovesOnUnlessTheUserIsAsked(t *testing.T) {
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	for _, offered := range []bool{false, true} {
		c := onTwoAccounts(t, offered)
		c.refuse(t, 0, spent("five_hour", reset))
		_, failure := c.say(t, "hello")
		if (failure != "") != offered {
			t.Fatalf("offered %v: failure %q", offered, failure)
		}
		if paused := c.paused(t, 0); paused == nil || paused.Reason != accounts.PauseLimit || !paused.Until.Equal(reset) {
			t.Fatalf("paused = %#v, want until %s", paused, reset)
		}
	}
	// One model's weekly limit does not take the account away for the week.
	c := onTwoAccounts(t, false)
	c.refuse(t, 0, spent("seven_day_opus", time.Now().Add(100*time.Hour)))
	if _, failure := c.say(t, "hello"); failure != "" {
		t.Fatal(failure)
	}
	if paused := c.paused(t, 0); paused == nil || time.Until(paused.Until) > time.Hour {
		t.Fatalf("paused = %#v", paused)
	}
}

// An account that cannot even be opened leaves the refusal to show, once.
func TestARefusalEndsWhenTheOtherAccountCannotBeOpened(t *testing.T) {
	c := onTwoAccounts(t, false)
	if _, err := c.store.View(Name, c.ids[1]).Modify(t.Context(), Name, func(credential *aiauth.Credential) (*aiauth.Credential, error) {
		credential.Extra = nil
		return credential, nil
	}); err != nil {
		t.Fatal(err)
	}
	c.refuse(t, 0, expired)
	if _, failure := c.say(t, "hello"); !strings.Contains(failure, "time limit") {
		t.Fatalf("failure = %q", failure)
	}
}

func TestWithEveryAccountRefusedTheErrorNamesThem(t *testing.T) {
	c := onTwoAccounts(t, false)
	c.refuse(t, 0, expired)
	c.refuse(t, 1, expired)
	_, failure := c.say(t, "hello")
	for _, want := range []string{"time limit", "first@example.com is not connected", "second@example.com is not connected", "Reconnect"} {
		if !strings.Contains(failure, want) {
			t.Fatalf("failure %q lacks %q", failure, want)
		}
	}
	// The one due first gets the next message, so an outage that ends is noticed.
	for _, dir := range c.dirs {
		if err := os.Remove(filepath.Join(dir, "refusal")); err != nil {
			t.Fatal(err)
		}
	}
	if _, failure := c.say(t, "hello again"); failure != "" {
		t.Fatal(failure)
	}
	if c.paused(t, 0) != nil && c.paused(t, 1) != nil {
		t.Fatal("the account that answered is still paused")
	}
}

// A prompt never goes out twice once Claude began to answer it, and an error another account
// would meet as well pauses nothing.
func TestOnlyAnUnansweredRefusalIsRetried(t *testing.T) {
	c := onTwoAccounts(t, false)
	c.refuse(t, 0, strings.Replace(expired, "{", `{"after":"starting",`, 1))
	if _, failure := c.say(t, "hello"); !strings.Contains(failure, "time limit") {
		t.Fatalf("failure = %q", failure)
	}
	if _, err := os.Stat(filepath.Join(c.dirs[1], "hosts")); err == nil {
		t.Fatal("a prompt Claude had begun to answer went out again")
	}
	for _, passing := range []string{`{"error":"overloaded","text":"Overloaded"}`, `{"error":"server_error","text":"API Error: 500"}`, `{"error":"rate_limit","text":"API Error: Rate limited"}`} {
		c := onTwoAccounts(t, false)
		c.refuse(t, 0, passing)
		if _, failure := c.say(t, "hello"); failure == "" || c.paused(t, 0) != nil {
			t.Fatalf("%s: failure %q, paused %#v", passing, failure, c.paused(t, 0))
		}
	}
}
