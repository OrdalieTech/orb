package extension

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
	agentmemory "github.com/OrdalieTech/orb/plugins/memory/agent"
)

// changesTimeout bounds the cross-session memory delta read during BeforeAgentStart
// so a temporarily locked or checkpointing SQLite store cannot stall a user prompt.
var changesTimeout = 2 * time.Second

// Options configures the bundled memory extension.
type Options struct {
	ViewBytes      int
	CompactorModel string
	Peer           string
	StreamFn       engine.StreamFn
	Summarizer     memorysdk.Summarizer
	OnWrite        func()
}

// Extension attaches OptChat timeline memory to an agent using an explicit,
// instance-owned store. opts is variadic so 1-arg callers Extension(store)
// continue to work with sensible defaults.
func Extension(store memorysdk.Store, opts ...Options) extensions.Factory {
	var cfg Options
	if len(opts) > 0 {
		cfg = opts[0]
	}

	return func(api extensions.API) error {
		var rtOpts []agentmemory.Option
		if cfg.ViewBytes > 0 {
			rtOpts = append(rtOpts, agentmemory.WithViewBytes(cfg.ViewBytes))
		}
		if cfg.Peer != "" {
			rtOpts = append(rtOpts, agentmemory.WithPeer(cfg.Peer))
		}
		if cfg.Summarizer != nil {
			rtOpts = append(rtOpts, agentmemory.WithSummarizer(cfg.Summarizer))
		}
		if cfg.OnWrite != nil {
			rtOpts = append(rtOpts, agentmemory.WithOnWrite(cfg.OnWrite))
		}

		runtime, err := agentmemory.New(store, rtOpts...)
		if err != nil {
			return err
		}

		for _, tool := range runtime.Tools() {
			spec := tool.Spec()
			api.RegisterTool(extensions.ToolDefinition{
				Name: spec.Name, Label: spec.Label, Description: spec.Description,
				Parameters: spec.Parameters, ConstrainedSampling: spec.ConstrainedSampling,
				PrepareArguments: spec.PrepareArguments, ExecutionMode: spec.ExecutionMode,
				Execute: func(ctx context.Context, callID string, raw any, onUpdate engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
					return tool.Execute(ctx, callID, raw, onUpdate)
				},
			})
		}

		api.RegisterCommand("memory", extensions.Command{
			Name:        "memory",
			Description: "Inspect or compact OptChat memory (status, view, compact, search, zoom)",
			Handler: func(ctx context.Context, args string, cmdCtx extensions.CommandContext) error {
				out, err := handleMemoryCommand(ctx, store, runtime, args)
				if cmdCtx != nil && cmdCtx.UI() != nil {
					if err != nil {
						cmdCtx.UI().Notify("memory: "+err.Error(), extensions.NotifyError)
					} else {
						cmdCtx.UI().Notify(out, extensions.NotifyInfo)
					}
				}
				return err
			},
		})

		api.On(extensions.EventSessionStart, func(ctx context.Context, _ extensions.Event, extCtx extensions.Context) (any, error) {
			if extCtx != nil && extCtx.SessionManager() != nil {
				runtime.SetSession(extCtx.SessionManager().GetSessionID())
			}
			if cfg.Summarizer == nil && cfg.StreamFn != nil && strings.TrimSpace(cfg.CompactorModel) != "" && extCtx != nil {
				if sum := buildStreamSummarizer(cfg.StreamFn, extCtx.ModelRegistry(), cfg.CompactorModel); sum != nil {
					runtime.SetSummarizer(sum)
				}
			}
			runtime.StartCompactor(context.Background())
			return nil, runtime.Load(ctx)
		})

		api.On(extensions.EventSessionCompact, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			return nil, runtime.Load(ctx)
		})

		api.On(extensions.EventBeforeAgentStart, func(ctx context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.BeforeAgentStartEvent)
			var result extensions.BeforeAgentStartResult
			if prompt := runtime.SystemPrompt(event.SystemPrompt); prompt != event.SystemPrompt {
				result.SystemPrompt = &prompt
			}
			changesCtx, cancel := context.WithTimeout(ctx, changesTimeout)
			changes, err := runtime.Changes(changesCtx)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(changesCtx.Err(), context.DeadlineExceeded) {
					return nil, err
				}
				changes = ""
			}
			if changes != "" {
				result.Message = &extensions.CustomMessage{CustomType: "orb.memory", Content: changes}
			}
			if result.SystemPrompt == nil && result.Message == nil {
				return nil, nil
			}
			return result, nil
		})

		api.On(extensions.EventAgentEnd, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event, ok := raw.(extensions.AgentEndEvent)
			if !ok || len(event.Messages) == 0 {
				return nil, nil
			}
			msgs := make([]ai.Message, 0, len(event.Messages))
			for _, m := range event.Messages {
				if am, ok := m.(ai.Message); ok && am != nil {
					msgs = append(msgs, am)
				}
			}
			if len(msgs) > 0 {
				runtime.RecordTurnAsync(msgs)
			}
			return nil, nil
		})

		api.On(extensions.EventSessionShutdown, func(_ context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			runtime.Close()
			return nil, nil
		})

		return nil
	}
}

