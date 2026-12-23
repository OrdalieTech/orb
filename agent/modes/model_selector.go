package modes

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/ai"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/tui"

	theme "github.com/OrdalieTech/orb/agent/modes/theme"
)

const modelSelectorMaxVisible = 10

type modelSelectorScope string

const (
	modelScopeAll    modelSelectorScope = "all"
	modelScopeScoped modelSelectorScope = "scoped"
)

// modelSelectorItem is a model, or the row that stands for the older ones when it has no id.
type modelSelectorItem struct {
	model ai.Model
	score float64
	older bool
}

// ModelSelectorComponent is the searchable picker used only by /model.
type ModelSelectorComponent struct {
	container        *tui.Container
	searchInput      *tui.Input
	listContainer    *tui.Container
	scopeText        *tui.Text
	allModels        []modelSelectorItem
	best             float64 // the best score listed, which the bars measure against
	older            bool    // the older models are listed too
	scopedModels     []modelSelectorItem
	activeModels     []modelSelectorItem
	filteredModels   []modelSelectorItem
	selectedIndex    int
	window           tui.ListWindow
	currentModel     *ai.Model
	defaultModel     *ai.Model // the one new sessions start on, marked default
	scope            modelSelectorScope
	onSelect         func(ai.Model)
	onSaveDefault    func(ai.Model)
	onManageAccounts func()
	onCancel         func()
	rows             listRowOffsets
}

func NewModelSelectorComponent(
	currentModel, defaultModel *ai.Model,
	models []aimodels.Choice,
	scoped []agent.ScopedModel,
	onSelect func(ai.Model),
	onCancel func(),
	initialSearchInput string,
) *ModelSelectorComponent {
	component := &ModelSelectorComponent{
		container:     &tui.Container{},
		searchInput:   tui.NewInput(),
		listContainer: &tui.Container{},
		currentModel:  currentModel,
		defaultModel:  defaultModel,
		onSelect:      onSelect,
		onCancel:      onCancel,
		scope:         modelScopeAll,
	}
	component.searchInput.Prompt = "⌕ "
	component.loadModels(models, scoped)
	if len(component.scopedModels) > 0 {
		component.scope = modelScopeScoped
	}
	component.activeModels = component.modelsForScope()
	component.selectCurrentModel()

	if len(component.scopedModels) > 0 {
		component.scopeText = tui.NewText(component.scopeLabel(), 0, 0, nil)
		component.container.AddChild(component.scopeText)
		component.container.AddChild(tui.NewText(
			KeyHint("tui.input.tab", "scope")+theme.FG("muted", " · ctrl+s default · ctrl+l accounts"),
			0, 0, nil,
		))
	} else {
		component.container.AddChild(tui.NewTruncatedText(
			theme.FG("muted", "enter choose · ctrl+s default · ctrl+l accounts"),
			0, 0,
		))
	}
	component.container.AddChild(tui.NewSpacer(1))
	component.searchInput.OnSubmit = func(string) { component.confirmSelection() }
	if initialSearchInput != "" {
		component.searchInput.HandleInput(tui.KeyEvent{Raw: initialSearchInput})
	}
	component.container.AddChild(component.searchInput)
	component.container.AddChild(tui.NewSpacer(1))
	component.container.AddChild(component.listContainer)
	component.filterModels(component.searchInput.GetValue())
	return component
}

func (component *ModelSelectorComponent) loadModels(models []aimodels.Choice, scoped []agent.ScopedModel) {
	component.allModels = make([]modelSelectorItem, len(models))
	refreshed := make(map[string]modelSelectorItem, len(models))
	for index, choice := range models {
		item := modelSelectorItem{model: choice.Model, score: choice.Score, older: choice.Older}
		component.allModels[index] = item
		refreshed[modelSelectorKey(choice.Model)] = item
		component.best = max(component.best, choice.Score)
	}
	// The models in use first: the current one, then the default (pi 1.5's order). The older ones last.
	rank := func(item *modelSelectorItem) int {
		switch {
		case modelSelectorModelsEqual(component.currentModel, &item.model):
			return 0
		case modelSelectorModelsEqual(component.defaultModel, &item.model):
			return 1
		case item.older:
			return 3
		}
		return 2
	}
	slices.SortStableFunc(component.allModels, func(left, right modelSelectorItem) int {
		return cmp.Or(cmp.Compare(rank(&left), rank(&right)), strings.Compare(string(left.model.Provider), string(right.model.Provider)))
	})
	component.scopedModels = make([]modelSelectorItem, len(scoped))
	for index, entry := range scoped {
		item := modelSelectorItem{model: entry.Model}
		if current, ok := refreshed[modelSelectorKey(entry.Model)]; ok {
			item = current
		}
		component.scopedModels[index] = item
	}
}

