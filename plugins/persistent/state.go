package persistent

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// StateEntryType is the session custom entry type used to persist durable run snapshots.
	StateEntryType = "persistent:state"
	// LevelName is the virtual reasoning level exposed in Reasoning pickers when this plugin is enabled.
	LevelName = "persistent"

	DefaultMaxRounds         = 50
	DefaultMaxMinutes        = 120
	DefaultMaxErrors         = 3
	DefaultVerifyTimeoutSecs = 180
	maxAllowedRounds         = 500
	maxAllowedMinutes        = 1440
	verifyOutputLimitBytes   = 8 * 1024
)

// Status describes the lifecycle state of a persistent run.
type Status string

const (
	StatusIdle    Status = "idle"
	StatusArmed   Status = "armed"
	StatusActive  Status = "active"
	StatusPaused  Status = "paused"
	StatusDone    Status = "done"
	StatusStopped Status = "stopped"
)

// Config holds plugin defaults parsed from settings.plugins.persistent.
type Config struct {
	Armed                bool
	DefaultMaxRounds     int
	DefaultMaxMinutes    int
	MaxConsecutiveErrors int
	VerifyTimeoutSeconds int
}

// DefaultConfig returns the standing defaults for persistent runs.
func DefaultConfig() Config {
	return Config{
		DefaultMaxRounds:     DefaultMaxRounds,
		DefaultMaxMinutes:    DefaultMaxMinutes,
		MaxConsecutiveErrors: DefaultMaxErrors,
		VerifyTimeoutSeconds: DefaultVerifyTimeoutSecs,
	}
}

