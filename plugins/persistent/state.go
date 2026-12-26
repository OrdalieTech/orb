package persistent

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// StateEntryType is the session custom entry type holding a snapshot of the run.
	StateEntryType = "persistent:state"

	defaultMaxRounds         = 50
	defaultMaxMinutes        = 120
	defaultMaxTokens         = 5_000_000
	defaultMaxErrors         = 3
	defaultVerifyTimeoutSecs = 180
	maxAllowedRounds         = 500
	maxAllowedMinutes        = 1440
	minAllowedTokens         = 1_000
	maxAllowedTokens         = 1_000_000_000

	roundLimit = "round-limit"
	timeLimit  = "time-limit"
	tokenLimit = "token-limit"
)

// Status describes the lifecycle state of a persistent run.
type Status string

const (
	StatusIdle    Status = "idle"
	StatusActive  Status = "active"
	StatusPaused  Status = "paused"
	StatusDone    Status = "done"
	StatusStopped Status = "stopped"
)

// Config holds the defaults of settings.plugins.persistent.
type Config struct {
	DefaultMaxRounds     int
	DefaultMaxMinutes    int
	DefaultMaxTokens     int
	MaxConsecutiveErrors int
	VerifyTimeoutSeconds int
}

// FromSettings reads settings.plugins.persistent. A value it cannot take is reported and keeps its
// default; the others still apply.
func FromSettings(raw map[string]any) (Config, error) {
	cfg := Config{defaultMaxRounds, defaultMaxMinutes, defaultMaxTokens, defaultMaxErrors, defaultVerifyTimeoutSecs}
	var problems []error
	for _, setting := range []struct {
		key      string
		min, max int
		value    *int
	}{
		{"defaultMaxRounds", 1, maxAllowedRounds, &cfg.DefaultMaxRounds},
		{"defaultMaxMinutes", 1, maxAllowedMinutes, &cfg.DefaultMaxMinutes},
		{"defaultMaxTokens", minAllowedTokens, maxAllowedTokens, &cfg.DefaultMaxTokens},
		{"maxConsecutiveErrors", 1, 20, &cfg.MaxConsecutiveErrors},
		{"verifyTimeoutSeconds", 5, 1800, &cfg.VerifyTimeoutSeconds},
	} {
		value := raw[setting.key]
		if value == nil {
			continue
		}
		var n int
		encoded, err := json.Marshal(value)
		if err == nil {
			err = json.Unmarshal(encoded, &n)
		}
		if err != nil || n < setting.min || n > setting.max {
			problems = append(problems, fmt.Errorf("persistent.%s is an integer between %d and %d", setting.key, setting.min, setting.max))
			continue
		}
		*setting.value = n
	}
	return cfg, errors.Join(problems...)
}

// VerificationResult records the outcome of the operator's verification command.
type VerificationResult struct {
	Passed   bool   `json:"passed"`
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output"`
}

// RunState is a session's persistent run, saved whole in its journal.
type RunState struct {
	Version          int                 `json:"version"`
	Objective        string              `json:"objective"`
	Status           Status              `json:"status"`
	Reason           string              `json:"reason,omitempty"`
	Summary          string              `json:"summary,omitempty"`
	Rounds           int                 `json:"rounds"`
	MaxRounds        int                 `json:"maxRounds"`
	Elapsed          time.Duration       `json:"elapsed"` // time spent active: a paused run spends none
	MaxMinutes       int                 `json:"maxMinutes"`
	Tokens           int64               `json:"tokens"` // tokens used, those read from the provider's cache aside
	MaxTokens        int64               `json:"maxTokens"`
	VerifyCommand    string              `json:"verifyCommand,omitempty"`
	VerifyCwd        string              `json:"verifyCwd,omitempty"`
	LastVerification *VerificationResult `json:"lastVerification,omitempty"`
}

func newState(cfg Config) RunState {
	return RunState{Version: 1, Status: StatusIdle, MaxRounds: cfg.DefaultMaxRounds, MaxMinutes: cfg.DefaultMaxMinutes, MaxTokens: int64(cfg.DefaultMaxTokens)}
}

