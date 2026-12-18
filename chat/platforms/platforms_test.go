package platforms

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// BUZZ_CHANNEL_AUTHORS is a JSON object of watched channels to the pubkeys
// whose unsolicited messages there reach the agent: anything else stops the
// agent at start rather than opening the channel to everyone.
func TestBuzzChannelAuthorsFailClosed(t *testing.T) {
	buzz, _ := Lookup("buzz")
	logger := slog.New(slog.DiscardHandler)
	env := Env{"BUZZ_PRIVATE_KEY=" + strings.Repeat("0", 63) + "3", "BUZZ_RELAY_URL=wss://relay.example", "BUZZ_RESPOND_TO=anyone", "BUZZ_CHANNELS=inbox"}
	pubkey := strings.Repeat("a", 64)
	if _, _, err := buzz.Open(append(slices.Clip(env), `BUZZ_CHANNEL_AUTHORS={"inbox":["`+pubkey+`"]}`), logger); err != nil {
		t.Fatal(err)
	}
	for _, malformed := range []string{`null`, `["inbox"]`, `{"inbox":"` + pubkey + `"}`, `{"inbox":[]}`, `{"other":["` + pubkey + `"]}`, `{"inbox":["nobody"]}`} {
		if _, _, err := buzz.Open(append(slices.Clip(env), "BUZZ_CHANNEL_AUTHORS="+malformed), logger); err == nil {
			t.Errorf("BUZZ_CHANNEL_AUTHORS=%s was accepted", malformed)
		}
	}
}
