package view

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// spoken is a run's sentence as plain text.
func spokenText(say []Span) string {
	var b strings.Builder
	for _, s := range say {
		b.WriteString(s.Text)
	}
	return b.String()
}

// A command sent to the background says it started, the job is named by that command, its end
// reads in plain words, and while it runs after the answer the conversation waits.
func TestABackgroundJobReadsAsWhatItIs(t *testing.T) {
	a := &App{self: "me", o: Options{Name: "this computer"}}
	a.machines = []*machine{{id: "me", state: "connected"}}
	w := &tab{a: a, Tab: Tab{ID: "w", Peer: "me", Busy: true, CWD: "/home/u/api"}, session: "w"}
	applied(&w.tr,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":{"role":"user","content":"run the e2e suite","timestamp":1000}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"j","name":"bash","arguments":{"command":"make e2e","run_in_background":true}}],"stopReason":"toolUse","timestamp":1100}}`,
		`{"type":"tool_execution_start","toolCallId":"j","toolName":"bash","args":{"command":"make e2e"}}`,
		`{"type":"message_end","message":{"role":"toolResult","toolCallId":"j","toolName":"bash","content":[{"type":"text","text":"Started background job 1 (pid 4242). Output: /tmp/orb-jobs-x/1.log. A message reports when it ends, so keep working rather than wait or poll; stop it with stop_job."}],"timestamp":1200}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"It runs; I'll tell you when it ends."}],"stopReason":"stop","timestamp":1300}}`,
		`{"type":"agent_end"}`,
	)
	w.Busy = false
	wire, _ := json.Marshal([]activityWireRecord{{ID: "1", Source: "Orb", Kind: "process", Title: "Bash #1 · make", State: "running", Started: 1150}})
	w.activityProcs, _ = extractActivityProcesses([]Slot{{Key: "widget:activity", Lines: []string{activitySlotPrefix + string(wire)}}})
	a.tabs = []*tab{w}

	rows, _ := w.tr.rows()
	var run Row
	for _, r := range rows {
		if r.Kind == "run" {
			run = r
		}
	}
	if got := spokenText(run.Say); got != "Started make e2e in the background" {
		t.Fatalf("the run says %q", got)
	}
	if run.Actions[0].Did != "started" || strings.Contains(run.Actions[0].Result, "/tmp/") {
		t.Fatalf("the step: %+v", run.Actions[0])
	}
	s := a.state()
	if !s.Tabs[0].Waiting || len(s.Tabs[0].Processes) != 1 || s.Tabs[0].Processes[0].Verb != "job" || s.Tabs[0].Processes[0].Target != "make e2e" {
		t.Fatalf("waiting %v on %+v", s.Tabs[0].Waiting, s.Tabs[0].Processes)
	}

	applied(&w.tr, `{"type":"message_end","message":{"role":"custom","customType":"job","display":true,"content":"Job 1 (make e2e) exited with code 0 after 41s. Output: /tmp/orb-jobs-x/1.log\nLast lines:\nok  ./internal/gateway\ne2e: 38 passed\n","timestamp":5000}}`)
	rows, _ = w.tr.rows()
	note := rows[len(rows)-1]
	if note.Kind != "note" || note.Text != "make e2e · done after 41s · e2e: 38 passed" || note.Alarm {
		t.Fatalf("the job's end reads %+v", note)
	}
	if said, failed, ok := jobNote("Job 2 (go test ./...) exited with code 1 after 3s. Output: /tmp/x/2.log"); !ok || !failed || said != "go test ./... · exit 1 after 3s" {
		t.Fatalf("a failed job reads %q %v %v", said, failed, ok)
	}
}

