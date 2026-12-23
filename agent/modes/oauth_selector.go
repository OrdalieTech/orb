package modes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/plugins/usage"
	"github.com/OrdalieTech/orb/tui"

	"github.com/OrdalieTech/orb/agent/clipboard"
	theme "github.com/OrdalieTech/orb/agent/modes/theme"
)

// Selector modes.
const (
	oauthSelectorLogin  = "login"
	oauthSelectorLogout = "logout"
)

const authSelectorMaxVisible = 8

func formatAuthSelectorProviderType(authType aiauth.AuthType) string {
	if authType == aiauth.AuthTypeOAuth {
		return "subscription"
	}
	return "API key"
}

// OAuthSelectorComponent is the searchable auth-provider selector behind
// /login and /logout: a fuzzy-search input over name+id+authType+methodName, an 8-row visible
// window with a scroll counter, and per-row status indicators.
type OAuthSelectorComponent struct {
	container          *tui.Container
	searchInput        *tui.Input
	listContainer      *tui.Container
	allProviders       []InteractiveAuthProvider
	filteredProviders  []InteractiveAuthProvider
	selectedIndex      int
	window             tui.ListWindow
	mode               string
	onSelect           func(InteractiveAuthProvider)
	onCancel           func()
	showAuthTypeLabels bool
	rows               listRowOffsets
}

// NewOAuthSelectorComponent builds the selector; initialSearchInput pre-fills
// the search field so /login with
// an unmatched fuzzy ref opens the list already filtered.
func NewOAuthSelectorComponent(
	selectorMode string,
	providers []InteractiveAuthProvider,
	onSelect func(InteractiveAuthProvider),
	onCancel func(),
	initialSearchInput string,
) *OAuthSelectorComponent {
	component := &OAuthSelectorComponent{
		container:         &tui.Container{},
		searchInput:       newSearchInput(),
		listContainer:     &tui.Container{},
		allProviders:      append([]InteractiveAuthProvider(nil), providers...),
		filteredProviders: providers,
		mode:              selectorMode,
		onSelect:          onSelect,
		onCancel:          onCancel,
	}
	types := make(map[aiauth.AuthType]struct{}, 2)
	for _, provider := range providers {
		types[provider.AuthType] = struct{}{}
	}
	component.showAuthTypeLabels = len(types) > 1

	title := "Select provider to configure:"
	if selectorMode == oauthSelectorLogout {
		title = "Select provider to logout:"
	}
	component.container.AddChild(tui.NewTruncatedText(theme.FG("accent", theme.Bold(title)), 1, 0))
	component.container.AddChild(tui.NewSpacer(1))

	if initialSearchInput != "" {
		// Insert through HandleInput so the cursor lands after the pre-filled
		// text.
		component.searchInput.HandleInput(tui.KeyEvent{Raw: initialSearchInput})
	}
	component.searchInput.OnSubmit = func(string) { component.confirmSelection() }
	component.container.AddChild(component.searchInput)
	component.container.AddChild(tui.NewSpacer(1))

	component.container.AddChild(component.listContainer)

	component.filterProviders(initialSearchInput)
	return component
}

func (component *OAuthSelectorComponent) filterProviders(query string) {
	if query != "" {
		component.filteredProviders = tui.FuzzyFilter(component.allProviders, query, func(provider InteractiveAuthProvider) string {
			return provider.Name + " " + provider.ID + " " + string(provider.AuthType) + " " + provider.MethodName
		})
	} else {
		component.filteredProviders = component.allProviders
	}
	component.selectedIndex = max(0, min(component.selectedIndex, max(0, len(component.filteredProviders)-1)))
	component.updateList()
}

func (component *OAuthSelectorComponent) updateList() {
	component.listContainer.Clear()

	startIndex := component.window.Start(component.selectedIndex, len(component.filteredProviders), authSelectorMaxVisible)
	endIndex := min(startIndex+authSelectorMaxVisible, len(component.filteredProviders))
	component.rows.setWindow(startIndex, endIndex-startIndex)

	for index := startIndex; index < endIndex; index++ {
		provider := component.filteredProviders[index]
		statusIndicator := formatAuthStatusIndicator(provider)
		authTypeLabel := ""
		if component.showAuthTypeLabels {
			authTypeLabel = theme.FG("muted", " ["+formatAuthSelectorProviderType(provider.AuthType)+"]")
		}
		var line string
		if index == component.selectedIndex {
			line = theme.FG("accent", "› ") + theme.FG("text", provider.Name) + authTypeLabel + statusIndicator
		} else {
			line = "  " + theme.FG("text", provider.Name) + authTypeLabel + statusIndicator
		}
		component.listContainer.AddChild(tui.NewTruncatedText(line, 1, 0))
	}

	if startIndex > 0 || endIndex < len(component.filteredProviders) {
		scrollInfo := theme.FG("muted", "  ("+strconv.Itoa(component.selectedIndex+1)+"/"+strconv.Itoa(len(component.filteredProviders))+")")
		component.listContainer.AddChild(tui.NewTruncatedText(scrollInfo, 1, 0))
	}

	if len(component.filteredProviders) == 0 {
		message := "No matching providers"
		if len(component.allProviders) == 0 {
			if component.mode == oauthSelectorLogin {
				message = "No providers available"
			} else {
				message = "No providers logged in. Use /login first."
			}
		}
		component.listContainer.AddChild(tui.NewTruncatedText(theme.FG("muted", "  "+message), 1, 0))
	}
}

