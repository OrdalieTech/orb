package antigravity

import (
	"fmt"
	"strings"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
)

const (
	customStateType   = Name + ".state"
	customContextType = Name + ".context"

	maxHandoffBytes = 24 << 10
	maxTurnClip     = 1200
)

// sessionBinding is stored as a custom session entry (`antigravity.state`) so Orb
// resumes the matching `agy acp` session when continuing linearly, and cleanly hands
// off a fresh summary if the user branched (/tree) or switched models mid-session.
type sessionBinding struct {
	SessionID    string `json:"session_id"`
	CWD          string `json:"cwd,omitempty"`
	Model        string `json:"model,omitempty"`
	LeafID       string `json:"leaf_id,omitempty"`
	MessageCount int    `json:"message_count,omitempty"`
}

// contextSnapshot is stored as a custom session entry (`antigravity.context`) so
// Orb's footer, Overview cards, and Mitosis view report exact context usage.
type contextSnapshot struct {
	Tokens        int64   `json:"tokens"`
	ContextWindow int64   `json:"context_window"`
	Percent       float64 `json:"percent"`
}

// acpPromptBlock matches ACP's session/prompt content block union.
type acpPromptBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// buildHandoffPreamble summarizes prior Orb conversation turns that `agy acp` has not
// seen yet (e.g. when switching from Claude/GPT/Gemini API into Antigravity mid-session
// or after branching via /tree) so context carries seamlessly without corrupting JSONL.
func buildHandoffPreamble(history engine.AgentMessages) string {
	if len(history) == 0 {
		return ""
	}
	var lines []string
	for _, msg := range history {
		switch m := msg.(type) {
		case *ai.UserMessage:
			if m != nil {
				txt := strings.TrimSpace(extractUserText(*m))
				if txt != "" {
					lines = append(lines, "User: "+clipText(txt, maxTurnClip))
				}
			}
		case *ai.AssistantMessage:
			if m != nil {
				if s := summarizeAssistantMessage(*m); s != "" {
					lines = append(lines, "Assistant: "+clipText(s, maxTurnClip))
				}
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	// Keep the most recent turns within maxHandoffBytes so handoff stays crisp and bounded.
	var kept []string
	used := 0
	for i := len(lines) - 1; i >= 0; i-- {
		n := len(lines[i]) + 1
		if used+n > maxHandoffBytes && len(kept) > 0 {
			break
		}
		kept = append(kept, lines[i])
		used += n
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	var b strings.Builder
	b.WriteString("<orb_session_handoff>\n")
	b.WriteString("Prior conversation context from the same Orb session before switching to Antigravity. Continue seamlessly from this state without repeating prior answers.\n\n")
	b.WriteString(strings.Join(kept, "\n"))
	b.WriteString("\n</orb_session_handoff>\n\n")
	return b.String()
}

func buildPromptBlocks(prompts engine.AgentMessages, handoff string) []acpPromptBlock {
	var blocks []acpPromptBlock
	if handoff != "" {
		blocks = append(blocks, acpPromptBlock{Type: "text", Text: handoff})
	}
	for _, msg := range prompts {
		if cm, ok := msg.(*harness.CustomMessage); ok && cm != nil {
			if s := extractCustomText(cm.Content); s != "" {
				blocks = append(blocks, acpPromptBlock{Type: "text", Text: s})
			}
			continue
		}
		u, _ := msg.(*ai.UserMessage)
		if u == nil {
			continue
		}
		if u.Content.Text != nil {
			if s := strings.TrimSpace(*u.Content.Text); s != "" {
				blocks = append(blocks, acpPromptBlock{Type: "text", Text: s})
			}
			continue
		}
		for _, part := range u.Content.Blocks {
			switch p := part.(type) {
			case *ai.TextContent:
				if p != nil && strings.TrimSpace(p.Text) != "" {
					blocks = append(blocks, acpPromptBlock{Type: "text", Text: p.Text})
				}
			case *ai.ImageContent:
				if p != nil && p.Data != "" {
					blocks = append(blocks, acpPromptBlock{Type: "image", Data: p.Data, MimeType: p.MimeType})
				}
			}
		}
	}
	if len(blocks) == 0 {
		blocks = append(blocks, acpPromptBlock{Type: "text", Text: "Continue."})
	}
	return blocks
}

func extractCustomText(content any) string {
	switch c := content.(type) {
	case string:
		return strings.TrimSpace(c)
	case []any:
		var parts []string
		for _, item := range c {
			switch p := item.(type) {
			case map[string]any:
				if t, ok := p["text"].(string); ok && strings.TrimSpace(t) != "" {
					parts = append(parts, t)
				}
			case *ai.TextContent:
				if p != nil && strings.TrimSpace(p.Text) != "" {
					parts = append(parts, p.Text)
				}
			case ai.TextContent:
				if strings.TrimSpace(p.Text) != "" {
					parts = append(parts, p.Text)
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func extractUserText(u ai.UserMessage) string {
	if u.Content.Text != nil {
		return *u.Content.Text
	}
	var parts []string
	for _, b := range u.Content.Blocks {
		switch p := b.(type) {
		case *ai.TextContent:
			if p != nil {
				parts = append(parts, p.Text)
			}
		case *ai.ImageContent:
			parts = append(parts, "[image]")
		}
	}
	return strings.Join(parts, "\n")
}

func summarizeAssistantMessage(m ai.AssistantMessage) string {
	var textParts, toolParts []string
	for _, b := range m.Content {
		switch p := b.(type) {
		case *ai.TextContent:
			if p != nil {
				if s := strings.TrimSpace(p.Text); s != "" {
					textParts = append(textParts, s)
				}
			}
		case *ai.ToolCall:
			if p != nil {
				toolParts = append(toolParts, p.Name)
			}
		}
	}
	var out []string
	if len(toolParts) > 0 {
		out = append(out, fmt.Sprintf("[tools: %s]", strings.Join(toolParts, ", ")))
	}
	if len(textParts) > 0 {
		out = append(out, strings.Join(textParts, "\n"))
	}
	return strings.Join(out, " ")
}

func clipText(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

// estimateFallbackTokens provides a conservative context estimate when an ACP
// server omits `usage_update` (roughly 4 UTF-8 bytes per token).
func estimateFallbackTokens(history engine.AgentMessages, added engine.AgentMessages) int64 {
	var chars int64
	countMsg := func(msg engine.AgentMessage) {
		switch m := msg.(type) {
		case *ai.UserMessage:
			if m != nil {
				chars += int64(len(extractUserText(*m)))
			}
		case *ai.AssistantMessage:
			if m != nil {
				chars += int64(len(summarizeAssistantMessage(*m)))
			}
		case *ai.ToolResultMessage:
			if m != nil {
				for _, b := range m.Content {
					if tc, ok := b.(*ai.TextContent); ok && tc != nil {
						chars += int64(len(tc.Text))
					}
				}
			}
		}
	}
	for _, m := range history {
		countMsg(m)
	}
	for _, m := range added {
		countMsg(m)
	}
	if chars == 0 {
		return 0
	}
	return max(chars/4, 1)
}
