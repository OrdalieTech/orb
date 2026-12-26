package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
)

// stream answers a request that offers no tools, such as a title or a summary, in an agy of its own.
// Conversations go through a Driver.
func (p *provider) stream(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
	if request.Tools != nil && len(*request.Tools) > 0 {
		return nil, errors.New("Gemini runs its own tools in a conversation; select a Gemini model to start one") //nolint:staticcheck // Product text.
	}
	return func(yield func(ai.AssistantMessageEvent, error) bool) {
		message, err := p.complete(ctx, model, request, options)
		if err != nil {
			yield(nil, err)
			return
		}
		if yield(ai.StartEvent{Partial: &ai.AssistantMessage{API: Name, Provider: Name, Model: model.ID, Content: ai.AssistantContent{}}}, nil) {
			yield(ai.DoneEvent{Reason: message.StopReason, Message: message}, nil)
		}
	}, nil
}

func (p *provider) complete(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
	home, config := "", engine.AgentLoopConfig{Model: model}
	if options != nil {
		home, config.Reasoning = selectedHome(options.Headers), options.Reasoning
	}
	env, err := agyEnv(p.env, home)
	if err != nil {
		return nil, err
	}
	// A folder that stays empty: the project's instructions are for conversations.
	cwd := filepath.Join(p.agentDir, "plugins", Name, "empty")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		return nil, err
	}

	var mu sync.Mutex
	var text strings.Builder
	message := &ai.AssistantMessage{API: Name, Provider: Name, Model: model.ID, StopReason: ai.StopReasonStop, Timestamp: time.Now().UnixMilli()}
	a, err := startAgent(ctx, spawnAgyACP, cwd, env, func(_ *agy, method string, params json.RawMessage) {
		_, update, ok := readUpdate(method, params)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch update.Kind {
		case "agent_message_chunk":
			text.WriteString(update.text())
		case "usage_update":
			if spent := update.Meta.Antigravity.TurnUsage; spent != nil {
				message.Usage = ai.Usage{}
				spent.addTo(&message.Usage, 1)
			}
		}
	}, func(*agy, string, json.RawMessage) (any, error) {
		return nil, &RPCError{Code: -32601, Message: "no tool runs here"}
	})
	if err != nil {
		return nil, err
	}
	defer a.proc.close()
	native := map[string]any{}
	if request.SystemPrompt != nil {
		native["systemPrompt"] = map[string]any{"append": *request.SystemPrompt}
	}
	var opened acpSession
	if err := a.call(ctx, "session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}, "_meta": map[string]any{"antigravity": native}}, &opened); err != nil {
		return nil, a.explain(err)
	}
	a.session = opened.SessionID
	a.setOptions(opened.ConfigOptions)
	if err := a.configure(ctx, config); err != nil {
		return nil, a.explain(err)
	}
	var blocks []acpPromptBlock
	if len(request.Messages) == 1 {
		if user, ok := request.Messages[0].(*ai.UserMessage); ok {
			said, images := userContent(user)
			blocks = append([]acpPromptBlock{{Type: "text", Text: said}}, images...)
		}
	}
	if blocks == nil {
		parts, images, _ := tell(request.Messages, handoffBytes)
		blocks = append([]acpPromptBlock{{Type: "text", Text: strings.Join(parts, "")}}, images...)
	}
	if err := a.rpc.Call(ctx, "session/prompt", map[string]any{"sessionId": a.session, "prompt": blocks}, nil); err != nil {
		return nil, a.explain(err)
	}
	mu.Lock()
	defer mu.Unlock()
	reply := strings.TrimSpace(text.String())
	if reply == "" {
		return nil, errors.New("Gemini gave no answer") //nolint:staticcheck // Product text.
	}
	message.Content = ai.AssistantContent{&ai.TextContent{Text: reply}}
	return message, nil
}
