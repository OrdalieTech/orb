package runner_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/conformance/runner"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
)

type f10Fixture struct {
	ProductSummaryCases []struct {
		Mode           string  `json:"mode"`
		Stop           string  `json:"stop"`
		ModelMaxTokens float64 `json:"modelMaxTokens"`
		Expected       struct {
			Captures []struct {
				f10CapturedRequest
				RoutingPreserved bool `json:"routingPreserved"`
			} `json:"captures"`
			Output    string  `json:"output"`
			Error     string  `json:"error"`
			MaxTokens float64 `json:"maxTokens"`
		} `json:"expected"`
	} `json:"productSummaryCases"`
	SchemaVersion         int            `json:"schemaVersion"`
	TokenCases            []f10TokenCase `json:"tokenCases"`
	ProductTokenCases     []f10TokenCase `json:"productTokenCases"`
	ProjectedContextCases []struct {
		Name     string                       `json:"name"`
		Entries  []f10Entry                   `json:"entries"`
		Expected harness.ContextUsageEstimate `json:"expected"`
	} `json:"projectedContextCases"`
	ConversationCases  []f10ConversationCase  `json:"conversationCases"`
	ContextCases       []f10ContextCase       `json:"contextCases"`
	CutCases           []f10CutCase           `json:"cutCases"`
	PrepareCases       []f10PrepareCase       `json:"prepareCases"`
	BranchCases        []f10BranchCase        `json:"branchCases"`
	SummaryPromptCases []f10SummaryPromptCase `json:"summaryPromptCases"`
	BranchPromptCases  []f10BranchPromptCase  `json:"branchPromptCases"`
	CompactPromptCases []f10CompactPromptCase `json:"compactPromptCases"`
}

type f10TokenCase struct {
	Name     string          `json:"name"`
	Message  json.RawMessage `json:"message"`
	Expected int64           `json:"expected"`
}

type f10ConversationCase struct {
	Name     string            `json:"name"`
	Messages []json.RawMessage `json:"messages"`
	Expected string            `json:"expected"`
}

type f10ContextCase struct {
	Name     string                       `json:"name"`
	Messages []json.RawMessage            `json:"messages"`
	Expected harness.ContextUsageEstimate `json:"expected"`
}

type f10Entry struct {
	Type             string          `json:"type"`
	ID               string          `json:"id"`
	ParentID         *string         `json:"parentId"`
	Timestamp        string          `json:"timestamp"`
	Message          json.RawMessage `json:"message"`
	Summary          string          `json:"summary"`
	FirstKeptEntryID string          `json:"firstKeptEntryId"`
	TokensBefore     int64           `json:"tokensBefore"`
	Details          json.RawMessage `json:"details"`
	FromHook         bool            `json:"fromHook"`
	FromID           string          `json:"fromId"`
	CustomType       string          `json:"customType"`
	Content          json.RawMessage `json:"content"`
	Display          bool            `json:"display"`
	TargetID         string          `json:"targetId"`
	Replacement      json.RawMessage `json:"replacement"`
}

type f10CutCase struct {
	Name             string                 `json:"name"`
	Entries          []f10Entry             `json:"entries"`
	StartIndex       int                    `json:"startIndex"`
	EndIndex         int                    `json:"endIndex"`
	KeepRecentTokens int64                  `json:"keepRecentTokens"`
	Expected         harness.CutPointResult `json:"expected"`
}

type f10PrepareCase struct {
	Name     string                     `json:"name"`
	Entries  []f10Entry                 `json:"entries"`
	Settings harness.CompactionSettings `json:"settings"`
	Expected *f10PrepareExpected        `json:"expected"`
}

type f10PrepareExpected struct {
	FirstKeptEntryID    string   `json:"firstKeptEntryId"`
	SummaryRoles        []string `json:"summaryRoles"`
	PrefixRoles         []string `json:"prefixRoles"`
	SummaryConversation string   `json:"summaryConversation"`
	PrefixConversation  string   `json:"prefixConversation"`
	IsSplitTurn         bool     `json:"isSplitTurn"`
	TokensBefore        int64    `json:"tokensBefore"`
	PreviousSummary     *string  `json:"previousSummary"`
	ReadFiles           []string `json:"readFiles"`
	ModifiedFiles       []string `json:"modifiedFiles"`
}