// formatAuthStatusIndicator: raw runtime sources render as-is, all-caps names get an "env:" prefix, and the
// OAuth/stored-credential sources collapse to "configured".
func formatAuthStatusIndicator(provider InteractiveAuthProvider) string {
	if provider.Status == nil {
		return theme.FG("muted", " • unconfigured")
	}
	if provider.Status.Type != provider.AuthType {
		label := "API key configured"
		if provider.Status.Type == aiauth.AuthTypeOAuth {
			label = "subscription configured"
		}
		return theme.FG("muted", " • ") + theme.FG("warning", label)
	}
	source := provider.Status.Source
	if source == "" || source == "OAuth" || source == "stored credential" {
		return theme.FG("success", " ✓ configured")
	}
	if isAuthEnvironmentSource(source) {
		source = "env: " + source
	}
	return theme.FG("success", " ✓ "+source)
}

func (component *OAuthSelectorComponent) confirmSelection() {
	if component.selectedIndex >= 0 && component.selectedIndex < len(component.filteredProviders) && component.onSelect != nil {
		component.onSelect(component.filteredProviders[component.selectedIndex])
	}
}

func (component *OAuthSelectorComponent) HandleInput(event tui.KeyEvent) {
	// Any keyboard interaction re-anchors the window on the selection; only
	// pointer selection keeps it frozen.
	component.window.Recenter()
	bindings := tui.GetKeybindings()
	switch {
	case bindings.Matches(event.Raw, "tui.select.up"):
		if len(component.filteredProviders) == 0 {
			return
		}
		component.selectedIndex = max(0, component.selectedIndex-1)
		component.updateList()
	case bindings.Matches(event.Raw, "tui.select.down"):
		if len(component.filteredProviders) == 0 {
			return
		}
		component.selectedIndex = min(len(component.filteredProviders)-1, component.selectedIndex+1)
		component.updateList()
	case bindings.Matches(event.Raw, "tui.select.confirm") || event.Raw == "\n":
		component.confirmSelection()
	case bindings.Matches(event.Raw, "tui.select.cancel"):
		if component.onCancel != nil {
			component.onCancel()
		}
	default:
		component.searchInput.HandleInput(event)
		component.filterProviders(component.searchInput.GetValue())
	}
}

func (component *OAuthSelectorComponent) SetFocused(focused bool) {
	component.searchInput.SetFocused(focused)
}

func (component *OAuthSelectorComponent) Invalidate() { component.container.Invalidate() }

// Render records where each visible row landed for mouse hit-testing; the
// emitted lines are the container's own.
func (component *OAuthSelectorComponent) Render(width int) []string {
	return component.rows.renderRecordingRows(component.container, component.listContainer, width)
}

// WantsMouseMotion turns on hover reports while the selector holds focus.
func (component *OAuthSelectorComponent) WantsMouseMotion() bool { return true }

// HandleMouse drives the shared list pointer semantic.
func (component *OAuthSelectorComponent) HandleMouse(event tui.MouseEvent) bool {
	if len(component.filteredProviders) == 0 {
		return false
	}
	return tui.HandleListMouse(component, event)
}

// ListRowAt maps a component-local row to the filtered-provider index it
// renders.
func (component *OAuthSelectorComponent) ListRowAt(row int) (int, bool) {
	index, ok := component.rows.rowAt(row)
	if !ok || index >= len(component.filteredProviders) {
		return 0, false
	}
	return index, true
}

// ListSelectRow moves the highlight without re-anchoring the window, so
// hover can never shift rows under the cursor.
func (component *OAuthSelectorComponent) ListSelectRow(index int) {
	listSelectRow(&component.window, &component.selectedIndex, index, component.updateList)
}

// ListScroll moves the selection one row per tick, recentring like keyboard
// navigation does.
func (component *OAuthSelectorComponent) ListScroll(direction int) {
	listScroll(&component.window, &component.selectedIndex, direction, len(component.filteredProviders), component.updateList)
}

