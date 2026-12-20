package view

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// sentence is a work line as one string, what it names in backticks.
func sentence(spans []Span) string {
	var b strings.Builder
	for _, s := range spans {
		if s.Code {
			b.WriteString("`" + s.Text + "`")
		} else {
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

func call(id, name string, args map[string]any) string {
	b, _ := json.Marshal(map[string]any{"type": "toolCall", "id": id, "name": name, "arguments": args})
	return string(b)
}

// calling is an answer that says text, when any, and calls tools; ms is how long it took, 0 when
// its Orb did not time it.
func calling(text string, ms int64, calls ...string) string {
	parts := calls
	if text != "" {
		b, _ := json.Marshal(map[string]string{"type": "text", "text": text})
		parts = append([]string{string(b)}, calls...)
	}
	timed := ""
	if ms > 0 {
		timed = fmt.Sprintf(`,"durationMs":%d`, ms)
	}
	return fmt.Sprintf(`{"role":"assistant","content":[%s],"stopReason":"toolUse"%s}`, strings.Join(parts, ","), timed)
}

func returned(id, text string, failed bool, ms int64) string {
	m := map[string]any{"role": "toolResult", "toolCallId": id, "isError": failed, "content": []map[string]string{{"type": "text", "text": text}}}
	if ms > 0 {
		m["durationMs"] = ms
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func runsOf(rows []Row) (out []Row) {
	for _, r := range rows {
		if r.Kind == "run" {
			out = append(out, r)
		}
	}
	return out
}

// A turn's consecutive steps make one work line where they happened: prose between steps splits
// them, so a turn alternating prose and tools keeps its order.
func TestWorkGroupsKeepTheirPlaceInTheTurn(t *testing.T) {
	tr := replayed(
		`{"role":"user","content":"make it lock-free"}`,
		calling("", 0, call("r1", "read", map[string]any{"path": "a.go"}), call("r2", "read", map[string]any{"path": "b.go"})),
		returned("r1", "one", false, 600),
		returned("r2", "two", false, 400),
		calling("Packed both into one word.", 0, call("b1", "bash", map[string]any{"command": "go test -bench . ./internal/ratelimit"})),
		returned("b1", "ok", false, 4100),
		`{"role":"assistant","content":[{"type":"text","text":"p99 went down."}],"stopReason":"stop"}`,
	)
	rows, _ := tr.rows()
	var kinds []string
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
	}
	if got := strings.Join(kinds, " "); got != "you run md run md" {
		t.Fatalf("rows = %s", got)
	}
	if sentence(rows[1].Say) != "Read 2 files" || len(rows[1].Actions) != 2 || rows[1].MS != 1000 {
		t.Fatalf("first group = %+v", rows[1])
	}
	if sentence(rows[3].Say) != "Ran the benchmark" || len(rows[3].Actions) != 1 || rows[3].MS != 4100 {
		t.Fatalf("second group = %+v", rows[3])
	}
}

// The line names what matters in plain words, built once here: a file or command when there is
// exactly one (marked, for the machine's face), counts otherwise, and a run of tests or a
// benchmark only when its command says so.
func TestWorkLineSentence(t *testing.T) {
	read := func(id, path string) string { return call(id, "read", map[string]any{"path": path}) }
	bash := func(id, command string) string { return call(id, "bash", map[string]any{"command": command}) }
	cases := []struct {
		name     string
		calls    []string
		sentence string
	}{
		{"one file", []string{read("a", "internal/ratelimit/bucket.go")}, "Read `bucket.go`"},
		{"the same file twice", []string{read("a", "bucket.go"), read("b", "bucket.go")}, "Read `bucket.go`"},
		{"three files", []string{read("a", "a.go"), read("b", "b.go"), read("c", "c.go")}, "Read 3 files"},
		{"one command", []string{bash("a", "jq '.items | length' data.json")}, "Ran `jq '.items | length' data.json`"},
		{"a command too long to name", []string{bash("a", "find . -name '*.go' -newer go.mod -exec grep -l 'tryConsume' {} + | xargs wc -l")}, "Ran 1 command"},
		{"two commands", []string{bash("a", "go vet ./..."), bash("b", "git status")}, "Ran 2 commands"},
		{"a benchmark", []string{bash("a", "cd api && go test -run '^$' -bench . -benchmem ./internal/ratelimit")}, "Ran the benchmark"},
		{"benchmem alone is no benchmark", []string{bash("a", "go test -benchmem ./internal/ratelimit")}, "Ran tests"},
		{"tests named nowhere but in an argument", []string{bash("a", "grep -rn 'go test' Makefile")}, "Ran `grep -rn 'go test' Makefile`"},
		{"mixed", []string{
			read("a", "internal/ratelimit/bucket.go"), read("b", "internal/ratelimit/bucket_test.go"), read("c", "internal/ratelimit/limiter.go"),
			call("d", "edit", map[string]any{"path": "internal/ratelimit/bucket.go"}),
			bash("e", "go test ./internal/ratelimit"), bash("f", "GOFLAGS=-race go test ./internal/ratelimit"),
		}, "Read 3 files, edited `bucket.go`, ran tests twice"},
		{"search, web and tools", []string{
			call("a", "grep", map[string]any{"pattern": "tryConsume", "path": "internal"}),
			call("b", "web_search", map[string]any{"query": "lock-free token bucket"}),
			call("c", "web_search", map[string]any{"query": "atomic CAS"}),
			call("d", "fetch_content", map[string]any{"url": "https://go.dev/ref/mem"}),
			call("e", "mcp__docs__lookup", map[string]any{"q": "x"}),
		}, "Searched for `tryConsume`, searched the web twice, fetched `https://go.dev/ref/mem`, used `docs · lookup`"},
		{"Claude Code's names", []string{
			call("a", "Bash", map[string]any{"command": "pytest -q"}), call("b", "Write", map[string]any{"file_path": "/src/app.py"}),
		}, "Ran tests, edited `app.py`"},
	}
	for _, c := range cases {
		messages := []string{calling("", 0, c.calls...)}
		for i := range c.calls {
			messages = append(messages, returned(string(rune('a'+i)), "ok", false, 0))
		}
		tr := replayed(messages...)
		rows, _ := tr.rows()
		if got := sentence(rows[0].Say); got != c.sentence {
			t.Errorf("%s: %q, want %q", c.name, got, c.sentence)
		}
	}
}

// A thought is a step like any other, timed by the answer that held it when that answer wrote no
// prose; alone, it is what its line says.
func TestThoughtIsAStep(t *testing.T) {
	tr := replayed(
		`{"role":"assistant","content":[{"type":"thinking","thinking":"**Reading the bucket**\nfirst"},`+call("r", "read", map[string]any{"path": "a.go"})+`],"stopReason":"toolUse","durationMs":8000}`,
		returned("r", "x", false, 600),
		`{"role":"assistant","content":[{"type":"thinking","thinking":"done"},{"type":"text","text":"Here."}],"stopReason":"stop","durationMs":3000}`,
	)
	rows, _ := tr.rows()
	run := rows[0]
	if len(run.Actions) != 3 || run.Actions[0].Verb != "thought" || run.Actions[0].Target != "Reading the bucket" || run.Actions[0].MS == nil || *run.Actions[0].MS != 8000 {
		t.Fatalf("thought step = %+v", run.Actions)
	}
	// The answer that wrote prose took its time writing too: its thought is not timed.
	if last := run.Actions[2]; last.Verb != "thought" || last.MS != nil || last.Result != "" {
		t.Fatalf("thought before prose = %+v", last)
	}
	if sentence(run.Say) != "Read `a.go`" || run.MS != 8600 {
		t.Fatalf("line = %q %d", sentence(run.Say), run.MS)
	}
	if run.Actions[0].Did != "thought" || run.Actions[1].Did != "read" {
		t.Fatalf("step verbs = %q %q", run.Actions[0].Did, run.Actions[1].Did)
	}
	alone := replayed(`{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"Yes."}],"stopReason":"stop"}`)
	rows, _ = alone.rows()
	if sentence(rows[0].Say) != "Thought" || rows[0].MS != 0 {
		t.Fatalf("a thought alone = %+v", rows[0])
	}
}

// What a test runner summed up is the line's outcome, from the last test run in the group; a
// failed step opens the line by itself, even one a later run made good.
func TestWorkLineOutcomeAndFailureOpensIt(t *testing.T) {
	passing := strings.Repeat("--- PASS: TestBucket (0.00s)\n", 42) + "PASS\nok  \tacme/internal/ratelimit\t0.41s\n"
	tr := replayed(
		calling("", 0,
			call("a", "bash", map[string]any{"command": "go test ./internal/ratelimit"}),
			call("b", "edit", map[string]any{"path": "internal/ratelimit/bucket.go"}),
			call("c", "bash", map[string]any{"command": "go test -v ./internal/ratelimit"})),
		returned("a", "--- FAIL: TestRefill (0.00s)\n    bucket_test.go:31: got 3\nFAIL\nFAIL\tacme/internal/ratelimit\t0.02s\nCommand exited with code 1", true, 1800),
		returned("b", "ok", false, 0),
		returned("c", passing, false, 9600),
	)
	rows, _ := tr.rows()
	run := rows[0]
	if sentence(run.Say) != "Ran tests twice, edited `bucket.go`" || run.Passed != 42 || run.Failed != 0 || !run.Open {
		t.Fatalf("line = %q passed %d failed %d open %v", sentence(run.Say), run.Passed, run.Failed, run.Open)
	}
	// The edit was not timed: a total would fall short, so there is none.
	if run.MS != 0 {
		t.Fatalf("ms = %d", run.MS)
	}
	if a := run.Actions; a[0].Did != "ran" || a[1].Did != "edited" || a[2].Did != "ran" {
		t.Fatalf("step verbs = %+v", a)
	}

	failing := replayed(
		calling("", 0, call("a", "bash", map[string]any{"command": "go test ./..."})),
		returned("a", "--- FAIL: TestRefill (0.00s)\n--- FAIL: TestBurst (0.00s)\nFAIL\nCommand exited with code 1", true, 2000),
	)
	rows, _ = failing.rows()
	if run := rows[0]; sentence(run.Say) != "Ran tests" || run.Passed != 0 || run.Failed != 2 || !run.Open || run.MS != 2000 {
		t.Fatalf("failing tests = %+v", run)
	}

	// No runner summed anything up: the steps that failed are the line's failures.
	broken := replayed(
		calling("", 0, call("a", "bash", map[string]any{"command": "jq '.rows[] | .id' big.json"})),
		returned("a", "jq: error (at big.json:12480): Cannot index string with \"id\"\nCommand exited with code 5", true, 300),
	)
	rows, _ = broken.rows()
	if run := rows[0]; sentence(run.Say) != "Ran `jq '.rows[] | .id' big.json`" || run.Failed != 1 || run.Passed != 0 || !run.Open || run.Actions[0].Result != "exit 5" {
		t.Fatalf("failed command = %+v", run)
	}

	fine := replayed(calling("", 0, call("a", "read", map[string]any{"path": "a.go"})), returned("a", "x", false, 100))
	rows, _ = fine.rows()
	if run := rows[0]; run.Open || run.Failed != 0 {
		t.Fatalf("nothing failed = %+v", run)
	}
}

// Running, the line says only what is done: the step under way is the running pill's, with when it
// started for its timeline.
func TestRunningGroup(t *testing.T) {
	var tr transcript
	applied(&tr,
		`{"type":"agent_start"}`,
		`{"type":"message_start","message":{"role":"user","content":"benchmark it"}}`,
		`{"type":"message_end","message":{"role":"user","content":"benchmark it"}}`,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_end","message":`+calling("", 1200, call("r", "read", map[string]any{"path": "internal/gateway/gateway.go"}), call("b", "bash", map[string]any{"command": "go test -race ./internal/gateway"}))+`}`,
		`{"type":"tool_execution_start","toolCallId":"r","toolName":"read","args":{"path":"internal/gateway/gateway.go"}}`,
		`{"type":"tool_execution_end","toolCallId":"r","toolName":"read","result":{"content":[{"type":"text","text":"package gateway"}]},"durationMs":600}`,
		`{"type":"tool_execution_start","toolCallId":"b","toolName":"bash","args":{"command":"go test -race ./internal/gateway"}}`,
		`{"type":"tool_execution_update","toolCallId":"b","partialResult":{"content":[{"type":"text","text":"--- PASS: TestA (0.00s)\n"}]}}`,
	)
	rows, _ := tr.rows()
	run := runsOf(rows)[0]
	if !run.Live || run.Now != "go test -race ./internal/gateway" || sentence(run.Say) != "Read `gateway.go`" {
		t.Fatalf("running line = %+v", run)
	}
	if run.MS != 600 || run.Passed != 0 || run.Open {
		t.Fatalf("running line counts only what finished: %+v", run)
	}
	if b := run.Actions[1]; !b.Live || b.Started == 0 || b.MS != nil {
		t.Fatalf("running step = %+v", b)
	}

	applied(&tr,
		`{"type":"tool_execution_end","toolCallId":"b","toolName":"bash","result":{"content":[{"type":"text","text":"--- PASS: TestA (0.00s)\n--- PASS: TestB (0.00s)\nok"}]},"durationMs":4100}`,
		`{"type":"agent_end"}`,
	)
	rows, _ = tr.rows()
	run = runsOf(rows)[0]
	if run.Live || run.Now != "" || sentence(run.Say) != "Read `gateway.go`, ran tests" || run.Passed != 2 || run.MS != 4700 {
		t.Fatalf("finished line = %+v", run)
	}
}

func TestTally(t *testing.T) {
	cases := []struct {
		name, out string
		whole     bool
		want      *tests
	}{
		{"pytest", "....F\n=========== 1 failed, 41 passed, 2 warnings in 1.23s ===========\n", true, &tests{41, 1}},
		{"pytest quiet", "42 passed in 0.12s\n", false, &tests{42, 0}},
		{"jest", "Test Suites: 1 failed, 3 passed, 4 total\nTests:       2 failed, 40 passed, 42 total\n", false, &tests{40, 2}},
		{"vitest in colour", "\x1b[2m Test Files \x1b[22m 3 passed (3)\n\x1b[2m      Tests \x1b[22m \x1b[32m42 passed\x1b[39m (42)\n", false, &tests{42, 0}},
		{"mocha", "  41 passing (2s)\n  1 failing\n", false, &tests{41, 1}},
		{"cargo", "test result: ok. 40 passed; 0 failed; 0 ignored\n\ntest result: FAILED. 1 passed; 1 failed; 0 ignored\n", true, &tests{41, 1}},
		{"go -v", "=== RUN   TestA\n--- PASS: TestA (0.00s)\n    --- PASS: TestA/sub (0.00s)\n--- FAIL: TestB (0.01s)\nFAIL\n", true, &tests{1, 1}},
		{"go, cut to its tail", "--- PASS: TestY (0.00s)\n--- PASS: TestZ (0.00s)\nPASS\n", false, nil},
		{"go, without -v", "ok  \tacme/internal/ratelimit\t0.41s\n", true, nil},
		{"pytest collection error", "1 error in 0.30s\n", true, nil},
		{"not tests", "3 files in 2s\nall good\n", true, nil},
	}
	for _, c := range cases {
		got := tally(c.out, c.whole)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A bash result its tool cut to its tail sums up only what a summary line says.
func TestCutOutputCountsNoLines(t *testing.T) {
	tr := replayed(
		calling("", 0, call("a", "bash", map[string]any{"command": "go test -v ./..."})),
		`{"role":"toolResult","toolCallId":"a","content":[{"type":"text","text":"--- PASS: TestY (0.00s)\nok\n\n[Showing lines 1800-2000 of 2000. Full output: /tmp/x]"}],"details":{"truncation":{"truncated":true}},"durationMs":5000}`,
	)
	rows, _ := tr.rows()
	if run := rows[0]; sentence(run.Say) != "Ran tests" || run.Passed != 0 || run.Failed != 0 {
		t.Fatalf("cut output = %+v", run)
	}
}