type f10BranchCase struct {
	Name        string            `json:"name"`
	Entries     []f10Entry        `json:"entries"`
	OldLeafID   *string           `json:"oldLeafId"`
	TargetID    string            `json:"targetId"`
	TokenBudget int64             `json:"tokenBudget"`
	Expected    f10BranchExpected `json:"expected"`
}

type f10BranchExpected struct {
	EntryIDs         []string `json:"entryIds"`
	CommonAncestorID *string  `json:"commonAncestorId"`
	Roles            []string `json:"roles"`
	Conversation     string   `json:"conversation"`
	TotalTokens      int64    `json:"totalTokens"`
	ReadFiles        []string `json:"readFiles"`
	ModifiedFiles    []string `json:"modifiedFiles"`
}

type f10SummaryPromptCase struct {
	Input    f10SummaryPromptInput `json:"input"`
	Expected f10PromptExpected     `json:"expected"`
}

type f10SummaryPromptInput struct {
	Name               string            `json:"name"`
	Messages           []json.RawMessage `json:"messages"`
	ReserveTokens      int64             `json:"reserveTokens"`
	CustomInstructions string            `json:"customInstructions"`
	PreviousSummarySet bool              `json:"previousSummarySet"`
	PreviousSummary    string            `json:"previousSummary"`
	ThinkingLevel      string            `json:"thinkingLevel"`
}

type f10BranchPromptCase struct {
	Name     string                  `json:"name"`
	Input    f10BranchPromptInput    `json:"input"`
	Expected f10BranchPromptExpected `json:"expected"`
}

type f10BranchPromptInput struct {
	Entries             []f10Entry `json:"entries"`
	ReserveTokens       int64      `json:"reserveTokens"`
	CustomInstructions  string     `json:"customInstructions"`
	ReplaceInstructions bool       `json:"replaceInstructions"`
}

type f10BranchPromptExpected struct {
	Captured f10CapturedRequest          `json:"captured"`
	Output   harness.BranchSummaryResult `json:"output"`
}

type f10CompactPromptCase struct {
	Name     string                   `json:"name"`
	Input    f10CompactPromptInput    `json:"input"`
	Expected f10CompactPromptExpected `json:"expected"`
}

type f10CompactPromptInput struct {
	Entries             []f10Entry                 `json:"entries"`
	FirstKeptEntryID    string                     `json:"firstKeptEntryId"`
	MessagesToSummarize []json.RawMessage          `json:"messagesToSummarize"`
	TurnPrefixMessages  []json.RawMessage          `json:"turnPrefixMessages"`
	IsSplitTurn         bool                       `json:"isSplitTurn"`
	TokensBefore        int64                      `json:"tokensBefore"`
	PreviousSummary     *string                    `json:"previousSummary"`
	Settings            harness.CompactionSettings `json:"settings"`
}

type f10CompactPromptExpected struct {
	Captured []f10CapturedRequest `json:"captured"`
	Output   f10CompactionOutput  `json:"output"`
}

type f10CompactionOutput struct {
	Summary      string                    `json:"summary"`
	TokensBefore int64                     `json:"tokensBefore"`
	Usage        *ai.Usage                 `json:"usage"`
	Details      harness.CompactionDetails `json:"details"`
}

type f10PromptExpected struct {
	Captured f10CapturedRequest `json:"captured"`
	Output   string             `json:"output"`
}

type f10CapturedRequest struct {
	Context struct {
		SystemPrompt string            `json:"systemPrompt"`
		Messages     []json.RawMessage `json:"messages"`
	} `json:"context"`
	Options struct {
		MaxTokens      float64 `json:"maxTokens"`
		Reasoning      string  `json:"reasoning"`
		Signal         string  `json:"signal"`
		CacheRetention string  `json:"cacheRetention"`
		SessionID      string  `json:"sessionId"`
	} `json:"options"`
}