// ListConfirm confirms the current selection.
func (component *OAuthSelectorComponent) ListConfirm() { component.confirmSelection() }

type authDialogLine struct {
	text  string
	style string
	hint  bool   // the "click to copy" line, rewritten once copied
	url   string // on the hint line: what a click copies
}

// loginAuthDialogComponent keeps OAuth notifications in the editor area for
// the lifetime of a login; prompt/select input continues through InteractiveUI.
type loginAuthDialogComponent struct {
	mu        sync.Mutex
	container *tui.Container
	content   *tui.Container
	title     string
	lines     []authDialogLine
	onCancel  func()
	link      string     // the URL a click copies
	input     *tui.Input // while a prompt waits for an answer
}

// copyAuthLink is swappable for tests.
var copyAuthLink = clipboard.CopyToClipboard

// HandleMouse copies the link on a click; a drag selects it as any wrapped text.
func (component *loginAuthDialogComponent) HandleMouse(event tui.MouseEvent) bool {
	if event.Type != tui.MousePress && event.Type != tui.MouseRelease || event.Button != 0 {
		return false
	}
	component.mu.Lock()
	defer component.mu.Unlock()
	if component.link == "" || event.Type == tui.MousePress {
		return component.link != ""
	}
	hint := "Link copied to clipboard"
	if err := copyAuthLink(component.link); err != nil {
		hint = "Copy failed: " + err.Error()
	}
	for index, line := range component.lines {
		if line.hint {
			component.lines[index].text = hint
		}
	}
	component.rebuildLocked()
	return true
}

func newLoginAuthDialogComponent(title string, onCancel func()) *loginAuthDialogComponent {
	component := &loginAuthDialogComponent{
		container: &tui.Container{}, content: &tui.Container{}, title: title, onCancel: onCancel,
	}
	component.container.AddChild(extensionDialogBorder())
	component.container.AddChild(tui.NewText(theme.FG("accent", theme.Bold(title)), 1, 0, nil))
	component.container.AddChild(component.content)
	component.container.AddChild(extensionDialogBorder())
	return component
}

func (component *loginAuthDialogComponent) replace(lines ...authDialogLine) {
	component.mu.Lock()
	component.link = ""
	for _, line := range lines {
		if line.hint {
			component.link = line.url
		}
	}
	component.lines = append([]authDialogLine(nil), lines...)
	component.rebuildLocked()
	component.mu.Unlock()
}

func (component *loginAuthDialogComponent) append(lines ...authDialogLine) {
	component.mu.Lock()
	for _, line := range lines {
		if line.hint {
			component.link = line.url
		}
	}
	component.lines = append(component.lines, lines...)
	component.rebuildLocked()
	component.mu.Unlock()
}

func (component *loginAuthDialogComponent) rebuildLocked() {
	component.content.Clear()
	for _, line := range component.lines {
		if line.style == "spacer" {
			component.content.AddChild(tui.NewSpacer(1))
			continue
		}
		text := line.text
		switch line.style {
		case "accent":
			text = theme.FG("accent", text)
		case "dim":
			text = theme.FG("dim", text)
		case "warning":
			text = theme.FG("warning", text)
		default:
			text = theme.FG("text", text)
		}
		component.content.AddChild(tui.NewText(text, 1, 0, nil))
	}
	if component.input != nil {
		component.content.AddChild(component.input)
		component.content.AddChild(tui.NewText("("+KeyHint("tui.select.cancel", "to cancel,")+" "+KeyHint("tui.select.confirm", "to submit")+")", 1, 0, nil))
	}
}