// FromSettings validates and decodes plugin settings from settings.plugins.persistent.
func FromSettings(raw map[string]any) (Config, error) {
	cfg := DefaultConfig()
	if len(raw) == 0 {
		return cfg, nil
	}
	if v, ok := raw["armed"]; ok && v != nil {
		b, okBool := v.(bool)
		if !okBool {
			return Config{}, fmt.Errorf("persistent.armed must be a boolean")
		}
		cfg.Armed = b
	}
	intSetting := func(key string, minVal, maxVal int, dst *int) error {
		v, ok := raw[key]
		if !ok || v == nil {
			return nil
		}
		var f float64
		switch n := v.(type) {
		case float64:
			f = n
		case int:
			f = float64(n)
		default:
			return fmt.Errorf("persistent.%s must be an integer", key)
		}
		if math.Trunc(f) != f || int(f) < minVal || int(f) > maxVal {
			return fmt.Errorf("persistent.%s must be an integer between %d and %d", key, minVal, maxVal)
		}
		*dst = int(f)
		return nil
	}
	if err := intSetting("defaultMaxRounds", 1, maxAllowedRounds, &cfg.DefaultMaxRounds); err != nil {
		return Config{}, err
	}
	if err := intSetting("defaultMaxMinutes", 1, maxAllowedMinutes, &cfg.DefaultMaxMinutes); err != nil {
		return Config{}, err
	}
	if err := intSetting("maxConsecutiveErrors", 1, 20, &cfg.MaxConsecutiveErrors); err != nil {
		return Config{}, err
	}
	if err := intSetting("verifyTimeoutSeconds", 5, 1800, &cfg.VerifyTimeoutSeconds); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// VerificationResult records the outcome of the operator-configured verification gate.
type VerificationResult struct {
	Passed    bool   `json:"passed"`
	ExitCode  int    `json:"exit_code"`
	Output    string `json:"output"`
	CheckedAt int64  `json:"checked_at"`
	TimedOut  bool   `json:"timed_out,omitempty"`
	Error     string `json:"error,omitempty"`
}

// RunState holds the complete durable state of a session's persistent run.
type RunState struct {
	Version              int                 `json:"version"`
	Objective            string              `json:"objective"`
	Status               Status              `json:"status"`
	Rounds               int                 `json:"rounds"`
	MaxRounds            int                 `json:"maxRounds"`
	MaxMinutes           int                 `json:"maxMinutes"`
	MaxConsecutiveErrors int                 `json:"maxConsecutiveErrors"`
	VerifyCommand        string              `json:"verifyCommand,omitempty"`
	VerifyCwd            string              `json:"verifyCwd,omitempty"`
	LastVerification     *VerificationResult `json:"lastVerification,omitempty"`
	StartedAt            int64               `json:"startedAt"`
	ConsecutiveErrors    int                 `json:"consecutiveErrors"`
	AutoRearm            bool                `json:"autoRearm,omitempty"`
	Reason               string              `json:"reason,omitempty"`
	Summary              string              `json:"summary,omitempty"`
}

// NewIdleState returns a fresh idle state seeded from config defaults.
func NewIdleState(cfg Config) RunState {
	return RunState{
		Version:              1,
		Status:               StatusIdle,
		MaxRounds:            cfg.DefaultMaxRounds,
		MaxMinutes:           cfg.DefaultMaxMinutes,
		MaxConsecutiveErrors: cfg.MaxConsecutiveErrors,
	}
}

// NewArmedState returns an armed state ready to start a persistent run on the next user message.
func NewArmedState(cfg Config) RunState {
	s := NewIdleState(cfg)
	s.Status = StatusArmed
	s.AutoRearm = true
	return s
}

// IsSelectedState reports whether the Reasoning picker should show "persistent" as selected.
func IsSelectedState(s RunState) bool {
	switch s.Status {
	case StatusArmed, StatusActive:
		return true
	case StatusDone, StatusStopped, StatusPaused:
		return s.AutoRearm
	default:
		return false
	}
}

// RemainingTime returns the remaining wall-clock budget for an active/paused run.
func (s RunState) RemainingTime(now time.Time) time.Duration {
	if s.StartedAt <= 0 || s.MaxMinutes <= 0 {
		return time.Duration(s.MaxMinutes) * time.Minute
	}
	rem := time.Duration(s.MaxMinutes)*time.Minute - now.Sub(time.UnixMilli(s.StartedAt))
	if rem < 0 {
		return 0
	}
	return rem
}

// NextRoundDecision evaluates budgets before starting round nextRound.
func (s RunState) NextRoundDecision(nextRound int, now time.Time) string {
	if s.Status != StatusActive {
		return "inactive"
	}
	if nextRound > s.MaxRounds {
		return "round-limit"
	}
	if s.StartedAt > 0 && now.Sub(time.UnixMilli(s.StartedAt)) >= time.Duration(s.MaxMinutes)*time.Minute {
		return "time-limit"
	}
	if s.ConsecutiveErrors >= s.MaxConsecutiveErrors {
		return "error"
	}
	return ""
}

// RestoreState decodes a persisted session snapshot.
// Safety rule: an active run from a prior process restores as paused ("restarted").
func RestoreState(raw json.RawMessage, cfg Config) RunState {
	base := NewIdleState(cfg)
	if len(raw) == 0 {
		return base
	}
	var snap RunState
	if err := json.Unmarshal(raw, &snap); err != nil || snap.Version != 1 {
		return base
	}
	switch snap.Status {
	case StatusIdle, StatusArmed, StatusActive, StatusPaused, StatusDone, StatusStopped:
	default:
		return base
	}
	snap.VerifyCommand = strings.TrimSpace(snap.VerifyCommand)
	snap.VerifyCwd = strings.TrimSpace(snap.VerifyCwd)
	if snap.Status == StatusIdle {
		base.VerifyCommand, base.VerifyCwd = snap.VerifyCommand, snap.VerifyCwd
		return base
	}
	if snap.Status == StatusArmed {
		armed := NewArmedState(cfg)
		armed.VerifyCommand, armed.VerifyCwd = snap.VerifyCommand, snap.VerifyCwd
		return armed
	}
	if snap.MaxRounds < 1 {
		snap.MaxRounds = cfg.DefaultMaxRounds
	}
	if snap.MaxMinutes < 1 {
		snap.MaxMinutes = cfg.DefaultMaxMinutes
	}
	if snap.MaxConsecutiveErrors < 1 {
		snap.MaxConsecutiveErrors = cfg.MaxConsecutiveErrors
	}
	if snap.Rounds < 0 {
		snap.Rounds = 0
	}
	if snap.ConsecutiveErrors < 0 {
		snap.ConsecutiveErrors = 0
	}
	if snap.Status == StatusActive {
		snap.Status = StatusPaused
		snap.Reason = "restarted"
	}
	return snap
}

// RenderRoundPrompt builds the model-visible continuation prompt for one round.
func (s RunState) RenderRoundPrompt(round int, now time.Time, directiveMode bool) string {
	elapsedMin := 0
	if s.StartedAt > 0 {
		elapsedMin = max(0, int(math.Round(now.Sub(time.UnixMilli(s.StartedAt)).Minutes())))
	}
	remMin := max(0, s.MaxMinutes-elapsedMin)

	var b strings.Builder
	fmt.Fprintf(&b, "<persistent_round>\nObjective: %q\nRound: %d/%d\nElapsed: %dm of a %dm budget (%dm left)\n",
		s.Objective, round, s.MaxRounds, elapsedMin, s.MaxMinutes, remMin)
	if s.VerifyCommand != "" {
		fmt.Fprintf(&b, "Operator verification gate: %q\nFinishing runs this operator command and only completes if it exits 0. You cannot change or bypass it.\n", s.VerifyCommand)
		if s.LastVerification != nil && !s.LastVerification.Passed {
			detail := strings.TrimSpace(strings.Join(nonEmpty(s.LastVerification.Error, s.LastVerification.Output), "\n"))
			if detail == "" {
				detail = "(no output)"
			}
			fmt.Fprintf(&b, "Last verification failed (exit %d):\n%s\n", s.LastVerification.ExitCode, detail)
		}
	}
	b.WriteString("\nContinue working toward the objective in this same session. Inspect the workspace, run checks, and make concrete verifiable progress.\n\nEnd the round in one of these ways:\n")
	if directiveMode {
		b.WriteString("- Objective achieved and verified: end your message with `<persistent_finish>short summary of what was done and verified</persistent_finish>`.\n")
		b.WriteString("- Blocked on a user decision: ask the question and end with `<persistent_stop>reason</persistent_stop>`.\n")
		b.WriteString("- Waiting on an external job (CI, build, deploy): end with `<persistent_wait seconds=\"60\">reason</persistent_wait>`.\n")
		b.WriteString("- Need to pause for the user: end with `<persistent_pause>reason</persistent_pause>`.\n")
		b.WriteString("- Otherwise: end normally without any `<persistent_*>` tag and the next round starts automatically.\n")
	} else {
		b.WriteString("- Objective achieved and verified: call `persistent_finish` with a short summary of what was done and how it was verified.\n")
		b.WriteString("- Blocked on a user decision: call `persistent_stop` with the reason and ask the user.\n")
		b.WriteString("- Otherwise: end normally and the next round starts automatically.\n")
	}
	b.WriteString("</persistent_round>")
	return b.String()
}

// RenderModeGuidance builds the active-mode guidance injected on round 1 (and follow-up user
// prompts) as a hidden custom message, so every executor — native, Claude Sessions, and
// Antigravity — receives the finish/stop protocol and verification gate before its first reply.
func (s RunState) RenderModeGuidance(now time.Time, directiveMode bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<persistent_mode>\nAutonomous persistent mode is active (round %d/%d, %dm budget).\n",
		max(1, s.Rounds), s.MaxRounds, max(0, int(math.Round(s.RemainingTime(now).Minutes()))))
	if s.VerifyCommand != "" {
		fmt.Fprintf(&b, "Operator verification gate: %q\nFinishing runs this operator command and only completes if it exits 0. You cannot change or bypass it.\n", s.VerifyCommand)
	}
	b.WriteString("End your response in one of these ways:\n")
	if directiveMode {
		b.WriteString("- Objective achieved and verified: end your message with `<persistent_finish>short summary of what was done and verified</persistent_finish>`.\n")
		b.WriteString("- Blocked on a user decision: ask the question and end with `<persistent_stop>reason</persistent_stop>`.\n")
		b.WriteString("- Waiting on an external job (CI, build, deploy): end with `<persistent_wait seconds=\"60\">reason</persistent_wait>`.\n")
		b.WriteString("- Need to pause for the user: end with `<persistent_pause>reason</persistent_pause>`.\n")
		b.WriteString("- Otherwise: end normally without any `<persistent_*>` tag and the next round starts automatically.\n")
	} else {
		b.WriteString("- Objective achieved and verified: call `persistent_finish` with a short summary of what was done and how it was verified.\n")
		b.WriteString("- Blocked on a user decision: call `persistent_stop` with the reason and ask the user.\n")
		b.WriteString("- Otherwise: end your turn normally and the next round will start automatically.\n")
	}
	b.WriteString("</persistent_mode>")
	return b.String()
}