type f10ActualCapture struct {
	SystemPrompt   string
	Prompt         string
	MaxTokens      float64
	Reasoning      string
	CacheRetention string
	SessionID      string
}

func TestF10TokenAndConversationFixturesMatchUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	for _, fixtureCase := range append(fixture.TokenCases, fixture.ProductTokenCases...) {
		fixtureCase := fixtureCase
		t.Run("tokens/"+fixtureCase.Name, func(t *testing.T) {
			message := f10Message(t, fixtureCase.Message)
			if got := harness.EstimateTokens(message); got != fixtureCase.Expected {
				t.Fatalf("token estimate = %d, want %d", got, fixtureCase.Expected)
			}
			if system, ok := message.(*ai.SystemMessage); ok {
				for _, variant := range []engine.AgentMessage{*system, fixtureCase.Message, []byte(fixtureCase.Message)} {
					if got := harness.EstimateTokens(variant); got != fixtureCase.Expected {
						t.Fatalf("%T system estimate = %d, want %d", variant, got, fixtureCase.Expected)
					}
				}
			}
		})
	}
	for _, fixtureCase := range fixture.ConversationCases {
		fixtureCase := fixtureCase
		t.Run("conversation/"+fixtureCase.Name, func(t *testing.T) {
			got := harness.SerializeConversation(f10Messages(t, fixtureCase.Messages))
			if got != fixtureCase.Expected {
				t.Fatalf("conversation mismatch:\n%s", runner.ByteDiff([]byte(fixtureCase.Expected), []byte(got)))
			}
		})
	}
}

func TestF10ContextAndCutBoundariesMatchUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	for _, fixtureCase := range fixture.ContextCases {
		fixtureCase := fixtureCase
		t.Run("context/"+fixtureCase.Name, func(t *testing.T) {
			got := harness.EstimateContextTokens(f10Messages(t, fixtureCase.Messages))
			if !reflect.DeepEqual(got, fixtureCase.Expected) {
				t.Fatalf("context estimate = %+v, want %+v", got, fixtureCase.Expected)
			}
		})
	}
	for _, fixtureCase := range fixture.ProjectedContextCases {
		t.Run("projected-context/"+fixtureCase.Name, func(t *testing.T) {
			got := harness.EstimateProjectedContextTokens(f10Entries(t, fixtureCase.Entries))
			if !reflect.DeepEqual(got, fixtureCase.Expected) {
				t.Fatalf("projected context = %+v, want %+v", got, fixtureCase.Expected)
			}
		})
	}
	for _, fixtureCase := range fixture.CutCases {
		fixtureCase := fixtureCase
		t.Run("cut/"+fixtureCase.Name, func(t *testing.T) {
			got := harness.FindCutPoint(f10Entries(t, fixtureCase.Entries), fixtureCase.StartIndex, fixtureCase.EndIndex, fixtureCase.KeepRecentTokens)
			if got != fixtureCase.Expected {
				t.Fatalf("cut point = %+v, want %+v", got, fixtureCase.Expected)
			}
		})
	}
}

func TestF10CompactionPreparationMatchesUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	for _, fixtureCase := range fixture.PrepareCases {
		fixtureCase := fixtureCase
		t.Run(fixtureCase.Name, func(t *testing.T) {
			prepared, err := harness.PrepareCompaction(f10Entries(t, fixtureCase.Entries), fixtureCase.Settings)
			if err != nil {
				t.Fatalf("prepare compaction: %v", err)
			}
			if fixtureCase.Expected == nil {
				if prepared != nil {
					t.Fatalf("prepared = %+v, want nil", prepared)
				}
				return
			}
			if prepared == nil {
				t.Fatal("prepared = nil")
			}
			readFiles, modifiedFiles := f10FileLists(prepared.FileOps)
			got := f10PrepareExpected{
				FirstKeptEntryID: prepared.FirstKeptEntryID, SummaryRoles: f10Roles(t, prepared.MessagesToSummarize),
				PrefixRoles: f10Roles(t, prepared.TurnPrefixMessages), SummaryConversation: harness.SerializeConversation(prepared.MessagesToSummarize),
				PrefixConversation: harness.SerializeConversation(prepared.TurnPrefixMessages), IsSplitTurn: prepared.IsSplitTurn,
				TokensBefore: prepared.TokensBefore, PreviousSummary: prepared.PreviousSummary,
				ReadFiles: readFiles, ModifiedFiles: modifiedFiles,
			}
			if !reflect.DeepEqual(got, *fixtureCase.Expected) {
				t.Fatalf("preparation mismatch\nwant: %+v\n got: %+v", *fixtureCase.Expected, got)
			}
		})
	}
}

func TestF10BranchSelectionMatchesUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	for _, fixtureCase := range fixture.BranchCases {
		fixtureCase := fixtureCase
		t.Run(fixtureCase.Name, func(t *testing.T) {
			collected, err := harness.CollectEntriesForBranchSummary(f10Entries(t, fixtureCase.Entries), fixtureCase.OldLeafID, &fixtureCase.TargetID)
			if err != nil {
				t.Fatalf("collect entries: %v", err)
			}
			ids := make([]string, len(collected.Entries))
			for index, entry := range collected.Entries {
				ids[index] = entry.ID
			}
			prepared := harness.PrepareBranchEntries(collected.Entries, float64(fixtureCase.TokenBudget))
			readFiles, modifiedFiles := f10FileLists(prepared.FileOps)
			got := f10BranchExpected{
				EntryIDs: ids, CommonAncestorID: collected.CommonAncestorID, Roles: f10Roles(t, prepared.Messages),
				Conversation: harness.SerializeConversation(prepared.Messages), TotalTokens: prepared.TotalTokens,
				ReadFiles: readFiles, ModifiedFiles: modifiedFiles,
			}
			if !reflect.DeepEqual(got, fixtureCase.Expected) {
				t.Fatalf("branch selection mismatch\nwant: %+v\n got: %+v", fixtureCase.Expected, got)
			}
		})
	}
}

func TestF10SummaryPromptsMatchUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	model := f10Model()
	for _, fixtureCase := range fixture.SummaryPromptCases {
		fixtureCase := fixtureCase
		t.Run(fixtureCase.Input.Name, func(t *testing.T) {
			var captured f10ActualCapture
			complete := f10Completion(&captured, "summary output")
			var previousSummary *string
			if fixtureCase.Input.PreviousSummarySet {
				value := fixtureCase.Input.PreviousSummary
				previousSummary = &value
			}
			got, err := harness.GenerateSummary(context.Background(), f10Messages(t, fixtureCase.Input.Messages), model, complete,
				fixtureCase.Input.ReserveTokens, fixtureCase.Input.CustomInstructions, previousSummary, ai.ModelThinkingLevel(fixtureCase.Input.ThinkingLevel))
			if err != nil {
				t.Fatalf("generate summary: %v", err)
			}
			assertF10Capture(t, captured, fixtureCase.Expected.Captured)
			if got != fixtureCase.Expected.Output {
				t.Fatalf("summary output = %q, want %q", got, fixtureCase.Expected.Output)
			}
		})
	}
}