// prompt asks under what the dialog shows and waits for the answer; a
// required one waits past a blank submit.
func (component *loginAuthDialogComponent) prompt(ctx context.Context, message string, required bool, render func()) (string, error) {
	answer := make(chan string, 1)
	input := tui.NewInput()
	input.SetFocused(true)
	input.OnSubmit = func(value string) {
		if !required || strings.TrimSpace(value) != "" {
			select {
			case answer <- value:
			default:
			}
		}
	}
	component.mu.Lock()
	component.input = input
	component.lines = append(component.lines, authDialogLine{style: "spacer"}, authDialogLine{text: message})
	component.rebuildLocked()
	component.mu.Unlock()
	render()
	defer func() {
		component.mu.Lock()
		component.input = nil
		component.rebuildLocked()
		component.mu.Unlock()
		render()
	}()
	select {
	case value := <-answer:
		return value, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func authDialogHyperlink(url, label string) string {
	return "\x1b]8;;" + url + "\x07" + label + "\x1b]8;;\x07"
}

// clickHint names both gestures: a click copies (HandleMouse), Cmd/Ctrl+click is the terminal's own open.
func clickHint() string {
	if runtime.GOOS == "darwin" {
		return "Click to copy · Cmd+click to open"
	}
	return "Click to copy · Ctrl+click to open"
}

func (component *loginAuthDialogComponent) showAuth(url, instructions string) {
	lines := []authDialogLine{
		{style: "spacer"},
		{text: authDialogHyperlink(url, url), style: "accent"},
		{text: authDialogHyperlink(url, clickHint()), style: "dim", hint: true, url: url},
	}
	if instructions != "" {
		lines = append(lines, authDialogLine{style: "spacer"}, authDialogLine{text: instructions, style: "warning"})
	}
	component.replace(lines...)
}

func (component *loginAuthDialogComponent) showDeviceCode(verificationURI, userCode string) {
	component.replace(
		authDialogLine{style: "spacer"},
		authDialogLine{text: authDialogHyperlink(verificationURI, verificationURI), style: "accent"},
		authDialogLine{text: authDialogHyperlink(verificationURI, clickHint()), style: "dim", hint: true, url: verificationURI},
		authDialogLine{style: "spacer"},
		authDialogLine{text: "Enter code: " + userCode, style: "warning"},
		authDialogLine{style: "spacer"},
		authDialogLine{text: "Waiting for authentication...", style: "dim"},
		authDialogLine{text: "(" + KeyHint("tui.select.cancel", "to cancel") + ")"},
	)
}

func (component *loginAuthDialogComponent) showInfo(message string, links []aiauth.AuthInfoLink) {
	// Each link stands alone on its lines, so a drag over it copies the URL only.
	lines := []authDialogLine{{style: "spacer"}, {text: message}}
	for _, link := range links {
		if link.Label != "" {
			lines = append(lines, authDialogLine{text: link.Label, style: "dim"})
		}
		lines = append(lines, authDialogLine{text: authDialogHyperlink(link.URL, link.URL), style: "accent"})
	}
	if len(links) > 0 {
		lines = append(lines, authDialogLine{text: authDialogHyperlink(links[0].URL, clickHint()), style: "dim", hint: true, url: links[0].URL})
	}
	component.append(lines...)
}

func (component *loginAuthDialogComponent) showProgress(message string) {
	component.append(authDialogLine{text: message, style: "dim"})
}

func (component *loginAuthDialogComponent) showDetails(lines ...string) {
	entries := []authDialogLine{{style: "spacer"}}
	for _, line := range lines {
		entries = append(entries, authDialogLine{text: line})
	}
	component.replace(entries...)
}

func (component *loginAuthDialogComponent) HandleInput(event tui.KeyEvent) {
	if tui.GetKeybindings().Matches(event.Raw, "tui.select.cancel") {
		if component.onCancel != nil {
			component.onCancel()
		}
		return
	}
	component.mu.Lock()
	input := component.input
	component.mu.Unlock()
	if input != nil {
		input.HandleInput(event)
	}
}

func (component *loginAuthDialogComponent) SetFocused(bool) {}
func (component *loginAuthDialogComponent) Invalidate() {
	component.mu.Lock()
	component.container.Invalidate()
	component.mu.Unlock()
}
func (component *loginAuthDialogComponent) Render(width int) []string {
	component.mu.Lock()
	defer component.mu.Unlock()
	return component.container.Render(width)
}

// selectAuthProviderSearchable presents the searchable selector in place of
// the editor and blocks until a choice, cancel, or context cancellation.
func (mode *InteractiveMode) selectAuthProviderSearchable(
	ctx context.Context,
	selectorMode string,
	providers []InteractiveAuthProvider,
	initialSearchInput string,
) (InteractiveAuthProvider, bool) {
	type authSelection struct {
		provider InteractiveAuthProvider
		ok       bool
	}
	result := make(chan authSelection, 1)
	resolve := func(selection authSelection) {
		select {
		case result <- selection:
		default:
		}
	}
	component := NewOAuthSelectorComponent(selectorMode, providers,
		func(provider InteractiveAuthProvider) { resolve(authSelection{provider: provider, ok: true}) },
		func() { resolve(authSelection{}) },
		initialSearchInput,
	)

	title := "Login"
	if selectorMode == oauthSelectorLogout {
		title = "Logout"
	}
	handle := mode.ui.ShowOverlay(menuFrame(title, component), configOverlayOptions())
	mode.ui.RequestRender()
	defer func() {
		handle.Hide()
		mode.ui.RequestRender()
	}()

	select {
	case selection := <-result:
		return selection.provider, selection.ok
	case <-ctx.Done():
		return InteractiveAuthProvider{}, false
	}
}

// ambientAuthDialogComponent is the titled information dialog for providers
// whose authentication is configured outside the agent.
type ambientAuthDialogComponent struct {
	container *tui.Container
	onClose   func()
}

func newAmbientAuthDialogComponent(title, message string, onClose func()) *ambientAuthDialogComponent {
	component := &ambientAuthDialogComponent{container: &tui.Container{}, onClose: onClose}
	component.container.AddChild(extensionDialogBorder())
	component.container.AddChild(tui.NewText(theme.FG("accent", theme.Bold(title)), 1, 0, nil))
	component.container.AddChild(tui.NewSpacer(1))
	component.container.AddChild(tui.NewText(theme.FG("text", message), 1, 0, nil))
	component.container.AddChild(tui.NewSpacer(1))
	component.container.AddChild(tui.NewText("("+KeyHint("tui.select.cancel", "to close")+")", 1, 0, nil))
	component.container.AddChild(extensionDialogBorder())
	return component
}

func (component *ambientAuthDialogComponent) HandleInput(event tui.KeyEvent) {
	if tui.GetKeybindings().Matches(event.Raw, "tui.select.cancel") && component.onClose != nil {
		component.onClose()
	}
}

func (component *ambientAuthDialogComponent) Invalidate() { component.container.Invalidate() }
func (component *ambientAuthDialogComponent) Render(width int) []string {
	return component.container.Render(width)
}

// showAmbientAuthDialog presents the ambient-provider information dialog and
// blocks until closed.
func (mode *InteractiveMode) showAmbientAuthDialog(ctx context.Context, provider InteractiveAuthProvider) {
	method := provider.MethodName
	if method == "" {
		method = "Authentication"
	}
	closed := make(chan struct{})
	var once sync.Once
	dialog := newAmbientAuthDialogComponent(
		provider.Name+" setup",
		method+" is configured outside orb.",
		func() { once.Do(func() { close(closed) }) },
	)

	mode.editorContainer.Clear()
	mode.editorContainer.AddChild(dialog)
	mode.ui.SetFocus(dialog)
	mode.ui.RequestRender()

	defer func() {
		mode.editorContainer.Clear()
		mode.restoreEditorComponent()
		mode.ui.SetFocus(mode.activeEditorFocus())
		mode.ui.RequestRender()
	}()

	select {
	case <-closed:
	case <-ctx.Done():
	}
}

// providerMenu uses the same bounded, keyboard/mouse-aware list as Ctrl+P.
func (mode *InteractiveMode) providerMenu(ctx context.Context, title string, rows []tui.GridRow) (string, bool) {
	result := make(chan string, 1)
	resolve := func(value string) {
		select {
		case result <- value:
		default:
		}
	}
	palette := newCommandPalette(rows, mode.keybindings, mode.Height, resolve, func() { resolve("") })
	handle := mode.ui.ShowOverlay(menuFrame(title, palette), configOverlayOptions())
	mode.ui.RequestRender()
	defer func() { handle.Hide(); mode.ui.RequestRender() }()
	select {
	case value := <-result:
		return value, value != ""
	case <-ctx.Done():
		return "", false
	}
}

// providerNamer is an optional host capability: provider display names, as
// /login shows them, for the account list headers.
type providerNamer interface{ ProviderName(string) string }

func providerLabel(host any, provider string) string {
	if namer, ok := host.(providerNamer); ok {
		if name := namer.ProviderName(provider); name != "" {
			return name
		}
	}
	return provider
}

// showProviders lists every connected account, the provider in use first, with its plan limits
// while the provider-usage plugin is on, and why one is paused. Enter switches to the selected account, keeping the
// model, and the cursor starts on the current provider's other account with the most quota left;
// Tab, or Enter on the account in use or one the provider refused, manages an account.
func (mode *InteractiveMode) showProviders(host InteractiveProviderHost) {
	mode.mu.Lock()
	if mode.providersOpen {
		mode.mu.Unlock()
		return
	}
	mode.providersOpen = true
	mode.mu.Unlock()
	defer func() {
		mode.mu.Lock()
		mode.providersOpen = false
		mode.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(mode.authenticationContext())
	defer cancel()
	connected, err := host.ProviderAccounts(ctx)
	if err != nil {
		mode.showError(err)
		return
	}
	current := ""
	if mode.session != nil {
		if model := mode.session.State().Model; model != nil {
			current = string(model.Provider)
		}
	}
	slices.SortStableFunc(connected, func(a, b accounts.Account) int {
		switch {
		case a.Provider == b.Provider:
			return 0
		case a.Provider == current:
			return -1
		case b.Provider == current:
			return 1
		}
		return 0
	})
	showUsage := host.UsageEnabled()
	readings := make([]*usage.Snapshot, len(connected))
	states := make([]string, len(connected)) // "" while reading, then "read", "none" or "failed"
	if showUsage {
		for i, account := range connected {
			if cached, ok := host.CachedAccountUsage(account.Provider, account.ID); ok {
				readings[i] = &cached
			}
		}
	}
	rows := func() []tui.GridRow {
		// Each window has its own column across accounts: 5h under 5h, 7d under 7d.
		var windows []string
		for _, reading := range readings {
			if reading != nil {
				for _, window := range reading.Windows {
					if !slices.Contains(windows, window.Name) {
						windows = append(windows, window.Name)
					}
				}
			}
		}
		slices.SortStableFunc(windows, func(a, b string) int { return cmp.Compare(windowHours(a), windowHours(b)) })
		result := make([]tui.GridRow, 0, 2*len(connected)+2)
		for i, account := range connected {
			if i == 0 || connected[i-1].Provider != account.Provider {
				result = append(result, tui.GridRow{Header: true, Cells: []string{theme.Bold(theme.FG("text", providerLabel(host, account.Provider)))}})
			}
			name, kind := account.Name, "API key"
			if account.Active {
				name += " ✓"
			}
			if account.Type == aiauth.CredentialOAuth {
				kind = "Subscription"
			}
			cells, detail := []string{name}, []string(nil)
			switch reading := readings[i]; {
			case reading != nil && len(reading.Windows) > 0:
				for _, column := range windows {
					cell := ""
					if index := slices.IndexFunc(reading.Windows, func(window usage.Window) bool { return window.Name == column }); index >= 0 {
						cell = quotaCell(reading.Windows[index])
					}
					cells = append(cells, cell)
				}
				detail = []string{quotaDetail(*reading, states[i] == "failed")}
			case !showUsage || states[i] == "none":
				cells = append(cells, theme.FG("dim", kind))
			case states[i] == "failed":
				cells = append(cells, theme.FG("dim", "unavailable"))
				detail = []string{"Usage unavailable · reconnect the account if it lasts"}
			default:
				cells = append(cells, theme.FG("dim", "…"))
			}
			if account.Pause != nil {
				status := "not connected"
				if account.Pause.Reason == accounts.PauseLimit {
					status = "limit reached"
				}
				if account.Pause.Reason == accounts.PauseRefused || len(cells) == 2 && (readings[i] == nil || len(readings[i].Windows) == 0) {
					cells = cells[:1]
				}
				cells, detail = append(cells, theme.FG("error", status)), []string{strings.Join(append([]string{pauseDetail(account)}, detail...), " · ")}
			}
			result = append(result, tui.GridRow{Value: strconv.Itoa(i), Cells: cells, Search: account.Provider + " " + account.Name, Detail: detail})
			if i+1 == len(connected) || connected[i+1].Provider != account.Provider {
				result = append(result, tui.GridRow{Value: "add:" + account.Provider, Cells: []string{"+ Add account"}, Search: account.Provider + " add account"})
			}
		}
		toggle := "Show quotas"
		if showUsage {
			toggle = "Hide quotas"
		}
		return append(result,
			tui.GridRow{Value: "connect", Cells: []string{"+ Connect provider"}, Search: "connect provider login"},
			tui.GridRow{Value: "usage", Cells: []string{toggle}, Search: "usage quota limits"})
	}
	left := func(i int) float64 {
		remaining := -1.0
		if readings[i] != nil {
			for _, window := range readings[i].Windows {
				if remaining < 0 || window.Remaining < remaining {
					remaining = window.Remaining
				}
			}
		}
		return remaining
	}
	target := -1
	for i, account := range connected {
		if account.Provider == current && !account.Active && account.Pause == nil && (target < 0 || left(i) > left(target)) {
			target = i
		}
	}
	if target < 0 {
		target = slices.IndexFunc(connected, func(account accounts.Account) bool { return account.Provider == current && account.Active })
	}
	selected := make(chan string, 1)
	choose := func(value string) {
		select {
		case selected <- value:
		default:
		}
	}
	palette := newCommandPalette(rows(), mode.keybindings, mode.Height, choose, func() { choose("") })
	palette.onTab = func(value string) { choose("manage:" + value) }
	palette.styled = true
	if target >= 0 {
		palette.list.ListSelectRow(slices.IndexFunc(rows(), func(row tui.GridRow) bool { return row.Value == strconv.Itoa(target) }))
	}
	frame := menuFrame("Providers", palette)
	frame.Footer = "quotas show what is left · enter switch · tab manage"
	handle := mode.ui.ShowOverlay(frame, configOverlayOptions())
	mode.ui.RequestRender()
	defer func() { handle.Hide(); mode.ui.RequestRender() }()
	type update struct {
		index    int
		snapshot usage.Snapshot
		err      error
	}
	updates := make(chan update, len(connected))
	jobs := make(chan int, len(connected))
	if showUsage {
		for i := range connected {
			jobs <- i
		}
	}
	close(jobs)
	for range min(4, len(connected)) {
		go func() {
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				snapshot, err := host.AccountUsage(ctx, connected[index].Provider, connected[index].ID)
				updates <- update{index: index, snapshot: snapshot, err: err}
			}
		}()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case update := <-updates:
			switch {
			case update.err == nil:
				readings[update.index], states[update.index] = &update.snapshot, "read"
			case errors.Is(update.err, usage.ErrUnavailable):
				readings[update.index], states[update.index] = nil, "none"
			default:
				states[update.index] = "failed"
			}
			palette.mu.Lock()
			palette.list.SetRows(rows())
			palette.mu.Unlock()
			mode.ui.RequestRender()
		case value := <-selected:
			handle.Hide()
			cancel()
			mode.chooseProvider(host, connected, value)
			return
		}
	}
}

func (mode *InteractiveMode) chooseProvider(host InteractiveProviderHost, connected []accounts.Account, value string) {
	ctx := mode.authenticationContext()
	value, manage := strings.CutPrefix(value, "manage:")
	if provider, add := strings.CutPrefix(value, "add:"); add {
		mode.connectProviderAccount(ctx, provider, nil)
		return
	}
	switch value {
	case "":
	case "connect":
		mode.connectProviderAccount(ctx, "", nil)
	case "usage":
		if err := host.SetUsageEnabled(!host.UsageEnabled()); err != nil {
			mode.showError(err)
			return
		}
		// Loading/unloading the optional module uses the normal assembly lifecycle.
		if err := mode.options.Host.Reload(ctx); err != nil {
			mode.showError(err)
		}
	default:
		index, err := strconv.Atoi(value)
		if err != nil || index < 0 || index >= len(connected) {
			return
		}
		if pause := connected[index].Pause; manage || connected[index].Active || pause != nil && pause.Reason == accounts.PauseRefused {
			mode.manageProviderAccount(ctx, host, connected[index])
		} else {
			mode.switchProviderAccount(ctx, host, connected[index])
		}
	}
}

// pauseDetail is when Orb tries a paused account again, then what its provider said.
func pauseDetail(account accounts.Account) string {
	parts := []string{"tried again at " + resetTime(account.Pause.Until)}
	if account.ID == "ambient" && account.Pause.Reason == accounts.PauseRefused {
		parts = append(parts, "signed in outside Orb, renew it there")
	}
	if said := strings.Join(strings.Fields(account.Pause.Message), " "); said != "" {
		parts = append(parts, said)
	}
	return strings.Join(parts, " · ")
}

// quotaCell is a window's name, an eight-step bar and the share left, colored as it runs low.
func quotaCell(window usage.Window) string {
	color := "text"
	switch {
	case window.Remaining < 15:
		color = "error"
	case window.Remaining < 35:
		color = "warning"
	}
	filled := max(0, min(8, int(math.Round(window.Remaining/12.5))))
	return theme.FG("muted", window.Name) + " " + theme.FG(color, strings.Repeat("━", filled)) + theme.FG("dim", strings.Repeat("─", 8-filled)) + theme.FG(color, fmt.Sprintf(" %3.0f%%", window.Remaining))
}

// quotaDetail is the plan and when each window resets.
func quotaDetail(reading usage.Snapshot, stale bool) string {
	var parts []string
	if reading.Plan != "" {
		parts = append(parts, strings.ToUpper(reading.Plan[:1])+reading.Plan[1:])
	}
	for _, window := range reading.Windows {
		if !window.ResetsAt.IsZero() {
			parts = append(parts, window.Name+" resets "+resetTime(window.ResetsAt))
		}
	}
	if stale {
		parts = append(parts, "read at "+resetTime(reading.CheckedAt)+", now unavailable")
	}
	return strings.Join(parts, " · ")
}

// windowHours orders windows by length, a model's own window after the shared one of that length.
func windowHours(name string) float64 {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return math.MaxFloat64
	}
	last, hours := fields[len(fields)-1], 1e6
	if count, err := strconv.Atoi(last[:len(last)-1]); err == nil && strings.HasSuffix(last, "h") {
		hours = float64(count)
	} else if err == nil && strings.HasSuffix(last, "d") {
		hours = float64(24 * count)
	} else if last == "month" {
		hours = 720
	}
	return hours + float64(len(fields)-1)/2
}