// FormatStatusLine returns a compact one-line status for the HUD widget / status bar.
func (s RunState) FormatStatusLine(now time.Time) string {
	switch s.Status {
	case StatusIdle:
		if s.VerifyCommand != "" {
			return fmt.Sprintf("persistent: idle (verify: %s)", truncate(s.VerifyCommand, 40))
		}
		return ""
	case StatusArmed:
		if s.VerifyCommand != "" {
			return "persistent: ready · verify gate"
		}
		return "persistent: ready"
	case StatusActive:
		rem := int(math.Ceil(s.RemainingTime(now).Minutes()))
		line := fmt.Sprintf("persistent: active · round %d/%d · %dm left", s.Rounds, s.MaxRounds, max(0, rem))
		if s.VerifyCommand != "" {
			line += " · verify gate"
		}
		return line
	case StatusPaused:
		why := s.Reason
		if why == "" {
			why = "paused"
		}
		return fmt.Sprintf("persistent: paused (%s) · round %d/%d", why, s.Rounds, s.MaxRounds)
	case StatusDone:
		return fmt.Sprintf("persistent: done · %d rounds", s.Rounds)
	case StatusStopped:
		why := s.Reason
		if why == "" {
			why = "stopped"
		}
		return fmt.Sprintf("persistent: stopped (%s) · round %d/%d", why, s.Rounds, s.MaxRounds)
	default:
		return ""
	}
}

