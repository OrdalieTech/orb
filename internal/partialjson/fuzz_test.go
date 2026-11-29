package partialjson

import (
	"encoding/json"
	"strings"
	"testing"
)

func FuzzPartialJSON(f *testing.F) {
	for _, seed := range []string{
		`{"path":"a.txt","edits":[{"old":"x","new":"y"}]}`,
		`{"a":[1,2,{"b":"c\u00`,
		`{"a":"line\nbreak\q"`,
		`[tr`, `-Infinity`, `NaN`, `{"n":-`, `"\ud83d`, `{"a":1e`,
		strings.Repeat("[", 64) + `{"k":` + strings.Repeat("{", 64),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		_ = RepairJSON(input)
		_, _ = ParseJSONWithRepair(input)
		for _, allow := range []Allow{AllowAll, AllowString | AllowObject, 0} {
			_, _ = Parse(input, allow)
		}
		// NaN and Infinity survive here as in JavaScript; the ai layer reads
		// streamed arguments through StringifyStreamingJSON below.
		if ParseStreamingJSON(input) == nil {
			t.Fatal("ParseStreamingJSON returned nil")
		}
		encoded, err := StringifyStreamingJSON(input)
		if err != nil {
			t.Fatalf("StringifyStreamingJSON: %v", err)
		}
		if !json.Valid(encoded) {
			t.Fatalf("StringifyStreamingJSON produced invalid JSON %q", encoded)
		}
	})
}

// Tool-call arguments stream through ParseStreamingJSON on every delta; four
// megabytes of "[" used to recurse past Go's 1 GB stack limit, a fatal error
// no recover catches.
func TestParseStreamingJSONBoundsNesting(t *testing.T) {
	value := ParseStreamingJSON(strings.Repeat("[", 100_000))
	depth := 0
	for array, ok := value.([]any); ok; depth++ {
		if len(array) == 0 {
			break
		}
		array, ok = array[0].([]any)
	}
	if depth >= maxDepth {
		t.Fatalf("parsed %d nested arrays, want fewer than %d", depth, maxDepth)
	}
	if _, err := StringifyStreamingJSON(strings.Repeat(`{"a":`, 100_000)); err != nil {
		t.Fatal(err)
	}
}