// restoreState reads a saved run. One that was active belongs to a process that is gone: it comes
// back paused, for the user to resume.
func restoreState(raw json.RawMessage, cfg Config) RunState {
	state := newState(cfg)
	if json.Unmarshal(raw, &state) != nil || state.Version != 1 {
		return newState(cfg)
	}
	state.Rounds, state.Elapsed, state.Tokens = max(0, state.Rounds), max(0, state.Elapsed), max(0, state.Tokens)
	state.MaxRounds = min(max(1, state.MaxRounds), maxAllowedRounds)
	state.MaxMinutes = min(max(1, state.MaxMinutes), maxAllowedMinutes)
	state.MaxTokens = min(max(1, state.MaxTokens), maxAllowedTokens)
	if state.Status == StatusActive {
		state.Status, state.Reason = StatusPaused, "restarted"
	}
	return state
}

type gate struct{ command, cwd string }

func (s RunState) gate() gate { return gate{s.VerifyCommand, s.VerifyCwd} }

func (s RunState) timeLeft() time.Duration {
	return max(0, time.Duration(s.MaxMinutes)*time.Minute-s.Elapsed)
}

// overBudget names the budget that ends even a round under way, if one is spent.
func (s RunState) overBudget() string {
	switch {
	case s.timeLeft() == 0:
		return timeLimit
	case s.Tokens >= s.MaxTokens:
		return tokenLimit
	}
	return ""
}

// spent names the budget that leaves no room for another round, if one is.
func (s RunState) spent() string {
	if s.Rounds >= s.MaxRounds {
		return roundLimit
	}
	return s.overBudget()
}

const endings = "- Objective achieved and verified: call `persistent_finish` with a short summary of what was done and how it was verified. Make it your last action: the run is over once it succeeds.\n" +
	"- Blocked on a user decision: call `persistent_stop` with the reason and ask the user.\n" +
	"- Waiting on an external job (CI, build, deploy): call `persistent_wait` with seconds and reason.\n" +
	"- Need to pause for the user: call `persistent_pause` with the reason.\n" +
	"- Otherwise: end normally and the next round starts automatically.\n"

// round is what the transcript shows of a round the run opens.
func (s RunState) round() string {
	return fmt.Sprintf("Persistent mode: round %d of %d", s.Rounds, s.MaxRounds)
}

// guidance goes, hidden, with whatever opens a turn while the run is active.
func (s RunState) guidance() string {
	var b strings.Builder
	fmt.Fprintf(&b, "<persistent_mode>\nYou work autonomously, round after round, on this objective: %q\nRound: %d/%d\nElapsed: %dm of a %dm budget\n", s.Objective, s.Rounds, s.MaxRounds, int(s.Elapsed.Minutes()), s.MaxMinutes)
	if s.VerifyCommand != "" {
		fmt.Fprintf(&b, "Operator verification gate: %q\nFinishing runs this operator command and only completes if it exits 0. You cannot change or bypass it.\n", s.VerifyCommand)
	}
	if last := s.LastVerification; last != nil && !last.Passed {
		fmt.Fprintf(&b, "Last verification failed (exit %d):\n%s\n", last.ExitCode, last.Output)
	}
	b.WriteString("\nContinue working toward the objective in this same session. Inspect the workspace, run checks, and make concrete verifiable progress.\n\nEnd the round in one of these ways:\n" + endings + "</persistent_mode>")
	return b.String()
}

func minutesLeft(s RunState) int { return int(math.Ceil(s.timeLeft().Minutes())) }

// statusLine is empty when there is nothing under way to show.
func (s RunState) statusLine() string {
	switch s.Status {
	case StatusActive:
		return fmt.Sprintf("persistent: round %d/%d · %dm left", s.Rounds, s.MaxRounds, minutesLeft(s))
	case StatusPaused:
		return fmt.Sprintf("persistent: paused (%s) · round %d/%d", truncate(s.Reason, 60), s.Rounds, s.MaxRounds)
	}
	return ""
}

