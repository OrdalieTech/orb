package persistent

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/document"
)

var readOnlyTools = []string{"read", "grep", "find", "ls"}

// TeamTask is one read-only specialist assignment in a persistent_team batch.
type TeamTask struct {
	Role string `json:"role"`
	Task string `json:"task"`
}

// TeamReport is the ordered result of one specialist assignment.
type TeamReport struct {
	Role   string `json:"role"`
	Status string `json:"status"` // "ok" or "error"
	Report string `json:"report,omitempty"`
	Error  string `json:"error,omitempty"`
}

// WorkerFunc runs one read-only specialist assignment; injectable in tests.
type WorkerFunc func(ctx context.Context, parent extensions.Context, task TeamTask) (string, error)

// runReadOnlySpecialist executes a fresh-context child session locked strictly to read-only tools.
func runReadOnlySpecialist(ctx context.Context, parent extensions.Context, injected engine.StreamFn, task TeamTask) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = "", fmt.Errorf("specialist stopped: %v", recovered)
		}
	}()
	options := agent.AgentSessionOptions{}
	if injected != nil {
		options.StreamFn = injected
	} else {
		parentReg := parent.ModelRegistry()
		if parentReg == nil {
			return "", fmt.Errorf("persistent_team: parent has no model registry")
		}
		reg, ok := parentReg.(*config.ModelRegistry)
		if !ok {
			return "", fmt.Errorf("persistent_team: unsupported parent model registry %T", parentReg)
		}
		options.ModelRegistry = reg
	}
	model := parent.Model()
	if model == nil {
		return "", fmt.Errorf("persistent_team: parent has no model")
	}
	settings, err := config.NewSettingsManager(parent.CWD(), config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		return "", err
	}
	manager, err := sessionstore.InMemory(parent.CWD())
	if err != nil {
		return "", err
	}
	sysPrompt := fmt.Sprintf("You are a read-only persistent-mode specialist (%s). Inspect the workspace and report concise, concrete evidence with file paths and line numbers. Do not claim to edit files or run commands.", task.Role)
	options.CWD = parent.CWD()
	options.Model = model
	options.Tools = append([]string(nil), readOnlyTools...)
	options.SessionManager = manager
	options.Settings = settings
	options.Resources = &agent.Resources{SystemPrompt: &sysPrompt}

	created, err := agent.NewAgentSession(options)
	if err != nil {
		return "", err
	}
	defer created.Session.Dispose()

	if err := created.Session.PromptSync(ctx, strings.TrimSpace(task.Task)); err != nil {
		return "", err
	}
	state := created.Session.State()
	if len(state.Messages) > 0 {
		if assistant, ok := state.Messages[len(state.Messages)-1].(*ai.AssistantMessage); ok &&
			(assistant.StopReason == ai.StopReasonError || assistant.StopReason == ai.StopReasonAborted) {
			failure := string(assistant.StopReason)
			if assistant.ErrorMessage != nil && strings.TrimSpace(*assistant.ErrorMessage) != "" {
				failure = *assistant.ErrorMessage
			}
			return "", fmt.Errorf("specialist failed: %s", failure)
		}
	}
	text := created.Session.GetLastAssistantText()
	if text == nil || strings.TrimSpace(*text) == "" {
		return "", fmt.Errorf("specialist returned no output")
	}
	return strings.TrimSpace(*text), nil
}

// runTeamBatch executes up to parallelLimit read-only specialists concurrently and returns ordered reports.
func runTeamBatch(ctx context.Context, parent extensions.Context, tasks []TeamTask, parallelLimit int, worker WorkerFunc) []TeamReport {
	if parallelLimit < 1 {
		parallelLimit = DefaultMaxParallelAgents
	}
	reports := make([]TeamReport, len(tasks))
	sem := make(chan struct{}, parallelLimit)
	var wg sync.WaitGroup
	for i, task := range tasks {
		wg.Add(1)
		go func(idx int, t TeamTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				reports[idx] = TeamReport{Role: t.Role, Status: "error", Error: ctx.Err().Error()}
				return
			}
			defer func() { <-sem }()
			out, err := worker(ctx, parent, t)
			if err != nil {
				reports[idx] = TeamReport{Role: t.Role, Status: "error", Error: err.Error()}
				return
			}
			reports[idx] = TeamReport{Role: t.Role, Status: "ok", Report: out}
		}(i, task)
	}
	wg.Wait()
	return reports
}