func TestF10BranchAndSplitTurnPromptsMatchUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	model := f10Model()
	for _, fixtureCase := range fixture.BranchPromptCases {
		fixtureCase := fixtureCase
		t.Run("branch/"+fixtureCase.Name, func(t *testing.T) {
			var captured f10ActualCapture
			got, err := harness.GenerateBranchSummary(context.Background(), f10Entries(t, fixtureCase.Input.Entries), harness.GenerateBranchSummaryOptions{
				Model: model, Complete: f10Completion(&captured, "branch output"), CustomInstructions: fixtureCase.Input.CustomInstructions,
				ReplaceInstructions: fixtureCase.Input.ReplaceInstructions, ReserveTokens: &fixtureCase.Input.ReserveTokens,
			})
			if err != nil {
				t.Fatalf("generate branch summary: %v", err)
			}
			assertF10Capture(t, captured, fixtureCase.Expected.Captured)
			if !reflect.DeepEqual(*got, fixtureCase.Expected.Output) {
				t.Fatalf("branch output = %+v, want %+v", *got, fixtureCase.Expected.Output)
			}
		})
	}

	for _, fixtureCase := range fixture.CompactPromptCases {
		fixtureCase := fixtureCase
		t.Run("compact/"+fixtureCase.Name, func(t *testing.T) {
			captures := make([]f10ActualCapture, 0, 2)
			complete := func(_ context.Context, _ *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
				capture := f10Capture(request, options)
				captures = append(captures, capture)
				output := "history summary"
				if strings.HasPrefix(capture.Prompt, "# Conversation\n") {
					output = "prefix summary"
				}
				return f10Response(output), nil
			}
			prepared := &harness.CompactionPreparation{
				FirstKeptEntryID: fixtureCase.Input.FirstKeptEntryID, MessagesToSummarize: f10Messages(t, fixtureCase.Input.MessagesToSummarize),
				TurnPrefixMessages: f10Messages(t, fixtureCase.Input.TurnPrefixMessages), IsSplitTurn: fixtureCase.Input.IsSplitTurn,
				TokensBefore: fixtureCase.Input.TokensBefore, PreviousSummary: fixtureCase.Input.PreviousSummary,
				FileOps:  harness.FileOperations{Read: map[string]struct{}{}, Written: map[string]struct{}{}, Edited: map[string]struct{}{}},
				Settings: fixtureCase.Input.Settings,
			}
			if len(fixtureCase.Input.Entries) > 0 {
				want := prepared
				var err error
				prepared, err = harness.PrepareLegacyCompaction(f10Entries(t, fixtureCase.Input.Entries), fixtureCase.Input.Settings)
				if err != nil || prepared == nil {
					t.Fatalf("prepare compaction = %#v, %v", prepared, err)
				}
				if prepared.FirstKeptEntryID != want.FirstKeptEntryID || prepared.IsSplitTurn != want.IsSplitTurn ||
					!reflect.DeepEqual(f10Roles(t, prepared.MessagesToSummarize), f10Roles(t, want.MessagesToSummarize)) ||
					!reflect.DeepEqual(f10Roles(t, prepared.TurnPrefixMessages), f10Roles(t, want.TurnPrefixMessages)) {
					t.Fatalf("compaction partitions differ from upstream: %#v", prepared)
				}
			}
			routing := "00000000-0000-7000-8000-000000000000"
			got, err := harness.CompactProduct(context.Background(), prepared, model, complete, "", ai.ModelThinkingHigh, &routing)
			if err != nil {
				t.Fatalf("compact: %v", err)
			}
			if len(captures) != len(fixtureCase.Expected.Captured) {
				t.Fatalf("captures = %d, want %d", len(captures), len(fixtureCase.Expected.Captured))
			}
			for index := range captures {
				assertF10Capture(t, captures[index], fixtureCase.Expected.Captured[index])
			}
			details, ok := got.Details.(harness.CompactionDetails)
			if !ok {
				t.Fatalf("compaction details = %T, want harness.CompactionDetails", got.Details)
			}
			output := f10CompactionOutput{Summary: got.Summary, TokensBefore: got.TokensBefore, Usage: got.Usage, Details: details}
			if !reflect.DeepEqual(output, fixtureCase.Expected.Output) {
				t.Fatalf("compaction output = %+v, want %+v", output, fixtureCase.Expected.Output)
			}
		})
	}
}