// resetTime is a reset moment as briefly as it stays unambiguous.
func resetTime(at time.Time) string {
	at = at.Local()
	switch {
	case time.Until(at) < 20*time.Hour:
		return at.Format("15:04")
	case time.Until(at) < 6*24*time.Hour:
		return at.Format("Mon 15:04")
	}
	return at.Format("2 Jan 15:04")
}

func (mode *InteractiveMode) connectProviderAccount(ctx context.Context, provider string, reconnect *accounts.Account) {
	options, err := mode.options.Host.AuthOptions(ctx)
	if err != nil {
		mode.showError(err)
		return
	}
	candidates := make([]InteractiveAuthProvider, 0, len(options.Login))
	rows := make([]tui.GridRow, 0, len(options.Login))
	for _, candidate := range options.Login {
		if provider != "" && candidate.ID != provider {
			continue
		}
		if reconnect != nil && aiauth.CredentialType(candidate.AuthType) != reconnect.Type {
			continue
		}
		if !candidate.LoginAvailable {
			continue
		}
		kind := "API key"
		if candidate.AuthType == aiauth.AuthTypeOAuth {
			kind = "Subscription"
		}
		rows = append(rows, tui.GridRow{Value: strconv.Itoa(len(candidates)), Cells: []string{candidate.Name, kind}, Search: candidate.Name + " " + candidate.ID + " " + kind})
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		mode.showStatusMessage("This provider is configured outside Orb.")
		return
	}
	index := 0
	if len(candidates) > 1 {
		chosen, ok := mode.providerMenu(ctx, "Connect provider", rows)
		if !ok {
			return
		}
		index, err = strconv.Atoi(chosen)
		if err != nil || index < 0 || index >= len(candidates) {
			return
		}
	}
	candidate := candidates[index]
	candidate.AccountLogin = true
	if reconnect != nil {
		candidate.AccountID = reconnect.ID
		candidate.AccountName = reconnect.Name
	} else {
		name, ok, err := mode.interactiveUI.Input(ctx, "Account name · Personal, Work…", nil, nil)
		if err != nil || !ok {
			return
		}
		candidate.AccountName = strings.TrimSpace(name)
	}
	mode.runLogin(candidate)
}

