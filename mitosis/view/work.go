package view

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// tests is how many tests a command's output said passed and failed.
type tests struct{ passed, failed int }

// starts is where a shell command starts: the line's start, after a separator, or after a word
// that runs what follows, past any variables set for it.
const starts = `(?:^|[;&|(]\s*|\b(?:time|exec|then|do|run|npx|bunx|nice|env)\s+)(?:\w+=\S*\s+)*`

var (
	benchRun = regexp.MustCompile(starts + `(?:go test\b[^;&|\n]*\s-bench\b|cargo bench\b|(?:npm|pnpm|yarn|bun)(?: run)? bench\b|hyperfine\b|pytest\b[^;&|\n]*\s--benchmark)`)
	testRun  = regexp.MustCompile(starts + `(?:go test|cargo (?:test|nextest)|(?:npm|pnpm|yarn|bun|deno)(?: run)? test|pytest|vitest|jest|mocha|rspec|python3? -m (?:pytest|unittest)|make test|(?:swift|dotnet|mix|mvn|\S*gradlew?) test)\b`)
	counted  = regexp.MustCompile(`\b(\d+) (passed|failed|passing|failing)\b`)
	pytest   = regexp.MustCompile(`^\d+ [a-z]+(?:, \d+ [a-z]+)* in \d[\d.]*s\b`)
	mocha    = regexp.MustCompile(`^\d+ (?:passing|failing)\b`)
	cargo    = regexp.MustCompile(`^test result: \w+\. (\d+) passed; (\d+) failed`)
)

// runs is what a command runs, as far as its words say: "bench" for a benchmark, "test" for
// tests, "" for anything else.
func runs(command string) string {
	switch {
	case benchRun.MatchString(command):
		return "bench"
	case testRun.MatchString(command):
		return "test"
	}
	return ""
}

// tally is how many tests a command's output says passed and failed, as its runner summed them
// up: pytest's, Jest's or Vitest's, or Mocha's summary, or, from an output kept whole, cargo's
// result lines or go test's top-level results (an output cut to its tail would count only some
// of those). nil when it says none.
func tally(out string, whole bool) *tests {
	var summary, crates, gotest tests
	summed := false
	for line := range strings.Lines(slotANSI.ReplaceAllString(out, "")) {
		line = strings.TrimRight(line, " \t\r\n")
		s := strings.Trim(line, "= \t")
		switch {
		case strings.HasPrefix(line, "--- PASS: "):
			gotest.passed++
		case strings.HasPrefix(line, "--- FAIL: "):
			gotest.failed++
		case cargo.MatchString(s):
			m := cargo.FindStringSubmatch(s)
			passed, _ := strconv.Atoi(m[1])
			failed, _ := strconv.Atoi(m[2])
			crates.passed, crates.failed = crates.passed+passed, crates.failed+failed
		case mocha.MatchString(s):
			// "42 passing (1s)", then "1 failing" when some did.
			if t := counts(s); strings.Contains(s, "passing") {
				summary = t
			} else {
				summary.failed = t.failed
			}
			summed = true
		case strings.HasPrefix(s, "Tests:") || strings.HasPrefix(s, "Tests ") || pytest.MatchString(s):
			if t := counts(s); t.passed+t.failed > 0 {
				summary, summed = t, true
			}
		}
	}
	switch {
	case summed:
		return &summary
	case whole && crates.passed+crates.failed > 0:
		return &crates
	case whole && gotest.passed+gotest.failed > 0:
		return &gotest
	}
	return nil
}

func counts(line string) (t tests) {
	for _, m := range counted.FindAllStringSubmatch(line, -1) {
		n, _ := strconv.Atoi(m[1])
		if m[2] == "passed" || m[2] == "passing" {
			t.passed += n
		} else {
			t.failed += n
		}
	}
	return t
}

// clause is one part of a work line's sentence: a kind of step, how many there were, the
// distinct things they named, and the steps that named none.
type clause struct {
	kind    string
	n, anon int
	names   []string
}

// part is what a done step adds to its work line's sentence: its kind, and the file, command,
// pattern, page or tool it names.
func (it *item) part() (kind, name string) {
	if it.kind == "s" {
		return "thought", ""
	}
	switch strings.ToLower(cmp.Or(it.rawName, it.verb)) { // Claude Code names its tools Bash, Read…
	case "bash":
		if it.runs == "job" {
			return "job", cmp.Or(it.subject, it.target)
		}
		if it.runs != "" {
			return it.runs, ""
		}
		return "command", cmp.Or(it.subject, it.target)
	case "read":
		return "read", it.subject
	case "edit", "write", "multiedit", "notebookedit":
		return "edit", it.subject
	case "ls":
		return "list", it.subject
	case "grep", "find", "glob":
		return "search", it.subject
	case "web_search", "websearch":
		return "web", ""
	case "fetch_content", "webfetch":
		return "fetch", it.target
	case "subagent", "task", "agent":
		return "delegate", ""
	case "todo", "todowrite":
		return "tasks", ""
	case "ask_user_question", "askuserquestion":
		return "ask", ""
	}
	return "tool " + it.verb, it.verb
}