func loadF10Fixture(t testing.TB) f10Fixture {
	t.Helper()
	manifest := runner.LoadManifest(t, "F10")
	if manifest.Family != "F10" || manifest.Generator != "conformance/extract/f10-compaction.ts" {
		t.Fatalf("unexpected F10 manifest: %+v", manifest)
	}
	var fixture f10Fixture
	runner.LoadJSON(t, "F10", "cases.json", &fixture)
	if fixture.SchemaVersion != 1 || len(fixture.TokenCases) != 8 || len(fixture.CutCases) != 6 || len(fixture.SummaryPromptCases) != 3 || len(fixture.CompactPromptCases) != 2 || len(fixture.ProductTokenCases) != 4 || len(fixture.ProjectedContextCases) != 4 {
		t.Fatalf("unexpected F10 fixture header: version=%d token=%d cut=%d prompts=%d compact=%d", fixture.SchemaVersion, len(fixture.TokenCases), len(fixture.CutCases), len(fixture.SummaryPromptCases), len(fixture.CompactPromptCases))
	}
	return fixture
}

func f10Message(t testing.TB, raw json.RawMessage) engine.AgentMessage {
	t.Helper()
	if message, err := ai.UnmarshalMessage(raw); err == nil {
		return message
	}
	var envelope struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode message role: %v", err)
	}
	switch envelope.Role {
	case "custom":
		var message harness.CustomMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			t.Fatalf("decode custom message: %v", err)
		}
		return &message
	case "bashExecution":
		var message harness.BashExecutionMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			t.Fatalf("decode bash message: %v", err)
		}
		return &message
	case "branchSummary", "compactionSummary":
		var message harness.SummaryMessage
		if err := json.Unmarshal(raw, &message); err != nil {
			t.Fatalf("decode summary message: %v", err)
		}
		return &message
	default:
		t.Fatalf("unsupported fixture message role %q", envelope.Role)
		return nil
	}
}

func f10Messages(t testing.TB, raw []json.RawMessage) engine.AgentMessages {
	t.Helper()
	messages := make(engine.AgentMessages, len(raw))
	for index, message := range raw {
		messages[index] = f10Message(t, message)
	}
	return messages
}

func f10Entries(t testing.TB, entries []f10Entry) []harness.SessionEntry {
	t.Helper()
	converted := make([]harness.SessionEntry, len(entries))
	for index, entry := range entries {
		var message engine.AgentMessage
		if len(entry.Message) > 0 {
			message = f10Message(t, entry.Message)
		}
		var details any
		if len(entry.Details) > 0 {
			if err := json.Unmarshal(entry.Details, &details); err != nil {
				t.Fatalf("decode entry details: %v", err)
			}
		}
		var content any
		if len(entry.Content) > 0 {
			if err := json.Unmarshal(entry.Content, &content); err != nil {
				t.Fatalf("decode entry content: %v", err)
			}
		}
		converted[index] = harness.SessionEntry{
			Type: entry.Type, ID: entry.ID, ParentID: entry.ParentID, Timestamp: entry.Timestamp, Message: message,
			Summary: entry.Summary, FirstKeptEntryID: entry.FirstKeptEntryID, TokensBefore: float64(entry.TokensBefore),
			Details: details, FromHook: entry.FromHook, FromID: entry.FromID, CustomType: entry.CustomType,
			Content: content, Display: entry.Display, TargetID: entry.TargetID, Replaces: len(entry.Replacement) > 0 && string(entry.Replacement) != "null",
		}
	}
	return converted
}

func f10Roles(t testing.TB, messages engine.AgentMessages) []string {
	t.Helper()
	roles := make([]string, len(messages))
	for index, message := range messages {
		encoded, err := ai.Marshal(message)
		if err != nil {
			t.Fatalf("marshal message role: %v", err)
		}
		var envelope struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(encoded, &envelope); err != nil {
			t.Fatalf("decode marshaled role: %v", err)
		}
		roles[index] = envelope.Role
	}
	return roles
}