func modelSelectorKey(model ai.Model) string {
	return string(model.Provider) + "\x00" + model.ID
}

func modelSelectorModelsEqual(left, right *ai.Model) bool {
	return left != nil && right != nil && left.Provider == right.Provider && left.ID == right.ID
}

func stripModelSeparators(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch r {
		case '-', '_', '.', '/', ':', ' ':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func modelSelectorProviderAliases(provider string) string {
	switch strings.ToLower(provider) {
	case "openai", "openai-codex":
		return "oai"
	case "anthropic":
		return "anth claude"
	case "google", "google-gemini-cli", "google-antigravity", "google-vertex":
		return "gem gemini"
	case "deepseek":
		return "ds"
	case "openrouter":
		return "or"
	case "xai":
		return "grok"
	case "mistral":
		return "mst"
	case "groq":
		return "gq"
	case "github-copilot":
		return "gh copilot"
	case "amazon-bedrock":
		return "aws bedrock"
	case "azure-openai-responses":
		return "azure"
	default:
		return ""
	}
}

func modelSelectorSearchText(model ai.Model) string {
	provider := string(model.Provider)
	var b strings.Builder
	b.WriteString(provider)
	b.WriteByte(' ')
	b.WriteString(provider)
	b.WriteByte('/')
	b.WriteString(model.ID)
	b.WriteByte(' ')
	b.WriteString(provider)
	b.WriteByte(' ')
	b.WriteString(model.ID)
	if model.Name != "" {
		b.WriteByte(' ')
		b.WriteString(model.Name)
	}
	if compactID := stripModelSeparators(model.ID); compactID != "" && compactID != model.ID {
		b.WriteByte(' ')
		b.WriteString(compactID)
	}
	if compactName := stripModelSeparators(model.Name); compactName != "" && compactName != model.Name {
		b.WriteByte(' ')
		b.WriteString(compactName)
	}
	if aliases := modelSelectorProviderAliases(provider); aliases != "" {
		b.WriteByte(' ')
		b.WriteString(aliases)
	}
	return b.String()
}

func (component *ModelSelectorComponent) modelsForScope() []modelSelectorItem {
	if component.scope == modelScopeScoped {
		return component.scopedModels
	}
	return component.allModels
}

func (component *ModelSelectorComponent) selectCurrentModel() {
	component.selectedIndex = 0
	for index := range component.activeModels {
		if modelSelectorModelsEqual(component.currentModel, &component.activeModels[index].model) {
			component.selectedIndex = index
			return
		}
	}
}

func (component *ModelSelectorComponent) scopeLabel() string {
	all := theme.FG("muted", "all")
	scoped := theme.FG("muted", "scoped")
	if component.scope == modelScopeAll {
		all = theme.FG("accent", "all")
	} else {
		scoped = theme.FG("accent", "scoped")
	}
	return theme.FG("muted", "Scope: ") + all + theme.FG("muted", " | ") + scoped
}

func (component *ModelSelectorComponent) setScope(scope modelSelectorScope) {
	if component.scope == scope {
		return
	}
	component.scope = scope
	component.activeModels = component.modelsForScope()
	component.selectCurrentModel()
	component.filterModels(component.searchInput.GetValue())
	component.scopeText.SetText(component.scopeLabel())
}

func (component *ModelSelectorComponent) filterModels(query string) {
	if query == "" {
		component.filteredModels = component.foldOlder(component.activeModels)
		component.selectedIndex = min(component.selectedIndex, max(0, len(component.filteredModels)-1))
	} else {
		component.filteredModels = tui.FuzzyFilter(component.activeModels, query, func(item modelSelectorItem) string {
			if modelSelectorModelsEqual(component.defaultModel, &item.model) {
				return modelSelectorSearchText(item.model) + " default"
			}
			return modelSelectorSearchText(item.model)
		})
		component.selectedIndex = 0
	}
	component.updateList()
}

// foldOlder leaves the older models out behind one last row, until it is chosen. The scoped list is
// the user's own pick and shows whole, as do the two models in use.
func (component *ModelSelectorComponent) foldOlder(models []modelSelectorItem) []modelSelectorItem {
	if component.older || component.scope == modelScopeScoped {
		return models
	}
	first := slices.IndexFunc(models, func(item modelSelectorItem) bool {
		return item.older && !modelSelectorModelsEqual(component.currentModel, &item.model) && !modelSelectorModelsEqual(component.defaultModel, &item.model)
	})
	if first < 0 {
		return models
	}
	name := strconv.Itoa(len(models)-first) + " older models"
	if len(models)-first == 1 {
		name = "1 older model"
	}
	return append(slices.Clone(models[:first]), modelSelectorItem{model: ai.Model{Name: name}})
}

func modelSelectorTokens(count float64) string {
	trim := func(value float64) string {
		if math.Trunc(value) == value {
			return strconv.FormatFloat(value, 'f', 0, 64)
		}
		return strconv.FormatFloat(value, 'f', 1, 64)
	}
	switch {
	case count <= 0:
		return "—"
	case count >= 1_000_000:
		return trim(count/1_000_000) + "M"
	case count >= 1_000:
		return trim(count/1_000) + "K"
	}
	return strconv.Itoa(int(count))
}

func modelSelectorCost(cost ai.ModelCost) string {
	format := func(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }
	return "$" + format(cost.Input) + "/" + format(cost.Output)
}

func modelSelectorFlags(model ai.Model) string {
	flags := make([]string, 0, 2)
	if model.Reasoning {
		flags = append(flags, "think")
	}
	if slices.Contains(model.Input, ai.InputImage) {
		flags = append(flags, "img")
	}
	if len(flags) == 0 {
		return "—"
	}
	return strings.Join(flags, "+")
}

func (component *ModelSelectorComponent) updateList() {
	component.listContainer.Clear()
	start := component.window.Start(component.selectedIndex, len(component.filteredModels), modelSelectorMaxVisible)
	end := min(start+modelSelectorMaxVisible, len(component.filteredModels))
	component.rows.setWindow(start, end-start)
	for index := start; index < end; index++ {
		item := component.filteredModels[index]
		model := item.model
		component.listContainer.AddChild(modelSelectorRow{model: model, score: item.score, best: component.best, selected: index == component.selectedIndex, current: modelSelectorModelsEqual(component.currentModel, &model), isDefault: modelSelectorModelsEqual(component.defaultModel, &model)})
	}
	// Fixed geometry: the floating window must not grow, shrink, or
	// re-center while filtering, so the row region, the counter slot, and the
	// name footer always occupy the same lines.
	rendered := end - start
	if len(component.filteredModels) == 0 {
		component.listContainer.AddChild(tui.NewText(theme.FG("muted", "  No matching models"), 0, 0, nil))
		rendered = 1
	}
	for ; rendered < modelSelectorMaxVisible; rendered++ {
		component.listContainer.AddChild(tui.NewText(" ", 0, 0, nil))
	}
	counter := " "
	if start > 0 || end < len(component.filteredModels) {
		counter = theme.FG("muted", "  ("+strconv.Itoa(component.selectedIndex+1)+"/"+strconv.Itoa(len(component.filteredModels))+")")
	}
	component.listContainer.AddChild(tui.NewText(counter, 0, 0, nil))
	component.listContainer.AddChild(tui.NewSpacer(1))
	name, details := " ", " "
	if model, ok := component.selected(); ok {
		name = theme.FG("text", string(model.Provider)+" · "+model.ID)
		parts := []string{modelSelectorTokens(model.ContextWindow) + " context"}
		// A subscription model has no per-token price to show.
		if model.Cost.Input != 0 || model.Cost.Output != 0 {
			parts = append(parts, modelSelectorCost(model.Cost)+" /Mtok")
		}
		parts = append(parts, modelSelectorFlags(model))
		if score := component.filteredModels[component.selectedIndex].score; score > 0 {
			parts = append(parts, fmt.Sprintf("Artificial Analysis %.0f", score))
		}
		details = theme.FG("muted", strings.Join(parts, " · "))
	}
	component.listContainer.AddChild(tui.NewTruncatedText(name, 0, 0))
	component.listContainer.AddChild(tui.NewTruncatedText(details, 0, 0))

}

// Each option occupies one row; metadata belongs to the selected-model detail.
type modelSelectorRow struct {
	model                        ai.Model
	score, best                  float64
	selected, current, isDefault bool
}

// modelScoreBar draws a score as a line over its share of the best, on a track.
func modelScoreBar(score, best float64) string {
	const cells = 4
	halves := int(math.Round(2 * cells * score / best))
	bar := strings.Repeat("━", halves/2)
	if halves%2 == 1 {
		bar += "╸"
	}
	return theme.FG("text", bar) + theme.FG("borderMuted", strings.Repeat("━", cells-tui.VisibleWidth(bar)))
}

func (row modelSelectorRow) Render(width int) []string {
	prefix := "  "
	if row.selected {
		prefix = theme.FG("text", "› ")
	}
	mark := ""
	if row.current {
		mark = theme.FG("success", " ✓")
	}
	if row.isDefault {
		mark += theme.FG("muted", " default")
	}
	// The provider and the score are right-aligned columns: same-id models from different
	// providers stay distinguishable, and the scores compare down the list.
	provider, score := "", ""
	if width >= 32 {
		provider = tui.TruncateToWidth(string(row.model.Provider), min(20, width/3), "…", false)
	}
	if width >= 48 && row.best > 0 {
		score = strings.Repeat(" ", 9)
		if row.score > 0 {
			score = "  " + modelScoreBar(row.score, row.best) + theme.FG("muted", fmt.Sprintf("%3.0f", row.score))
		}
	}
	gap := 0
	if provider != "" {
		gap = 2
	}
	available := max(0, width-2-tui.VisibleWidth(mark)-gap-tui.VisibleWidth(provider)-tui.VisibleWidth(score))
	name, color := cmp.Or(row.model.Name, row.model.ID), "text"
	if row.model.ID == "" {
		name, color, score = name+" ⌄", "muted", ""
	}
	line := prefix + theme.FG(color, tui.TruncateToWidth(name, available, "…", true)) + mark
	if provider != "" {
		line += strings.Repeat(" ", max(gap, width-tui.VisibleWidth(line)-tui.VisibleWidth(provider)-tui.VisibleWidth(score))) + theme.FG("muted", provider)
	}
	line += score
	line = tui.TruncateToWidth(line, width, "…", true)
	if row.selected {
		line = tui.ApplyBackgroundToLine(line, width, func(text string) string { return menuSelectedBackground(text) })
	}
	return []string{line}
}

// selected is the highlighted model; the older models' row is none.
func (component *ModelSelectorComponent) selected() (ai.Model, bool) {
	if component.selectedIndex < 0 || component.selectedIndex >= len(component.filteredModels) {
		return ai.Model{}, false
	}
	model := component.filteredModels[component.selectedIndex].model
	return model, model.ID != ""
}

func (component *ModelSelectorComponent) confirmSelection() {
	model, ok := component.selected()
	switch {
	case ok && component.onSelect != nil:
		component.onSelect(model)
	case !ok && len(component.filteredModels) > 0:
		// The first of them takes the row's place, highlighted.
		component.older = true
		component.filterModels(component.searchInput.GetValue())
	}
}

func (component *ModelSelectorComponent) HandleInput(event tui.KeyEvent) {
	// Any keyboard interaction re-anchors the window on the selection; only
	// pointer selection keeps it frozen.
	component.window.Recenter()
	bindings := tui.GetKeybindings()
	switch {
	case tui.MatchesKey(event.Raw, "ctrl+s"):
		if model, ok := component.selected(); ok && component.onSaveDefault != nil {
			component.onSaveDefault(model)
		}
	case tui.MatchesKey(event.Raw, "ctrl+l"):
		if component.onManageAccounts != nil {
			component.onManageAccounts()
		}
	case bindings.Matches(event.Raw, "tui.input.tab"):
		if len(component.scopedModels) > 0 {
			if component.scope == modelScopeAll {
				component.setScope(modelScopeScoped)
			} else {
				component.setScope(modelScopeAll)
			}
		}
	case bindings.Matches(event.Raw, "tui.select.up"):
		if len(component.filteredModels) == 0 {
			return
		}
		component.selectedIndex = (component.selectedIndex - 1 + len(component.filteredModels)) % len(component.filteredModels)
		component.updateList()
	case bindings.Matches(event.Raw, "tui.select.down"):
		if len(component.filteredModels) == 0 {
			return
		}
		component.selectedIndex = (component.selectedIndex + 1) % len(component.filteredModels)
		component.updateList()
	case bindings.Matches(event.Raw, "tui.select.confirm") || event.Raw == "\n":
		component.confirmSelection()
	case bindings.Matches(event.Raw, "tui.select.cancel"):
		if component.onCancel != nil {
			component.onCancel()
		}
	default:
		component.searchInput.HandleInput(event)
		component.filterModels(component.searchInput.GetValue())
	}
}

func (component *ModelSelectorComponent) SetFocused(focused bool) {
	component.searchInput.SetFocused(focused)
}

func (component *ModelSelectorComponent) Invalidate() { component.container.Invalidate() }

// Render records where each visible row landed for mouse hit-testing; the
// emitted lines are the container's own.
func (component *ModelSelectorComponent) Render(width int) []string {
	return component.rows.renderRecordingRows(component.container, component.listContainer, width)
}

// WantsMouseMotion turns on hover reports while the selector holds focus.
func (component *ModelSelectorComponent) WantsMouseMotion() bool { return true }

// HandleMouse drives the shared list pointer semantic.
func (component *ModelSelectorComponent) HandleMouse(event tui.MouseEvent) bool {
	if len(component.filteredModels) == 0 {
		return false
	}
	return tui.HandleListMouse(component, event)
}

// ListRowAt maps a component-local row to the filtered-model index it renders.
func (component *ModelSelectorComponent) ListRowAt(row int) (int, bool) {
	index, ok := component.rows.rowAt(row)
	if !ok || index >= len(component.filteredModels) {
		return 0, false
	}
	return index, true
}

// ListSelectRow moves the highlight without re-anchoring the window, so
// hover can never shift rows under the cursor.
func (component *ModelSelectorComponent) ListSelectRow(index int) {
	listSelectRow(&component.window, &component.selectedIndex, index, component.updateList)
}

// ListScroll moves the selection one row per tick, recentring like keyboard
// navigation does.
func (component *ModelSelectorComponent) ListScroll(direction int) {
	listScroll(&component.window, &component.selectedIndex, direction, len(component.filteredModels), component.updateList)
}

// ListConfirm confirms the current selection.
func (component *ModelSelectorComponent) ListConfirm() { component.confirmSelection() }

type modelSelectionResult struct {
	model        ai.Model
	persist      bool
	ok           bool
	openAccounts bool
}

func (mode *InteractiveMode) selectModelSearchable(
	ctx context.Context,
	current, defaultModel *ai.Model,
	models []aimodels.Choice,
	scoped []agent.ScopedModel,
	initialSearch string,
) modelSelectionResult {
	result := make(chan modelSelectionResult, 1)
	resolve := func(value modelSelectionResult) {
		select {
		case result <- value:
		default:
		}
	}
	component := NewModelSelectorComponent(
		current, defaultModel, models, scoped,
		func(model ai.Model) { resolve(modelSelectionResult{model: model, ok: true}) },
		func() { resolve(modelSelectionResult{}) },
		initialSearch,
	)
	component.onSaveDefault = func(model ai.Model) {
		resolve(modelSelectionResult{model: model, ok: true, persist: true})
	}
	component.onManageAccounts = func() {
		resolve(modelSelectionResult{openAccounts: true})
	}
	handle := mode.ui.ShowOverlay(menuFrame("Model", component), configOverlayOptions())
	mode.ui.RequestRender()
	defer func() {
		handle.Hide()
		mode.ui.RequestRender()
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case selected := <-result:
		return selected
	case <-ctx.Done():
		return modelSelectionResult{}
	}
}
