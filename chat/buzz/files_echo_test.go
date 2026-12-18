package buzz

import (
	"context"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/chat"
)

func TestAttachmentEchoDoesNotSuppressFinalReply(t *testing.T) {
	r := newRelay(t)
	a := r.adapter(t, Options{})
	root := strings.Repeat("1", 64)
	d := a.NewDelivery(chat.ConversationKey{ChatID: channel, ThreadID: root}, "", "")
	attachment := agentKey.event(9, [][]string{{"h", channel}, {"e", root, "", "reply"}, {"imeta", "url https://files.example/report.pdf", "m application/pdf"}}, strings.Repeat("report.pdf ", 12))
	if err := a.receive(context.Background(), attachment, func(chat.Message) error { t.Fatal("own attachment must not trigger a turn"); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Finalize(context.Background(), "Voici le rapport avec son analyse."); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.published) != 1 || r.published[0].Content != "Voici le rapport avec son analyse." {
		t.Fatalf("attachment swallowed the ordinary final: %+v", r.published)
	}
}