func handleMemoryCommand(ctx context.Context, store memorysdk.Store, runtime *agentmemory.Runtime, args string) (string, error) {
	fields := strings.Fields(args)
	sub := ""
	var rest []string
	if len(fields) > 0 {
		sub, rest = strings.ToLower(fields[0]), fields[1:]
	}

	switch sub {
	case "status":
		st, err := runtime.Status(ctx)
		if err != nil {
			return "", err
		}
		return formatStatus(st), nil
	case "view":
		return runtime.ViewText(ctx)
	case "compact":
		written, err := runtime.CompactNow(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Compacted memory (%d nodes written).", written), nil
	case "search":
		query := strings.TrimSpace(strings.Join(rest, " "))
		if query == "" {
			return "", fmt.Errorf("usage: /memory search <query>")
		}
		hits, err := memorysdk.Search(ctx, store, query, 20)
		if err != nil {
			return "", err
		}
		if len(hits) == 0 {
			return "No memory matches found.", nil
		}
		lines := make([]string, len(hits))
		for i, h := range hits {
			lines[i] = fmt.Sprintf("%s %s", h.Ref, h.Snippet)
		}
		return strings.Join(lines, "\n"), nil
	case "zoom":
		if len(rest) == 0 {
			return "", fmt.Errorf("usage: /memory zoom <id> [n] or /memory zoom <id>+<n>")
		}
		id, n, err := parseZoomArgs(rest)
		if err != nil {
			return "", err
		}
		return memorysdk.Zoom(ctx, store, id, n, 1, 0)
	default:
		st, err := runtime.Status(ctx)
		if err != nil {
			return "", err
		}
		return formatStatus(st) + "\nUsage: /memory [status | view | compact | search <query> | zoom <id> [n]]", nil
	}
}

func parseZoomArgs(args []string) (int, int, error) {
	if id, n, ok := memorysdk.ParseRef(args[0]); ok {
		return id, n, nil
	}
	id, err := strconv.Atoi(args[0])
	if err != nil || id < 0 {
		return 0, 0, fmt.Errorf("invalid id %q", args[0])
	}
	n := 1
	if len(args) > 1 {
		if n, err = strconv.Atoi(args[1]); err != nil || n < 1 {
			return 0, 0, fmt.Errorf("invalid span %q", args[1])
		}
	}
	return id, n, nil
}

func formatStatus(st agentmemory.Status) string {
	return fmt.Sprintf("Memory status: entries=%d nodes=%d profile=%d view=%d/%dB (low=%dB) peer=%s session=%s",
		st.Entries, st.Nodes, st.ProfileItems, st.ViewBytes, st.HighBytes, st.LowBytes, st.Peer, st.Session)
}

func buildStreamSummarizer(streamFn engine.StreamFn, registry extensions.ModelRegistry, modelSpec string) memorysdk.Summarizer {
	model := resolveCompactorModel(registry, modelSpec)
	if streamFn == nil || model == nil {
		return nil
	}
	m := *model
	return func(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
		stream, err := streamFn(ctx, &m, ai.Context{
			SystemPrompt: &systemPrompt,
			Messages:     []ai.Message{&ai.UserMessage{Content: ai.UserContent{Text: &userPrompt}, Timestamp: time.Now().UnixMilli()}},
		}, nil)
		if err != nil {
			return "", err
		}
		msg, err := ai.Collect(stream)
		if err != nil || msg == nil {
			return "", err
		}
		var parts []string
		for _, block := range msg.Content {
			if tb, ok := block.(*ai.TextContent); ok && tb != nil {
				if t := strings.TrimSpace(tb.Text); t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n"), nil
	}
}

func resolveCompactorModel(registry extensions.ModelRegistry, spec string) *ai.Model {
	if spec = strings.TrimSpace(spec); spec == "" || registry == nil {
		return nil
	}
	if provider, id, ok := strings.Cut(spec, "/"); ok {
		if m, found := registry.Find(strings.TrimSpace(provider), strings.TrimSpace(id)); found {
			return &m
		}
	}
	for _, m := range registry.Models() {
		if m.ID == spec {
			return &m
		}
	}
	return nil
}