// A step a stopped run cut short says it stopped; it is not a failure.
func TestAStoppedStepIsNotAFailure(t *testing.T) {
	tr := replayed(`{"role":"user","content":"go","timestamp":1}`)
	applied(&tr,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"s","name":"bash","arguments":{"command":"sleep 30"}}],"stopReason":"toolUse","timestamp":2}}`,
		`{"type":"tool_execution_start","toolCallId":"s","toolName":"bash","args":{"command":"sleep 30"}}`,
		`{"type":"message_end","message":{"role":"toolResult","toolCallId":"s","toolName":"bash","isError":true,"content":[{"type":"text","text":"Command aborted"}],"timestamp":3}}`,
	)
	rows, _ := tr.rows()
	for _, r := range rows {
		if r.Kind == "run" && (r.Failed != 0 || r.Open || r.Actions[0].Failed || r.Actions[0].Result != "stopped") {
			t.Fatalf("a stopped step reads as failed: %+v", r)
		}
	}
}

// Titles from what someone wrote end at a word, with an ellipsis.
func TestTitlesEndAtAWord(t *testing.T) {
	for in, want := range map[string]string{
		"How does the token bucket in limiter.go work, and why": "How does the token bucket in limiter.go work…",
		"Short one":                  "Short one",
		"Build the release.":         "Build the release",
		"Wait for it...":             "Wait for it...",
		"Fix it\nwith details below": "Fix it",
		"Supercalifragilisticexpialidocious-and-even-longer-word-here-ok": "Supercalifragilisticexpialidocious-and-even-long…",
	} {
		if got := headline(in, 48); got != want {
			t.Errorf("headline(%q) = %q, want %q", in, got, want)
		}
	}
}

// A conversation still named after its folder takes its first message's words as soon as it
// has one, mid-run included; one its Orb named keeps its name.
func TestAFolderTitleGivesWayToTheFirstMessage(t *testing.T) {
	a := &App{self: "me", o: Options{Name: "this computer"}}
	a.machines = []*machine{{id: "me", state: "connected"}}
	w := &tab{a: a, Tab: Tab{ID: "w", Peer: "me", Busy: true, Title: "004", CWD: "/home/u/004"}, session: "w"}
	n := &tab{a: a, Tab: Tab{ID: "n", Peer: "me", Title: "004", CWD: "/home/u/004"}, session: "n", named: true}
	for _, x := range []*tab{w, n} {
		applied(&x.tr, `{"type":"agent_start"}`, `{"type":"message_end","message":{"role":"user","content":"Make the bucket lock-free","timestamp":1}}`)
	}
	a.tabs = []*tab{w, n}
	s := a.state()
	if s.Tabs[0].Title != "Make the bucket lock-free" || s.Tabs[1].Title != "004" {
		t.Fatalf("titles %q and %q", s.Tabs[0].Title, s.Tabs[1].Title)
	}
}

// A run a job's end starts is dated by that message, so its clock runs as any run's.
func TestARunAJobStartsHasItsStart(t *testing.T) {
	tr := replayed(`{"role":"user","content":"go","timestamp":1}`, `{"role":"assistant","content":[{"type":"text","text":"started"}],"stopReason":"stop","timestamp":2}`)
	applied(&tr,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":{"role":"custom","customType":"job","display":true,"content":"Job 1 (make e2e) exited with code 0 after 41s. Output: /tmp/x/1.log","timestamp":5000}}`,
	)
	if !tr.going || tr.since != 5000 {
		t.Fatalf("going %v since %d", tr.going, tr.since)
	}
}

// While an answer streams, what it opened and has not closed draws closed.
func TestAStreamingAnswerNeverShowsItsMarks(t *testing.T) {
	for in, want := range map[string]string{
		"1. **Burst is cappe":             "1. **Burst is cappe**",
		"Done.\n\nSee **":                 "Done.\n\nSee ",
		"Use `go test":                    "Use `go test`",
		"Run `a ** b` and **then":         "Run `a ** b` and **then**",
		"**One** and **two** closed":      "**One** and **two** closed",
		"```go\nx := **y\n":               "```go\nx := **y\n",
		"Old **bold** para\n\nNew ~~gone": "Old **bold** para\n\nNew ~~gone~~",
	} {
		if got := closeOpen(in); got != want {
			t.Errorf("closeOpen(%q) = %q, want %q", in, got, want)
		}
	}
}

// A window that starts mid-conversation never renames it after the message it opens with.
func TestAReopenedWindowKeepsTheTitle(t *testing.T) {
	w := &tab{Tab: Tab{Title: "Question 1 about the limiter?", Earlier: true}}
	w.tr = replayed(`{"role":"user","content":"Question 5 about the limiter?","timestamp":9}`)
	if got := w.firstLine(); got != "" {
		t.Fatalf("a later window gave the title %q", got)
	}
	w.Earlier = false
	if got := w.firstLine(); got != "Question 5 about the limiter?" {
		t.Fatalf("from the start: %q", got)
	}
}

