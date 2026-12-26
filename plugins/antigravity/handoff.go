package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
)

const (
	customStateType   = Name + ".state"
	customContextType = Name + ".context"
	noticeType        = Name + ".activity"

	// handoffBytes is the most of another model's conversation told to agy: about a sixth of the
	// smallest window its models have.
	handoffBytes = 600 << 10
	// clippedResult is what a tool result keeps when a conversation does not fit whole.
	clippedResult = 2 << 10
)

// binding is where the conversation's branch stands in an agy session (`antigravity.state`).
type binding struct {
	Session string `json:"session"`
	// Step is agy's last reply in it, which a copy of the session ends at.
	Step string `json:"step,omitempty"`
	// Owner is the Orb conversation the session answers; one copied from it needs a copy of its own.
	Owner string `json:"owner"`
	// Unsure: the turn was cut short with no sign of agy, whose session may or may not hold it.
	Unsure bool `json:"unsure,omitempty"`
}

// contextSnapshot is agy's context after a turn (`antigravity.context`).
type contextSnapshot struct {
	Tokens        int64 `json:"tokens"`
	ContextWindow int64 `json:"context_window"`
}

// nativeCompaction marks the compactions agy made.
var nativeCompaction = session.OptionalEntryFields{Details: map[string]string{"source": Name}, HasDetails: true}

// link is where a turn joins agy's side of the conversation.
type link struct {
	binding
	// ahead: agy's session went on from here, on another branch, in another conversation or in a turn
	// that was cut short.
	ahead bool
	// unseen is what was said since, by other models; history is all of it, for a new session.
	unseen, history engine.AgentMessages
}

// link reads the branch for the agy session it continues. messages is the conversation as the model
// has it, ending at the branch's leaf.
func (d *Driver) link(messages engine.AgentMessages) link {
	manager := d.options.Manager
	from := link{history: messages}
	unseen, bound := 0, ""
	for entry := manager.GetLeafEntry(); entry != nil; {
		var here binding
		if entry.CustomType == customStateType && json.Unmarshal(entry.Data, &here) == nil && here.Session != "" && !here.Unsure {
			from.binding, bound = here, entry.ID
			break
		}
		switch entry.Type {
		case "message", "custom_message", "branch_summary":
			unseen++
		case "compaction":
			// What another model summarized since is in the summary only.
			unseen = len(messages)
		}
		if entry.ParentID == nil {
			break
		}
		entry = manager.GetEntry(*entry.ParentID)
	}
	if bound == "" {
		return from
	}
	from.unseen = messages[len(messages)-min(unseen, len(messages)):]
	from.ahead = from.Owner != manager.GetSessionID()
	entries := manager.GetEntries()
	for i := len(entries) - 1; i >= 0 && !from.ahead; i-- {
		var other binding
		if entries[i].CustomType == customStateType && json.Unmarshal(entries[i].Data, &other) == nil && other.Session == from.Session {
			from.ahead = entries[i].ID != bound
			break
		}
	}
	return from
}

// contextUsage is agy's last reading on the branch, nil before the first and after a compaction.
func contextUsage(manager extensions.ReadonlySessionManager) *harness.ContextUsage {
	for entry := manager.GetLeafEntry(); entry != nil && entry.Type != "model_change"; {
		if entry.CustomType == customContextType {
			var usage contextSnapshot
			if json.Unmarshal(entry.Data, &usage) != nil || usage.ContextWindow <= 0 {
				return nil
			}
			return usage.usage()
		}
		if entry.ParentID == nil {
			return nil
		}
		entry = manager.GetEntry(*entry.ParentID)
	}
	return nil
}

func (c contextSnapshot) usage() *harness.ContextUsage {
	percent := min(100, float64(c.Tokens)/float64(c.ContextWindow)*100)
	return &harness.ContextUsage{Tokens: &c.Tokens, ContextWindow: float64(c.ContextWindow), Percent: &percent}
}

// acpPromptBlock matches ACP's session/prompt content block union.
type acpPromptBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// command reports whether blocks are one of agy's own commands, such as /compact.
func command(blocks []acpPromptBlock) bool {
	return len(blocks) > 0 && strings.HasPrefix(blocks[0].Text, "/")
}