// did is a step's verb as its step list and timeline say it, in the work line's own words:
// read, edited, ran, searched… A tool the line doesn't know keeps its own name.
func (it *item) did() string {
	switch kind, _ := it.part(); kind {
	case "read", "thought":
		return kind
	case "edit":
		return "edited"
	case "list":
		return "listed"
	case "search", "web":
		return "searched"
	case "fetch":
		return "fetched"
	case "command", "test", "bench":
		return "ran"
	case "job":
		return "started"
	case "delegate":
		return "delegated"
	case "tasks":
		return "updated"
	case "ask":
		return "asked"
	}
	return it.verb
}

// doing is a live step's verb in the present, as the running pill and its process list say it:
// reading, editing, running… A tool the line doesn't know keeps its own name.
func (it *item) doing() string {
	switch kind, _ := it.part(); kind {
	case "read":
		return "reading"
	case "thought":
		return "thinking"
	case "edit":
		return "editing"
	case "list":
		return "listing"
	case "search", "web":
		return "searching"
	case "fetch":
		return "fetching"
	case "command", "test", "bench":
		return "running"
	case "job":
		return "starting"
	case "delegate":
		return "delegating"
	case "tasks":
		return "updating"
	case "ask":
		return "asking"
	}
	return it.verb
}

// say is a run's done steps as one sentence, in plain words, its clauses in the order their kinds
// first came: "Read 3 files, edited bucket.go, ran tests twice". It names the file, command or
// pattern when there was exactly one, and counts them otherwise. A thought counts only in a run
// of thoughts alone.
func say(done []*item) []Span {
	var clauses []*clause
	for _, it := range done {
		kind, name := it.part()
		i := slices.IndexFunc(clauses, func(c *clause) bool { return c.kind == kind })
		if i < 0 {
			clauses, i = append(clauses, &clause{kind: kind}), len(clauses)
		}
		c := clauses[i]
		c.n++
		switch {
		case name == "":
			c.anon++
		case !slices.Contains(c.names, name):
			c.names = append(c.names, name)
		}
	}
	if len(clauses) > 1 {
		clauses = slices.DeleteFunc(clauses, func(c *clause) bool { return c.kind == "thought" })
	}
	var out []Span
	for i, c := range clauses {
		if i > 0 {
			out = words(out, ", ")
		}
		for _, s := range c.words() {
			if s.Code {
				out = append(out, s)
			} else {
				out = words(out, s.Text)
			}
		}
	}
	if len(out) > 0 {
		r, n := utf8.DecodeRuneInString(out[0].Text)
		out[0].Text = string(unicode.ToUpper(r)) + out[0].Text[n:]
	}
	return out
}

// words adds plain text to a sentence, joining the plain text it ends with.
func words(out []Span, text string) []Span {
	if text == "" {
		return out
	}
	if n := len(out); n > 0 && !out[n-1].Code {
		out[n-1].Text += text
		return out
	}
	return append(out, Span{Text: text})
}

// longest is how long a command may be for a work line to name it rather than count it.
const longest = 64

func (c *clause) words() []Span {
	named := ""
	if len(c.names) == 1 && c.anon == 0 {
		named = c.names[0]
	}
	things := len(c.names) + c.anon
	naming := func(verb, name string) []Span { return []Span{{Text: verb + " "}, {Text: name, Code: true}} }
	plain := func(text string) []Span { return []Span{{Text: text}} }
	switch c.kind {
	case "read", "edit":
		verb := map[string]string{"read": "read", "edit": "edited"}[c.kind]
		if named != "" {
			return naming(verb, base(named))
		}
		return plain(verb + " " + count(things, "file"))
	case "list":
		if named != "" {
			return naming("listed", named)
		}
		return plain("listed " + count(things, "folder"))
	case "search":
		if c.n == 1 && named != "" {
			return naming("searched for", named)
		}
		return plain("searched" + times(c.n))
	case "fetch":
		if c.n == 1 && named != "" {
			return naming("fetched", named)
		}
		return plain("fetched " + count(c.n, "page"))
	case "command":
		if c.n == 1 && named != "" && !strings.Contains(named, "\n") && utf8.RuneCountInString(named) <= longest {
			return naming("ran", named)
		}
		return plain("ran " + count(c.n, "command"))
	case "job":
		if c.n == 1 && named != "" && !strings.Contains(named, "\n") && utf8.RuneCountInString(named) <= longest {
			return append(naming("started", named), Span{Text: " in the background"})
		}
		return plain("started " + count(c.n, "background job"))
	case "test":
		return plain("ran tests" + times(c.n))
	case "bench":
		return plain("ran the benchmark" + times(c.n))
	case "web":
		return plain("searched the web" + times(c.n))
	case "delegate":
		return plain("delegated " + count(c.n, "task"))
	case "tasks":
		return plain("updated the task list" + times(c.n))
	case "ask":
		if c.n == 1 {
			return plain("asked you a question")
		}
		return plain("asked you " + count(c.n, "question"))
	case "thought":
		return plain("thought" + times(c.n))
	}
	if named == "" {
		return plain("used " + count(c.n, "tool"))
	}
	return append(naming("used", named), Span{Text: times(c.n)})
}

// count is "1 file", "3 files".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// times is how often something happened, said after it: "", " twice", " 3 times".
func times(n int) string {
	switch n {
	case 1:
		return ""
	case 2:
		return " twice"
	}
	return fmt.Sprintf(" %d times", n)
}