func (mode *InteractiveMode) manageProviderAccount(ctx context.Context, host InteractiveProviderHost, account accounts.Account) {
	mutable := account.ID != "ambient" && account.ID != "runtime"
	rows := []tui.GridRow{}
	add := func(value, label string) {
		rows = append(rows, tui.GridRow{Value: value, Cells: []string{label}, Search: label})
	}
	if mutable {
		add("reconnect", "Reconnect")
	}
	if account.Pause != nil {
		add("select", "Try again now")
	}
	add("rename", "Rename account")
	if mutable {
		add("remove", "Disconnect")
	}
	action, ok := mode.providerMenu(ctx, providerLabel(host, account.Provider)+" · "+account.Name, rows)
	if !ok {
		return
	}
	if action == "reconnect" {
		mode.connectProviderAccount(ctx, account.Provider, &account)
		return
	}
	if action == "select" {
		mode.switchProviderAccount(ctx, host, account)
		return
	}
	name := ""
	if action == "rename" {
		value, ok, err := mode.interactiveUI.Input(ctx, "Account name · empty to reset", nil, nil)
		if err != nil || !ok {
			return
		}
		name = value
	}
	if action == "remove" {
		confirmed, err := mode.interactiveUI.Confirm(ctx, "Disconnect account", account.Provider+" · "+account.Name, nil)
		if err != nil || !confirmed {
			return
		}
	}
	if err := host.ChangeAccount(ctx, account.Provider, account.ID, action, name); err != nil {
		mode.showError(err)
	}
}

