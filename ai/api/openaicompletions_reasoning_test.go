package api

import (
	"encoding/json"
	"testing"

	"github.com/OrdalieTech/orb/ai"
)

// Claude through OpenRouter or Bifrost: a signature arrives alone after its text, and entries with
// another index stay apart (pi 1.8 #9534, #12615).
func TestReasoningDetailSignaturesStayWithTheirEntry(t *testing.T) {
	state := newCompletionsStreamState(&ai.AssistantMessage{})
	emit := func(ai.AssistantMessageEvent) error { return nil }
	for _, detail := range []string{
		`{"type":"reasoning.text","text":"a","index":0}`,
		`{"type":"reasoning.text","signature":"s0","index":0}`,
		`{"type":"reasoning.text","text":"b","signature":null,"index":1}`,
		`{"type":"reasoning.text","text":null,"signature":"s1","index":1}`,
	} {
		if err := state.consumeReasoningDetail(json.RawMessage(detail), emit); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := json.Marshal(state.reasoningDetails)
	want := `[{"type":"reasoning.text","text":"a","index":0,"signature":"s0"},{"type":"reasoning.text","text":"b","signature":"s1","index":1}]`
	if string(got) != want {
		t.Fatalf("details = %s\nwant      %s", got, want)
	}
}