// RenderStatusJSON returns the structured JSON status snapshot for `/persistent status` and tool outputs.
func (s RunState) RenderStatusJSON(now time.Time) string {
	elapsedMin := 0
	if s.StartedAt > 0 {
		elapsedMin = max(0, int(math.Round(now.Sub(time.UnixMilli(s.StartedAt)).Minutes())))
	}
	payload := map[string]any{
		"status":             s.Status,
		"objective":          s.Objective,
		"rounds":             s.Rounds,
		"max_rounds":         s.MaxRounds,
		"elapsed_minutes":    elapsedMin,
		"max_minutes":        s.MaxMinutes,
		"remaining_minutes":  max(0, s.MaxMinutes-elapsedMin),
		"consecutive_errors": s.ConsecutiveErrors,
	}
	if s.VerifyCommand != "" {
		payload["verify_command"] = s.VerifyCommand
	}
	if s.LastVerification != nil {
		payload["last_verification"] = s.LastVerification
	}
	if s.Reason != "" {
		payload["reason"] = s.Reason
	}
	if s.Summary != "" {
		payload["summary"] = s.Summary
	}
	data, _ := json.MarshalIndent(payload, "", "  ")
	return string(data)
}

// Directive represents a closing control tag parsed from an assistant message in directive mode.
type Directive struct {
	Kind    string // "finish", "stop", "pause", "wait"
	Body    string
	Seconds int
}

var (
	fencedCodeRE      = regexp.MustCompile("(?s)```.*?```")
	tildeFencedCodeRE = regexp.MustCompile("(?s)~~~.*?~~~")
	inlineCodeRE      = regexp.MustCompile("`[^`\n]+`")
	directiveRE       = regexp.MustCompile(`(?is)<persistent_(finish|stop|pause|wait)(?:\s+seconds\s*=\s*"?(\d+)"?)?\s*>(.*?)</persistent_(finish|stop|pause|wait)>`)
)