func convert(ctx context.Context, messages engine.AgentMessages, toLLM engine.ConvertToLLMFunc) (ai.MessageList, error) {
	if toLLM != nil {
		return toLLM(ctx, messages)
	}
	var list ai.MessageList
	for _, message := range messages {
		if message, ok := message.(ai.Message); ok {
			list = append(list, message)
		}
	}
	return list, nil
}

// promptBlocks is what the user said, extension messages included.
func promptBlocks(ctx context.Context, prompts engine.AgentMessages, toLLM engine.ConvertToLLMFunc) ([]acpPromptBlock, error) {
	messages, err := convert(ctx, prompts, toLLM)
	if err != nil {
		return nil, err
	}
	var blocks []acpPromptBlock
	for _, message := range messages {
		if user, ok := message.(*ai.UserMessage); ok {
			text, images := userContent(user)
			if strings.TrimSpace(text) != "" {
				blocks = append(blocks, acpPromptBlock{Type: "text", Text: text})
			}
			blocks = append(blocks, images...)
		}
	}
	return blocks, nil
}

func userContent(user *ai.UserMessage) (text string, images []acpPromptBlock) {
	if user.Content.Text != nil {
		return *user.Content.Text, nil
	}
	var parts []string
	for _, block := range user.Content.Blocks {
		switch block := block.(type) {
		case *ai.TextContent:
			parts = append(parts, block.Text)
		case *ai.ImageContent:
			images = append(images, acpPromptBlock{Type: "image", Data: block.Data, MimeType: block.MimeType})
		}
	}
	return strings.Join(parts, "\n"), images
}

// handoff tells agy what other models and the user said that its session does not hold: every
// message, call and result. A conversation too long to tell whole loses the end of its tool results
// first, then its oldest messages.
func handoff(ctx context.Context, unseen engine.AgentMessages, toLLM engine.ConvertToLLMFunc) ([]acpPromptBlock, error) {
	if len(unseen) == 0 {
		return nil, nil
	}
	messages, err := convert(ctx, unseen, toLLM)
	if err != nil {
		return nil, err
	}
	parts, images, size := tell(messages, handoffBytes)
	if size > handoffBytes {
		parts, images, size = tell(messages, clippedResult)
	}
	left := 0
	for ; size > handoffBytes && left < len(parts)-1; left++ {
		size -= len(parts[left])
	}
	if len(parts) == 0 {
		return nil, nil
	}
	text := "<conversation>\nWhat was said in this conversation before you joined it, by the user and by another model in your place. Continue from it; its files and commands are real.\n\n"
	if left > 0 {
		text += fmt.Sprintf("[%d earlier messages left out]\n\n", left)
	}
	text += strings.Join(parts[left:], "") + "</conversation>"
	return append([]acpPromptBlock{{Type: "text", Text: text}}, images...), nil
}

func tell(messages ai.MessageList, resultLimit int) (parts []string, images []acpPromptBlock, size int) {
	add := func(who, text string) {
		if text = strings.TrimSpace(text); text != "" {
			parts = append(parts, "["+who+"]\n"+text+"\n\n")
			size += len(parts[len(parts)-1])
		}
	}
	for _, message := range messages {
		switch message := message.(type) {
		case *ai.UserMessage:
			text, attached := userContent(message)
			for range attached {
				text += fmt.Sprintf("\n[image %d, attached]", len(images)+1)
				images = append(images, attached[0])
				attached = attached[1:]
			}
			add("user", text)
		case *ai.AssistantMessage:
			var said []string
			for _, block := range message.Content {
				switch block := block.(type) {
				case *ai.TextContent:
					said = append(said, block.Text)
				case *ai.ToolCall:
					args, _ := json.Marshal(block.Arguments)
					said = append(said, "[calls "+block.Name+" "+string(args)+"]")
				}
			}
			add("assistant", strings.Join(said, "\n"))
		case *ai.ToolResultMessage:
			text := ai.ContentText(message.Content)
			if len(text) > resultLimit {
				text = strings.ToValidUTF8(text[:resultLimit], "") + "\n[cut]"
			}
			add("result of "+message.ToolName, text)
		}
	}
	return parts, images, size
}