func (mode *InteractiveMode) switchProviderAccount(ctx context.Context, host InteractiveProviderHost, account accounts.Account) {
	if mode.session != nil && mode.session.State().IsStreaming {
		mode.showError(fmt.Errorf("wait for the current response before switching providers"))
		return
	}
	if account.ID != "runtime" && (account.ID != "ambient" || !account.Active) {
		if err := host.ChangeAccount(ctx, account.Provider, account.ID, "select", ""); err != nil {
			mode.showError(err)
			return
		}
	}
	mode.showStatusMessage("Using " + providerLabel(host, account.Provider) + " · " + account.Name)
	if mode.session == nil {
		return
	}
	current := mode.session.State().Model
	if current != nil && string(current.Provider) == account.Provider {
		mode.ui.RequestRender()
		return
	}
	available := mode.session.AvailableModels()
	if index := slices.IndexFunc(available, func(model ai.Model) bool {
		return current != nil && string(model.Provider) == account.Provider && model.ID == current.ID
	}); index >= 0 {
		if err := mode.session.SetModel(ctx, available[index]); err != nil {
			mode.showError(err)
		}
		mode.ui.RequestRender()
		return
	}
	// Provider changes keep the model choice explicit when no identical model exists.
	mode.showModelSelector(account.Provider)
}