func f10FileLists(operations harness.FileOperations) ([]string, []string) {
	modified := make(map[string]struct{}, len(operations.Written)+len(operations.Edited))
	for file := range operations.Written {
		modified[file] = struct{}{}
	}
	for file := range operations.Edited {
		modified[file] = struct{}{}
	}
	readFiles := make([]string, 0, len(operations.Read))
	for file := range operations.Read {
		if _, changed := modified[file]; !changed {
			readFiles = append(readFiles, file)
		}
	}
	modifiedFiles := make([]string, 0, len(modified))
	for file := range modified {
		modifiedFiles = append(modifiedFiles, file)
	}
	sort.Strings(readFiles)
	sort.Strings(modifiedFiles)
	return readFiles, modifiedFiles
}

func f10Model() *ai.Model {
	return &ai.Model{
		ID: "fixture-model", Name: "Fixture", API: ai.APIOpenAIResponses, Provider: "fixture",
		BaseURL: "https://fixture.invalid", Reasoning: true, ContextWindow: 4096, MaxTokens: 300,
	}
}

func f10Completion(captured *f10ActualCapture, output string) harness.CompleteFunc {
	return func(_ context.Context, _ *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		*captured = f10Capture(request, options)
		return f10Response(output), nil
	}
}

func f10Capture(request ai.Context, options *ai.SimpleStreamOptions) f10ActualCapture {
	captured := f10ActualCapture{}
	if request.SystemPrompt != nil {
		captured.SystemPrompt = *request.SystemPrompt
	}
	if len(request.Messages) > 0 {
		if user, ok := request.Messages[0].(*ai.UserMessage); ok && len(user.Content.Blocks) > 0 {
			if text, ok := user.Content.Blocks[0].(*ai.TextContent); ok {
				captured.Prompt = text.Text
			}
		}
	}
	if options != nil {
		if options.MaxTokens != nil {
			captured.MaxTokens = *options.MaxTokens
		}
		if options.Reasoning != nil {
			captured.Reasoning = string(*options.Reasoning)
		}
		if options.CacheRetention != nil {
			captured.CacheRetention = string(*options.CacheRetention)
		}
		if options.SessionID != nil {
			captured.SessionID = *options.SessionID
		}
	}
	return captured
}

func assertF10Capture(t testing.TB, got f10ActualCapture, expected f10CapturedRequest) {
	t.Helper()
	expectedMessages := make(ai.MessageList, 0, len(expected.Context.Messages))
	for _, raw := range expected.Context.Messages {
		message, err := ai.UnmarshalMessage(raw)
		if err != nil {
			t.Fatalf("decode expected capture message: %v", err)
		}
		expectedMessages = append(expectedMessages, message)
	}
	systemPrompt := expected.Context.SystemPrompt
	if current := ai.CurrentSystemPrompt(expectedMessages); current != "" {
		systemPrompt = current
	}
	want := f10ActualCapture{
		SystemPrompt:   systemPrompt,
		MaxTokens:      expected.Options.MaxTokens,
		Reasoning:      expected.Options.Reasoning,
		CacheRetention: expected.Options.CacheRetention,
	}
	for _, message := range expectedMessages {
		if user, ok := message.(*ai.UserMessage); ok && len(user.Content.Blocks) > 0 {
			if text, ok := user.Content.Blocks[0].(*ai.TextContent); ok {
				want.Prompt = text.Text
				break
			}
		}
	}
	if expected.Options.SessionID != "" {
		if !f10UUIDv7(expected.Options.SessionID) {
			t.Fatalf("fixture sessionId = %q, want UUIDv7", expected.Options.SessionID)
		}
		if !f10UUIDv7(got.SessionID) {
			t.Fatalf("captured sessionId = %q, want UUIDv7", got.SessionID)
		}
		got.SessionID = ""
	} else if got.SessionID != "" {
		t.Fatalf("captured unexpected sessionId %q", got.SessionID)
	}
	if got != want {
		if got.Prompt != want.Prompt {
			t.Fatalf("prompt mismatch:\n%s", runner.ByteDiff([]byte(want.Prompt), []byte(got.Prompt)))
		}
		t.Fatalf("capture = %+v, want %+v", got, want)
	}
}