// ParseDirective extracts the final matching `<persistent_*>` control tag outside fenced and inline code spans.
func ParseDirective(text string) (Directive, bool) {
	cleaned := fencedCodeRE.ReplaceAllString(text, "")
	cleaned = tildeFencedCodeRE.ReplaceAllString(cleaned, "")
	cleaned = inlineCodeRE.ReplaceAllString(cleaned, "")
	matches := directiveRE.FindAllStringSubmatch(cleaned, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		if !strings.EqualFold(m[1], m[4]) {
			continue
		}
		secs := 0
		if m[2] != "" {
			secs, _ = strconv.Atoi(m[2])
		}
		return Directive{
			Kind:    strings.ToLower(m[1]),
			Body:    strings.TrimSpace(m[3]),
			Seconds: secs,
		}, true
	}
	return Directive{}, false
}

// StartArgs holds parsed flags for `/persistent start`.
type StartArgs struct {
	Objective  string
	MaxRounds  int
	MaxMinutes int
	VerifyCmd  string
}

// ParseStartArgs parses `/persistent start [--rounds N] [--minutes M] [--verify <cmd>] <objective>`.
// Only leading flags and their values are shell-tokenized; the objective stays raw prose so
// apostrophes and quotes (e.g. "Fix the user's login") never require shell escaping.
func ParseStartArgs(raw string) (StartArgs, error) {
	var out StartArgs
	rem := strings.TrimSpace(raw)
	for rem != "" {
		flag, after, _ := cutSpace(rem)
		needVal := func(name string) (string, error) {
			val, rest, ok, err := nextShellToken(after)
			if err != nil {
				return "", err
			}
			if !ok {
				return "", fmt.Errorf("missing value for %s", name)
			}
			rem = strings.TrimLeft(rest, " \t\n")
			return val, nil
		}
		switch flag {
		case "--rounds", "-r":
			val, err := needVal(flag)
			if err != nil {
				return StartArgs{}, err
			}
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 || n > maxAllowedRounds {
				return StartArgs{}, fmt.Errorf("invalid --rounds %q (1..%d)", val, maxAllowedRounds)
			}
			out.MaxRounds = n
		case "--minutes", "-m":
			val, err := needVal(flag)
			if err != nil {
				return StartArgs{}, err
			}
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 || n > maxAllowedMinutes {
				return StartArgs{}, fmt.Errorf("invalid --minutes %q (1..%d)", val, maxAllowedMinutes)
			}
			out.MaxMinutes = n
		case "--verify", "-v":
			val, err := needVal(flag)
			if err != nil {
				return StartArgs{}, err
			}
			out.VerifyCmd = strings.TrimSpace(val)
		case "--":
			rem = strings.TrimLeft(after, " \t\n")
			out.Objective = strings.TrimSpace(rem)
			return out, nil
		default:
			out.Objective = strings.TrimSpace(rem)
			return out, nil
		}
	}
	return out, nil
}

func cutSpace(s string) (word, rest string, found bool) {
	if i := strings.IndexAny(s, " \t\n"); i >= 0 {
		return s[:i], strings.TrimLeft(s[i+1:], " \t\n"), true
	}
	return s, "", false
}

func nextShellToken(s string) (tok, rest string, ok bool, err error) {
	s = strings.TrimLeft(s, " \t\n")
	if s == "" {
		return "", "", false, nil
	}
	var cur strings.Builder
	var quote rune
	escaped := false
	for i, r := range s {
		if escaped {
			if quote == '"' && r != '"' && r != '\\' {
				cur.WriteRune('\\')
			}
			cur.WriteRune(r)
			escaped = false
			continue
		}
		switch {
		case quote == '"':
			switch r {
			case '\\':
				escaped = true
			case '"':
				quote = 0
			default:
				cur.WriteRune(r)
			}
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped = true
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			return cur.String(), s[i:], true, nil
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if quote != 0 {
		return "", "", false, fmt.Errorf("unclosed %c quote", quote)
	}
	return cur.String(), "", true, nil
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

func truncate(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}
