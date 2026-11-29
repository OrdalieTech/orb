package extension

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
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
			if cfg.Summarizer == nil && extCtx != nil {
				runtime.SetSummarizer(buildLazySummarizer(extCtx, cfg.StreamFn, cfg.CompactorModel))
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
					if asst, ok := am.(*ai.AssistantMessage); ok && isRateLimitError(asst.ErrorMessage) {
						runtime.NotifyInteractive429()
					}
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

func isRateLimitError(errMsg *string) bool {
	if errMsg == nil {
		return false
	}
	lower := strings.ToLower(*errMsg)
	return strings.Contains(lower, "429") || strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many requests")
}

const compactorProviderCooldown = 5 * time.Minute

func isUnsupportedProviderError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unavailable") ||
		strings.Contains(lower, "does not support") ||
		strings.Contains(lower, "not supported") ||
		strings.Contains(lower, "unsupported api") ||
		strings.Contains(lower, "permission_error") ||
		strings.Contains(lower, "(403)") ||
		strings.Contains(lower, "forbidden")
}

// buildLazySummarizer resolves the compactor pool dynamically at compaction time
// using SelectCompactorPool and round-robins across healthy providers with
// automatic failover, 5-minute transient cooldown, and permanent skip for
// non-streamable/unsupported providers.
func buildLazySummarizer(extCtx extensions.Context, streamFn engine.StreamFn, explicit string) memorysdk.Summarizer {
	var (
		mu            sync.Mutex
		rrCursor      uint64
		cooldownUntil = make(map[string]time.Time)
		unsupported   = make(map[string]bool)
	)

	return func(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
		if extCtx == nil {
			return "", errors.New("memory: no extension context available for compaction")
		}
		registry := extCtx.ModelRegistry()
		var available []ai.Model
		if registry != nil {
			available = registry.Available(nil)
		}
		pool := agentmemory.SelectCompactorPool(extCtx.Model(), available, explicit)
		if len(pool) == 0 {
			return "", errors.New("memory: compactor model disabled or unavailable")
		}

		sys := systemPrompt
		aiCtx := ai.Context{
			SystemPrompt: &sys,
			Messages: ai.MessageList{
				&ai.UserMessage{
					Content:   ai.NewUserText(userPrompt),
					Timestamp: time.Now().UnixMilli(),
				},
			},
		}

		mu.Lock()
		start := int(rrCursor % uint64(len(pool)))
		rrCursor++
		mu.Unlock()

		maxTok := float64(200)
		var lastErr error
		now := time.Now()

		for i := 0; i < len(pool); i++ {
			candidate := pool[(start+i)%len(pool)]
			prov := string(candidate.Provider)

			mu.Lock()
			isUnsup := unsupported[prov]
			cdUntil := cooldownUntil[prov]
			mu.Unlock()
			if isUnsup || now.Before(cdUntil) {
				continue
			}

			var (
				stream ai.AssistantMessageEventStream
				err    error
			)
			if streamFn != nil {
				opts := &ai.SimpleStreamOptions{
					StreamOptions: ai.StreamOptions{MaxTokens: &maxTok},
				}
				stream, err = streamFn(ctx, &candidate, aiCtx, opts)
			} else {
				if registry == nil {
					return "", errors.New("memory: no model registry available for compaction")
				}
				request, opts := toolutil.ModelRequest(ctx, registry, &candidate)
				if opts == nil {
					opts = &ai.SimpleStreamOptions{}
				}
				opts.MaxTokens = &maxTok
				opts.SessionID = new("orb-memory-compact")
				opts.Reasoning = nil
				stream, err = registry.StreamSimple(ctx, &request, aiCtx, opts)
			}

			var reply *ai.AssistantMessage
			if err == nil {
				reply, err = ai.Collect(stream)
			}
			if err == nil && (reply == nil || reply.StopReason == ai.StopReasonError || reply.StopReason == ai.StopReasonAborted) {
				if reply != nil && reply.ErrorMessage != nil && *reply.ErrorMessage != "" {
					err = errors.New(*reply.ErrorMessage)
				} else {
					err = errors.New("memory: compactor stream failed")
				}
			}
			if err == nil {
				return strings.TrimSpace(ai.ContentText(reply.Content)), nil
			}

			lastErr = err
			mu.Lock()
			if isUnsupportedProviderError(err) {
				unsupported[prov] = true
			} else {
				cooldownUntil[prov] = time.Now().Add(compactorProviderCooldown)
			}
			mu.Unlock()
		}

		if lastErr != nil {
			return "", fmt.Errorf("memory: all compactor providers failed (last: %w)", lastErr)
		}
		return "", errors.New("memory: all compactor providers are on cooldown or unsupported")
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
	case "", "status":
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
			lines[i] = fmt.Sprintf("%s [%s] %s", h.Key, h.Kind, h.Snippet)
		}
		return strings.Join(lines, "\n"), nil
	case "zoom":
		if len(rest) == 0 {
			return "", fmt.Errorf("usage: /memory zoom <ref> [depth] [offset]")
		}
		ref := rest[0]
		depth := 1
		offset := 0
		if len(rest) > 1 {
			if d, err := strconv.Atoi(rest[1]); err == nil && d > 0 {
				depth = d
			}
		}
		if len(rest) > 2 {
			if o, err := strconv.Atoi(rest[2]); err == nil && o >= 0 {
				offset = o
			}
		}
		return memorysdk.Zoom(ctx, store, ref, depth, offset)
	default:
		return "", fmt.Errorf("unknown /memory subcommand %q (expected status, view, compact, search, zoom)", sub)
	}
}

func formatStatus(st agentmemory.Status) string {
	return fmt.Sprintf("Memory: %d turns, %d summary nodes, %d profile items | view=%d/%d B (low=%d B) | peer=%s session=%s",
		st.Turns, st.Nodes, st.ProfileItems, st.ViewBytes, st.HighBytes, st.LowBytes, st.Peer, st.Session)
}
