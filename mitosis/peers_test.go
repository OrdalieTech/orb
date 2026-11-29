package mitosis

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/mitosis/protocol"
)

func TestKeepaliveClosesAPeerThatStoppedAnswering(t *testing.T) {
	for _, answers := range []bool{true, false} {
		// A bubble's clock: a loaded machine cannot make a live peer miss its ping.
		synctest.Test(t, func(t *testing.T) {
			gone := make(chan struct{})
			x, y := net.Pipe()
			server := protocol.NewConn(y, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
				if method != "mitosis.ping" {
					// Peers serve mitosis.ping alone: anything else breaks the wire contract.
					t.Errorf("keepalive called %q", method)
				}
				if !answers {
					<-gone // half-open: the peer is gone but nothing says so
				}
				return JSON(struct{}{}), nil
			})
			client := protocol.NewConn(x, nil)
			go Keepalive(t.Context(), client, time.Second)
			select {
			case <-client.Done():
				if answers {
					t.Error("a live peer was dropped")
				}
			case <-time.After(time.Minute):
				if !answers {
					t.Error("a silent peer was kept")
				}
			}
			close(gone)
			_ = client.Close()
			_ = server.Close()
		})
	}
}

// A sign-in's poll waits 20 s for news on its machine (platforms/native/mitosis/daemon loginPoll),
// an SSH spread runs there for up to 90 s, an update downloads for up to 5 min: a call that waits
// by design is no dead channel, and one given up first fails and closes the channel under every
// other call.
func TestARemoteCallOutlastsTheWaitItsPeerTakes(t *testing.T) {
	waits := map[string]time.Duration{"host.login.poll": 20 * time.Second, "host.spread.ssh": 90 * time.Second, "host.update": 5 * time.Minute}
	for method, wait := range waits {
		synctest.Test(t, func(t *testing.T) {
			client, host := newMitosis(t), newMitosis(t)
			defer func() { _ = client.Close(); _ = host.Close() }()
			host.SetHost(func(ctx context.Context, _ Principal, _ string, _ json.RawMessage) (json.RawMessage, error) {
				select {
				case <-time.After(wait + 500*time.Millisecond): // its wait, and the way back
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return JSON(map[string]any{"events": []any{}, "cursor": 0, "done": false}), nil
			})
			if err := host.AddGrant(FullGrant(client.PeerID())); err != nil {
				t.Fatal(err)
			}
			x, y := net.Pipe()
			go func() { _, _, _ = host.Connect(t.Context(), y, "", true) }()
			c, _, err := client.Connect(t.Context(), x, host.PeerID(), false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := NewPeers(t.Context(), client).Remote(t.Context(), host.PeerID(), method, struct{}{}); err != nil {
				t.Fatalf("%s: %v", method, err)
			}
			select {
			case <-c.Done():
				t.Fatalf("%s closed the channel", method)
			default:
			}
		})
	}
}

func TestAnInviterBecomesAKnownPeerOnlyOnceTrusted(t *testing.T) {
	b := newMitosis(t)
	defer func() { _ = b.Close() }()
	inviter, err := b.Invite(nil) // any valid PeerID stands in for the inviter
	if err != nil {
		t.Fatal(err)
	}
	peer := inviter.PeerID
	s := NewPeers(t.Context(), b)
	s.joining[peer] = "tailcat-locator"
	if locator, _ := b.PeerLocator(peer); locator != "" {
		t.Fatalf("known before trust: %q", locator)
	}
	if _, err = s.Admin(t.Context(), "grant", JSON(ConversationGrant(peer))); err != nil {
		t.Fatal(err)
	}
	if locator, _ := b.PeerLocator(peer); locator != "tailcat-locator" || len(s.joining) != 0 {
		t.Fatalf("after trust: locator %q, joining %v", locator, s.joining)
	}
}

// Whatever is pasted or scanned, ParseInvitation answers without a panic, and what it accepts
// reads back the same from its own code.
func FuzzParseInvitation(f *testing.F) {
	inv := Invitation{ID: protocol.NewID(), PeerID: PeerID(make([]byte, 32)), Token: "token", Locator: "tc-locator", Expires: time.Now().Add(time.Hour).Unix()}
	for _, seed := range []string{InvitationCode(inv), "Join me: " + InvitationCode(inv) + ". Thanks", "`" + InvitationCode(inv) + "`",
		string(JSON(inv)), "orb-mitosis:v1:", "orb-mitosis:v1:!!", `{"invitation_id":1}`, "orb-mitosis:v1:orb-mitosis:v1:", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got, err := ParseInvitation(text)
		if err != nil {
			return
		}
		again, err := ParseInvitation(InvitationCode(got))
		if err != nil && got.Expires > time.Now().Unix() || err == nil && InvitationCode(again) != InvitationCode(got) {
			t.Fatalf("%q: read %+v, its code reads back %+v (%v)", text, got, again, err)
		}
	})
}

// An invitation's code carries what the joining device uses, whatever its token and locator.
func FuzzInvitationCodeRoundTrip(f *testing.F) {
	f.Add("token", "tc-locator", int64(1)<<40)
	f.Add("", "x", int64(-1))
	f.Add("t \"<>&", "wss://host/path?q=1#f", int64(1)<<62)
	f.Fuzz(func(t *testing.T, token, locator string, expires int64) {
		inv := Invitation{ID: protocol.NewID(), PeerID: PeerID(make([]byte, 32)), Token: token, Locator: locator, Expires: expires}
		got, err := ParseInvitation(InvitationCode(inv))
		valid := token != "" && locator != "" && expires > time.Now().Unix() && utf8.ValidString(token+locator)
		switch {
		case valid && err != nil:
			t.Fatalf("%+v: %v", inv, err)
		case valid && (got.ID != inv.ID || got.PeerID != inv.PeerID || got.Token != token || got.Locator != locator || got.Expires != expires):
			t.Fatalf("%+v read back %+v", inv, got)
		case !valid && err == nil && utf8.ValidString(token+locator):
			t.Fatalf("%+v accepted", inv)
		}
	})
}

// A code is read wherever a message puts it, and a message that only names the prefix is refused
// (it once panicked the app's view, which runs ParseInvitation on what is pasted).
func TestParseInvitationReadsTheCodeInAMessage(t *testing.T) {
	inv := Invitation{ID: protocol.NewID(), PeerID: PeerID(make([]byte, 32)), Token: "token", Locator: "tc-locator", Expires: time.Now().Add(time.Hour).Unix()}
	code := InvitationCode(inv)
	for _, text := range []string{code, "Join me: " + code + ". Thanks", "`" + code + "`", `"` + code + `",`, "orb-mitosis:v1:\n" + code[len(invitationPrefix):], " " + code + "\n"} {
		if got, err := ParseInvitation(text); err != nil || InvitationCode(got) != code {
			t.Errorf("%q: %+v %v", text, got, err)
		}
	}
	for _, text := range []string{invitationPrefix, invitationPrefix + " ", "see " + invitationPrefix + ".", invitationPrefix + "!!"} {
		if _, err := ParseInvitation(text); err == nil {
			t.Errorf("%q accepted", text)
		}
	}
}