// Once it answered with nothing left under way, the app sees the run at rest, not "thinking".
func TestAnAnsweredRunIsShownAtRest(t *testing.T) {
	a := &App{self: "me", o: Options{Name: "this computer"}}
	a.machines = []*machine{{id: "me", state: "connected"}}
	w := &tab{a: a, Tab: Tab{ID: "w", Peer: "me", Busy: true}, session: "w"}
	applied(&w.tr,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":{"role":"user","content":"hi","timestamp":1}}`,
	)
	a.tabs = []*tab{w}
	if !a.state().Tabs[0].Busy {
		t.Fatal("a run under way shows at rest")
	}
	applied(&w.tr, `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"hello"}],"stopReason":"stop","timestamp":2}}`)
	if a.state().Tabs[0].Busy || !w.Busy {
		t.Fatalf("after the answer: shown busy %v, held busy %v", a.state().Tabs[0].Busy, w.Busy)
	}
}

// A message the Orb echoes trimmed or with other line endings is still this side's.
func TestYourMessageEchoedDifferentlyIsStillYours(t *testing.T) {
	tr := transcript{}
	tr.sent = append(tr.sent, "fix the gateway\r\nand the tests  \n")
	applied(&tr, `{"type":"message_end","message":{"role":"user","content":"fix the gateway\nand the tests","timestamp":1}}`)
	rows, _ := tr.rows()
	if len(rows) != 1 || rows[0].Via != "" || len(tr.sent) != 0 {
		t.Fatalf("your message came back as %+v (sent left %v)", rows, tr.sent)
	}
	applied(&tr, `{"type":"message_end","message":{"role":"user","content":"from the phone","timestamp":2}}`)
	if rows, _ = tr.rows(); rows[len(rows)-1].Via != "mitosis" {
		t.Fatalf("a message from elsewhere reads as yours: %+v", rows[len(rows)-1])
	}
}

// Home lists the last 30 days, and what is under way or unread whatever its age; the rest is
// counted, shown a page at a time on request, and found by search.
func TestHomeListsAMonthAndTheRestOnRequest(t *testing.T) {
	now := time.Now()
	old := now.AddDate(0, 0, -45).UnixMilli()
	var entries []Entry
	entries = append(entries,
		Entry{Key: "t:me|fresh", Title: "Fresh", Modified: now.UnixMilli()},
		Entry{Key: "t:me|asks", Title: "Old but asking", Modified: old, Asks: true},
		Entry{Key: "t:me|unread", Title: "Old but unread", Modified: old, Unread: 1},
		Entry{Key: "i:run", Title: "Running, undated"},
	)
	for i := range 150 {
		entries = append(entries, Entry{Key: fmt.Sprintf("t:me|o%d", i), Title: fmt.Sprintf("Old ledger %d", i), Modified: old - int64(i)})
	}
	shown, hidden := homeWindow(entries, now, 0)
	if len(shown) != 4 || hidden != 150 {
		t.Fatalf("shown %d, hidden %d", len(shown), hidden)
	}
	if shown, hidden = homeWindow(entries, now, olderPage); len(shown) != 4+olderPage || hidden != 50 {
		t.Fatalf("with a page more: shown %d, hidden %d", len(shown), hidden)
	}
	if found := search(entries, "ledger 149", 50); len(found) != 1 || found[0].Key != "t:me|o149" {
		t.Fatalf("search found %+v", found)
	}
}

// A failure keeps the words a plain-text error gives after its status, as it does a JSON one's.
func TestFailuresKeepTheirWords(t *testing.T) {
	for in, want := range map[string]string{
		"401 invalid api key":                      "401 · invalid api key",
		`429 {"error":{"message":"rate limited"}}`: "429 · rate limited",
		`500 {"error":{}}`:                         "500",
		"connection reset by peer":                 "connection reset by peer",
	} {
		if got := errorText(in); got != want {
			t.Errorf("errorText(%q) = %q, want %q", in, got, want)
		}
	}
}

// An Orb that does not say how long a step took still gives the timeline its length, as seen here.
func TestAStepWithoutADurationIsTimedHere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var tr transcript
		tr.apply(json.RawMessage(`{"type":"tool_execution_start","toolCallId":"a","toolName":"bash","args":{"command":"make"}}`))
		synctest.Sleep(3 * time.Second)
		tr.apply(json.RawMessage(`{"type":"tool_execution_end","toolCallId":"a","result":{"content":[]}}`))
		// Both ends read at once say nothing of its length.
		tr.apply(json.RawMessage(`{"type":"tool_execution_start","toolCallId":"b","toolName":"bash","args":{"command":"ls"}}`))
		tr.apply(json.RawMessage(`{"type":"tool_execution_end","toolCallId":"b","result":{"content":[]}}`))
		rows, _ := tr.rows()
		if a := rows[0].Actions; len(a) != 2 || a[0].MS == nil || *a[0].MS != 3000 || a[1].MS != nil {
			t.Fatalf("%+v", a)
		}
	})
}