func f10UUIDv7(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' ||
		value[14] != '7' || !strings.ContainsRune("89ab", rune(value[19])) {
		return false
	}
	for index, character := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			continue
		}
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}

func f10Response(text string) *ai.AssistantMessage {
	return &ai.AssistantMessage{
		Content:    ai.AssistantContent{&ai.TextContent{Text: text}},
		Usage:      ai.Usage{Input: 10, Output: 5, TotalTokens: 15, Cost: ai.Cost{}},
		StopReason: ai.StopReasonStop,
	}
}

func TestF10ProductSummarySafetyMatchesUpstream(t *testing.T) {
	fixture := loadF10Fixture(t)
	if len(fixture.ProductSummaryCases) != 14 {
		t.Fatalf("product summary cases = %d, want 14", len(fixture.ProductSummaryCases))
	}
	for _, item := range fixture.ProductSummaryCases {
		t.Run(item.Mode+"-"+item.Stop+"-"+fmt.Sprint(item.ModelMaxTokens), func(t *testing.T) {
			model := f10Model()
			model.MaxTokens = item.ModelMaxTokens
			routing := "11111111-1111-7111-8111-111111111111"
			var captures []f10ActualCapture
			complete := func(_ context.Context, _ *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
				captures = append(captures, f10Capture(request, options))
				response := f10Response("summary output")
				response.StopReason = ai.StopReason(item.Stop)
				if item.Stop == "error" {
					text := "provider failed"
					response.ErrorMessage = &text
				}
				if item.Stop == "tool" {
					response.StopReason = ai.StopReasonToolUse
					response.Content = ai.AssistantContent{&ai.ToolCall{ID: "call", Name: "read", Arguments: map[string]any{}}}
				}
				return response, nil
			}
			message := &ai.UserMessage{Content: ai.NewUserContent(&ai.TextContent{Text: "work"})}
			var output string
			var err error
			if strings.HasPrefix(item.Mode, "branch") {
				result, callErr := harness.GenerateProductBranchSummary(context.Background(), []harness.SessionEntry{{Type: "message", ID: "user", Message: message}}, harness.GenerateBranchSummaryOptions{Model: model, Complete: complete})
				err = callErr
				if result != nil {
					output = result.Summary
				}
			} else {
				previous := "previous summary"
				prep := &harness.CompactionPreparation{FirstKeptEntryID: "keep", MessagesToSummarize: engine.AgentMessages{message}, PreviousSummary: &previous, Settings: harness.CompactionSettings{Enabled: true, ReserveTokens: 400, KeepRecentTokens: 100}}
				if item.Mode == "prefix" {
					prep.MessagesToSummarize = nil
					prep.TurnPrefixMessages = engine.AgentMessages{message}
					prep.IsSplitTurn = true
				}
				result, callErr := harness.CompactProduct(context.Background(), prep, model, complete, "", ai.ModelThinkingOff, &routing)
				err = callErr
				if result != nil {
					output = result.Summary
				}
			}
			if item.Mode == "branch-limit" {
				if err != nil || len(captures) != 1 || captures[0].MaxTokens != item.Expected.MaxTokens {
					t.Fatalf("branch limit = %#v, error %v", captures, err)
				}
				return
			}
			actualError := ""
			if err != nil {
				actualError = err.Error()
			}
			if actualError != item.Expected.Error || output != item.Expected.Output {
				t.Fatalf("summary = %q, error %q; want %q, %q", output, actualError, item.Expected.Output, item.Expected.Error)
			}
			if len(captures) != len(item.Expected.Captures) {
				t.Fatalf("captures = %d, want %d", len(captures), len(item.Expected.Captures))
			}
			for i, want := range item.Expected.Captures {
				assertF10Capture(t, captures[i], want.f10CapturedRequest)
				if (captures[i].SessionID == routing) != want.RoutingPreserved {
					t.Fatalf("routing ID = %s", captures[i].SessionID)
				}
			}
		})
	}
}