// describe tells the user where the run stands.
func (s RunState) describe() string {
	lines := []string{"Persistent mode: " + string(s.Status)}
	if s.Reason != "" {
		lines[0] += " (" + s.Reason + ")"
	}
	if s.Objective != "" {
		lines[0] += fmt.Sprintf(" · %d of %d rounds, %d of %d minutes, %s of %s tokens", s.Rounds, s.MaxRounds, int(s.Elapsed.Minutes()), s.MaxMinutes, count(s.Tokens), count(s.MaxTokens))
		lines = append(lines, "Objective: "+s.Objective)
	}
	if s.Summary != "" {
		lines = append(lines, "Summary: "+s.Summary)
	}
	if s.VerifyCommand != "" {
		line := "Verification: " + s.VerifyCommand
		if last := s.LastVerification; last != nil {
			line += map[bool]string{true: " (passed)", false: fmt.Sprintf(" (failed, exit %d)", last.ExitCode)}[last.Passed]
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func count(tokens int64) string {
	switch {
	case tokens >= 1_000_000:
		return strconv.FormatFloat(math.Floor(float64(tokens)/100_000)/10, 'f', -1, 64) + "M"
	case tokens >= 1_000:
		return strconv.FormatInt(tokens/1_000, 10) + "k"
	}
	return strconv.FormatInt(tokens, 10)
}

// report is the run as the model's tools give it.
func (s RunState) report() map[string]any {
	report := map[string]any{
		"status": s.Status, "objective": s.Objective,
		"rounds": s.Rounds, "max_rounds": s.MaxRounds,
		"elapsed_minutes": int(s.Elapsed.Minutes()), "max_minutes": s.MaxMinutes, "remaining_minutes": minutesLeft(s),
		"tokens": s.Tokens, "max_tokens": s.MaxTokens,
	}
	if s.VerifyCommand != "" {
		report["verify_command"] = s.VerifyCommand
	}
	if s.LastVerification != nil {
		report["last_verification"] = s.LastVerification
	}
	if s.Reason != "" {
		report["reason"] = s.Reason
	}
	if s.Summary != "" {
		report["summary"] = s.Summary
	}
	return report
}

type startArgs struct {
	objective string
	rounds    int
	minutes   int
	tokens    int
	verify    string
}

// parseStartArgs reads `[--rounds N] [--minutes M] [--tokens T] [--verify <cmd>] <objective>`. Only the
// leading flags and their values are split as a shell would; the objective stays raw prose, so
// apostrophes and quotes ("Fix the user's login") need no escaping.
func parseStartArgs(raw string) (startArgs, error) {
	var out startArgs
	rest := strings.TrimSpace(raw)
	for {
		flag, after, _ := strings.Cut(strings.NewReplacer("\t", " ", "\n", " ").Replace(rest), " ")
		after = rest[len(rest)-len(after):]
		var number *int
		var limit int
		switch flag {
		case "--rounds", "-r":
			number, limit = &out.rounds, maxAllowedRounds
		case "--minutes", "-m":
			number, limit = &out.minutes, maxAllowedMinutes
		case "--tokens", "-t":
			number, limit = &out.tokens, maxAllowedTokens
		case "--verify", "-v":
		case "--":
			out.objective = strings.TrimSpace(after)
			return out, nil
		default:
			out.objective = rest
			return out, nil
		}
		value, remaining, err := nextShellToken(after)
		if err != nil {
			return startArgs{}, err
		}
		if value == "" {
			return startArgs{}, fmt.Errorf("missing value for %s", flag)
		}
		if number == nil {
			out.verify = strings.TrimSpace(value)
		} else if *number, err = parseCount(value); err != nil || *number < 1 || *number > limit {
			return startArgs{}, fmt.Errorf("invalid %s %q (1..%d)", flag, value, limit)
		}
		rest = strings.TrimSpace(remaining)
	}
}

// parseCount reads a whole number, with an optional k or M.
func parseCount(value string) (int, error) {
	scale := 1
	switch {
	case strings.HasSuffix(value, "k"), strings.HasSuffix(value, "K"):
		scale = 1_000
	case strings.HasSuffix(value, "m"), strings.HasSuffix(value, "M"):
		scale = 1_000_000
	}
	if scale > 1 {
		value = value[:len(value)-1]
	}
	n, err := strconv.ParseInt(value, 10, 32)
	return int(n) * scale, err
}

func nextShellToken(s string) (token, rest string, err error) {
	s = strings.TrimLeft(s, " \t\n")
	var cur strings.Builder
	var quote rune
	escaped := false
	for i, r := range s {
		switch {
		case escaped:
			if quote == '"' && r != '"' && r != '\\' {
				cur.WriteRune('\\')
			}
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			return cur.String(), s[i:], nil
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if quote != 0 {
		return "", "", fmt.Errorf("unclosed %c quote", quote)
	}
	return cur.String(), "", nil
}

func truncate(s string, limit int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= limit {
		return string(r)
	}
	return string(r[:limit]) + "…"
}
