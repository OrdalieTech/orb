package modes

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/tui"

	theme "github.com/OrdalieTech/orb/agent/modes/theme"
)

// InteractiveUI backs the extensions.UI interface with TUI components.
type InteractiveUI struct {
	mode *InteractiveMode

	mu                        sync.Mutex
	widgets                   map[string]widgetEntry
	widgetComps               map[string]tui.Component
	editorFactory             extensions.EditorFactory
	acProviders               []extensions.AutocompleteProviderFactory
	terminalInputListeners    map[uint64]func()
	nextTerminalInputListener uint64
	workingMessage            *string
	workingVisible            bool
	workingIndicator          *extensions.WorkingIndicatorOptions
	customFooter              extensions.Component
	customHeader              extensions.Component
	widgetOrder               []string
	builtInFooter             []tui.Component
	builtInHeader             []tui.Component
	// dialogs are the extension dialogs on screen, newest last: a newer one shows above the older ones,
	// which show again when it closes (pi 1.4.0).
	dialogs []*openDialog
	// inline are the inline custom components, newest last: the newest stands in the editor's place,
	// and the one below shows again when it closes (pi 1.4.0).
	inline []*inlineComponent
	// customOverlays are the open Custom overlays, oldest first, each with the function that closes it.
	customOverlays []customOverlay
}

type customOverlay struct {
	handle  tui.OverlayHandle
	release func()
}

// customReleased is the result a reset hands a Custom overlay: closed without an answer.
type customReleased struct{}

type widgetEntry struct {
	placement extensions.WidgetPlacement
}

func NewInteractiveUI(mode *InteractiveMode) *InteractiveUI {
	ui := &InteractiveUI{
		mode:                   mode,
		widgets:                make(map[string]widgetEntry),
		widgetComps:            make(map[string]tui.Component),
		terminalInputListeners: make(map[uint64]func()),
		workingVisible:         true,
	}
	if mode.footer != nil {
		ui.builtInFooter = mode.footer.Children()
	}
	if mode.header != nil {
		ui.builtInHeader = mode.header.Children()
	}
	return ui
}

// ─── Dialogs ─────────────────────────────────────────────

func (ui *InteractiveUI) Select(ctx context.Context, title string, options []string, opts *extensions.DialogOptions) (string, bool, error) {
	items := make([]tui.SelectItem, len(options))
	for i, opt := range options {
		items[i] = tui.SelectItem{Value: opt, Label: opt}
	}
	return ui.selectItems(ctx, title, items, opts)
}

func (ui *InteractiveUI) selectItems(ctx context.Context, title string, items []tui.SelectItem, opts *extensions.DialogOptions) (string, bool, error) {
	return ui.selectItemsFrom(ctx, title, items, opts, 0)
}

// selectItemsFrom is selectItems with the cursor starting on items[selected].
func (ui *InteractiveUI) selectItemsFrom(ctx context.Context, title string, items []tui.SelectItem, opts *extensions.DialogOptions, selected int) (string, bool, error) {
	signal := dialogSignal(opts)
	if signal.Err() != nil {
		return "", false, nil
	}
	result, submit, cancel := dialogResolvers()
	// A runtime input request that says what it presents raises it as an interrupt card.
	card := ""
	if presentation := extensions.InputOptionsFromContext(ctx).Presentation; presentation != nil {
		card = strings.ToUpper(presentation.Kind)
	}
	dialog := NewExtensionSelectorItemsComponent(title, items, submit, cancel,
		&extensionDialogOptions{ui: ui.mode.ui, timeout: dialogTimeout(opts), card: card, onToggleToolsExpanded: func() {
			ui.SetToolsExpanded(!ui.GetToolsExpanded())
		}},
	)
	if selected > 0 && selected < len(items) {
		dialog.selected = selected
		dialog.updateList()
	}
	closeDialog := ui.showDialog(dialog, dialog.cancel, title)
	defer func() {
		dialog.Dispose()
		closeDialog()
	}()
	value, ok, err := awaitDialog(ctx, signal, result)
	if card != "" && err == nil {
		ui.mode.addInterruptStamp(card, value, ok)
	}
	return value, ok, err
}

type inlineComponent struct {
	view, focus tui.Component
	savedText   string
}

type openDialog struct {
	cancel func()
	handle tui.OverlayHandle
}

// showDialog floats an extension dialog above the open ones, calling a user who
// is away to it, and returns what closes it.
func (ui *InteractiveUI) showDialog(component tui.Component, cancel func(), title string) func() {
	entry := &openDialog{cancel: cancel, handle: ui.floatDialog(component)}
	ui.mu.Lock()
	ui.dialogs = append(ui.dialogs, entry)
	ui.mu.Unlock()
	ui.mode.ui.RequestRender()
	first, _, _ := strings.Cut(title, "\n")
	ui.mode.ui.Attention("Orb", first)
	return func() {
		ui.mu.Lock()
		ui.dialogs = slices.DeleteFunc(ui.dialogs, func(open *openDialog) bool { return open == entry })
		ui.mu.Unlock()
		entry.handle.Hide()
		ui.mode.ui.RequestRender()
	}
}

type dialogResult struct {
	value     string
	cancelled bool
}

// dialogResolvers returns a one-shot result channel with its submit and
// cancel callbacks; only the first resolution counts.
func dialogResolvers() (chan dialogResult, func(string), func()) {
	result := make(chan dialogResult, 1)
	resolve := func(value dialogResult) {
		select {
		case result <- value:
		default:
		}
	}
	return result, func(value string) { resolve(dialogResult{value: value}) }, func() { resolve(dialogResult{cancelled: true}) }
}

func dialogSignal(opts *extensions.DialogOptions) context.Context {
	if opts != nil && opts.Signal != nil {
		return opts.Signal
	}
	return context.Background()
}

func awaitDialog(ctx, signal context.Context, result chan dialogResult) (string, bool, error) {
	select {
	case r := <-result:
		return r.value, !r.cancelled, nil
	case <-signal.Done():
		return "", false, nil
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
}

func (ui *InteractiveUI) Confirm(ctx context.Context, title, message string, opts *extensions.DialogOptions) (bool, error) {
	options := []string{"Yes", "No"}
	selected, ok, err := ui.Select(ctx, title+"\n"+message, options, opts)
	if err != nil || !ok {
		return false, err
	}
	return selected == "Yes", nil
}

func (ui *InteractiveUI) Input(ctx context.Context, title string, placeholder *string, opts *extensions.DialogOptions) (string, bool, error) {
	placeholderValue := ""
	if placeholder != nil {
		placeholderValue = *placeholder
	}
	return ui.inputDialog(ctx, title, placeholderValue, "", opts)
}

func (ui *InteractiveUI) inputWithInitialValue(ctx context.Context, title, initialValue string, opts *extensions.DialogOptions) (string, bool, error) {
	return ui.inputDialog(ctx, title, "", initialValue, opts)
}

func (ui *InteractiveUI) inputDialog(ctx context.Context, title, placeholder, initialValue string, opts *extensions.DialogOptions) (string, bool, error) {
	signal := dialogSignal(opts)
	if signal.Err() != nil {
		return "", false, nil
	}
	result, submit, cancel := dialogResolvers()
	dialog := NewExtensionInputComponent(title, placeholder, submit, cancel,
		&extensionDialogOptions{ui: ui.mode.ui, timeout: dialogTimeout(opts)},
	)
	if initialValue != "" {
		dialog.SetValue(initialValue)
	}
	closeDialog := ui.showDialog(dialog, dialog.cancel, title)
	defer func() {
		dialog.Dispose()
		closeDialog()
	}()
	return awaitDialog(ctx, signal, result)
}

// ─── Notifications & Status ──────────────────────────────

func (ui *InteractiveUI) Notify(message string, notifyType extensions.NotificationType) {
	switch notifyType {
	case extensions.NotifyWarning:
		ui.mode.chat.AddChild(tui.NewSpacer(1))
		ui.mode.chat.AddChild(tui.NewText(theme.FG("warning", "Warning: "+message), ui.mode.currentOutputPad()+2, 0, nil))
	case extensions.NotifyError:
		ui.mode.chat.AddChild(tui.NewSpacer(1))
		ui.mode.chat.AddChild(tui.NewText(theme.FG("error", "Error: "+message), ui.mode.currentOutputPad()+2, 0, nil))
	default:
		ui.mode.showStatusMessage(message)
		return
	}
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) OnTerminalInput(handler extensions.TerminalInputHandler) func() {
	if handler == nil {
		return func() {}
	}
	unsubscribe := ui.mode.ui.AddInputListener(func(data string) tui.InputListenerResult {
		result := handler(data)
		if result == nil {
			return tui.InputListenerResult{}
		}
		return tui.InputListenerResult{Consume: result.Consume, Data: result.Data}
	})
	ui.mu.Lock()
	ui.nextTerminalInputListener++
	id := ui.nextTerminalInputListener
	ui.terminalInputListeners[id] = unsubscribe
	ui.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			unsubscribe()
			ui.mu.Lock()
			delete(ui.terminalInputListeners, id)
			ui.mu.Unlock()
		})
	}
}

func (ui *InteractiveUI) clearTerminalInputListeners() {
	ui.mu.Lock()
	listeners := make([]func(), 0, len(ui.terminalInputListeners))
	for id, unsubscribe := range ui.terminalInputListeners {
		listeners = append(listeners, unsubscribe)
		delete(ui.terminalInputListeners, id)
	}
	ui.mu.Unlock()
	for _, unsubscribe := range listeners {
		unsubscribe()
	}
}

func (ui *InteractiveUI) SetStatus(key string, text *string) {
	ui.mode.mu.Lock()
	if text == nil {
		delete(ui.mode.footerStatuses, key)
	} else {
		ui.mode.footerStatuses[key] = *text
	}
	ui.mode.mu.Unlock()
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) SetWorkingMessage(msg *string) {
	ui.mu.Lock()
	ui.workingMessage = cloneStringPointer(msg)
	ui.mu.Unlock()
	ui.mutateWorkingIndicator(func(indicator *StatusIndicator) {
		indicator.SetMessage(workingMessage(msg))
	})
}

func (ui *InteractiveUI) SetWorkingVisible(visible bool) {
	ui.mu.Lock()
	ui.workingVisible = visible
	ui.mu.Unlock()
	if !visible {
		ui.mode.clearStatusIndicatorKind(StatusWorking)
		return
	}
	ui.showWorkingIndicator()
}

func (ui *InteractiveUI) SetWorkingIndicator(opts *extensions.WorkingIndicatorOptions) {
	copy := cloneWorkingIndicatorOptions(opts)
	ui.mu.Lock()
	ui.workingIndicator = copy
	ui.mu.Unlock()
	ui.mutateWorkingIndicator(func(indicator *StatusIndicator) {
		indicator.SetIndicator(loaderIndicatorOptions(copy))
	})
	ui.mode.ui.RequestRender()
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneWorkingIndicatorOptions(value *extensions.WorkingIndicatorOptions) *extensions.WorkingIndicatorOptions {
	if value == nil {
		return nil
	}
	copy := *value
	if value.Frames != nil {
		copy.Frames = append([]string{}, value.Frames...)
	}
	return &copy
}

func workingMessage(value *string) string {
	if value == nil {
		return "working"
	}
	return *value
}

func loaderIndicatorOptions(value *extensions.WorkingIndicatorOptions) *tui.LoaderIndicatorOptions {
	if value == nil {
		return nil
	}
	frames := []string(nil)
	if value.Frames != nil {
		frames = append([]string{}, value.Frames...)
	}
	interval := time.Duration(0)
	if value.IntervalMS > 0 {
		interval = time.Duration(value.IntervalMS) * time.Millisecond
	}
	return &tui.LoaderIndicatorOptions{Frames: frames, Interval: interval}
}

// Lookup and mutation of the working indicator must stay atomic or a concurrent Dispose can be resurrected by
// Loader.SetIndicator's unconditional ticker restart.
func (ui *InteractiveUI) mutateWorkingIndicator(mutate func(indicator *StatusIndicator)) {
	ui.mode.mu.Lock()
	defer ui.mode.mu.Unlock()
	indicator, ok := ui.mode.statusIndicator.(*StatusIndicator)
	if !ok || indicator.Kind != StatusWorking {
		return
	}
	mutate(indicator)
}

func (ui *InteractiveUI) showWorkingIndicator() {
	ui.mu.Lock()
	visible := ui.workingVisible
	message := cloneStringPointer(ui.workingMessage)
	options := cloneWorkingIndicatorOptions(ui.workingIndicator)
	ui.mu.Unlock()
	if !visible {
		ui.mode.clearStatusIndicatorKind("")
		return
	}
	ui.mode.mu.Lock()
	streaming := ui.mode.streaming
	current, isWorking := ui.mode.statusIndicator.(*StatusIndicator)
	isWorking = isWorking && current.Kind == StatusWorking
	ui.mode.mu.Unlock()
	if streaming && !isWorking {
		ui.mode.setStatus(NewWorkingStatusIndicator(ui.mode.ui, workingMessage(message), ui.mode.runStart(), options))
	}
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) SetHiddenThinkingLabel(label *string) {
	resolved := "Thinking..."
	if label != nil {
		resolved = *label
	}
	ui.mode.mu.Lock()
	ui.mode.thinkingLabel = resolved
	component := ui.mode.currentStreaming
	ui.mode.mu.Unlock()
	if ui.mode.chat != nil {
		for _, child := range ui.mode.chat.Children() {
			if assistant, ok := child.(*AssistantMessageComponent); ok {
				assistant.SetHiddenThinkingLabel(resolved)
			}
		}
	}
	if component != nil {
		component.SetHiddenThinkingLabel(resolved)
	}
	if ui.mode.chat != nil {
		ui.mode.chat.Invalidate()
	}
	ui.mode.ui.RequestRender()
}

// ─── Widgets ─────────────────────────────────────────────

func (ui *InteractiveUI) SetWidget(key string, widget *extensions.Widget, opts *extensions.WidgetOptions) {
	placement := extensions.WidgetAboveEditor
	if opts != nil && opts.Placement != "" {
		placement = opts.Placement
	}
	ui.mu.Lock()
	existing := ui.widgetComps[key]
	delete(ui.widgets, key)
	delete(ui.widgetComps, key)
	if index := slices.Index(ui.widgetOrder, key); index >= 0 {
		ui.widgetOrder = slices.Delete(ui.widgetOrder, index, index+1)
	}
	ui.mu.Unlock()
	disposeExtensionComponent(existing)
	if widget == nil {
		ui.renderWidgets()
		return
	}

	var component extensions.Component
	if widget.Factory != nil {
		component = widget.Factory(ui.mode, ui.Theme())
	} else {
		container := &tui.Container{}
		limit := min(len(widget.Lines), 10)
		for _, line := range widget.Lines[:limit] {
			container.AddChild(tui.NewText(line, 1, 0, nil))
		}
		if len(widget.Lines) > 10 {
			container.AddChild(tui.NewText(theme.FG("muted", "... (widget truncated)"), 1, 0, nil))
		}
		component = container
	}
	if component != nil {
		ui.mu.Lock()
		ui.widgets[key] = widgetEntry{placement: placement}
		ui.widgetComps[key] = component
		ui.widgetOrder = append(ui.widgetOrder, key)
		ui.mu.Unlock()
	}
	ui.renderWidgets()
}

func (ui *InteractiveUI) renderWidgets() {
	ui.mu.Lock()
	type placedComponent struct {
		placement extensions.WidgetPlacement
		component extensions.Component
	}
	components := make([]placedComponent, 0, len(ui.widgetOrder))
	for _, key := range ui.widgetOrder {
		entry, exists := ui.widgets[key]
		component := ui.widgetComps[key]
		if exists && component != nil {
			components = append(components, placedComponent{placement: entry.placement, component: component})
		}
	}
	if ui.mode.widgetAbove != nil {
		ui.mode.widgetAbove.Clear()
		if slices.ContainsFunc(components, func(entry placedComponent) bool { return entry.placement != extensions.WidgetBelowEditor }) {
			ui.mode.widgetAbove.AddChild(tui.NewSpacer(1))
			for _, entry := range components {
				if entry.placement != extensions.WidgetBelowEditor {
					ui.mode.widgetAbove.AddChild(entry.component)
				}
			}
		}
	}
	if ui.mode.widgetBelow != nil {
		ui.mode.widgetBelow.Clear()
		for _, entry := range components {
			if entry.placement == extensions.WidgetBelowEditor {
				ui.mode.widgetBelow.AddChild(entry.component)
			}
		}
	}
	ui.mu.Unlock()
	if ui.mode.ui != nil {
		ui.mode.ui.RequestRender()
	}
}

func (ui *InteractiveUI) clearWidgets() {
	ui.mu.Lock()
	components := make([]extensions.Component, 0, len(ui.widgetComps))
	for _, placement := range []extensions.WidgetPlacement{extensions.WidgetAboveEditor, extensions.WidgetBelowEditor} {
		for _, key := range ui.widgetOrder {
			if ui.widgets[key].placement == placement {
				components = append(components, ui.widgetComps[key])
			}
		}
	}
	ui.widgets = make(map[string]widgetEntry)
	ui.widgetComps = make(map[string]tui.Component)
	ui.widgetOrder = nil
	ui.mu.Unlock()
	for _, component := range components {
		disposeExtensionComponent(component)
	}
	ui.renderWidgets()
}

func (ui *InteractiveUI) resetExtensionUI() {
	ui.mu.Lock()
	dialogs := ui.dialogs
	ui.dialogs, ui.inline = nil, nil // a stale inline component's close then changes nothing
	ui.mu.Unlock()
	for _, dialog := range dialogs {
		dialog.cancel()
	}
	// Hide the dialog windows deterministically (their goroutines' deferred
	// hides are async and idempotent), then close every tracked Custom overlay,
	// hidden ones included, newest first — never a blind top-of-stack pop,
	// which could hit a built-in menu window the reset does not own.
	ui.mu.Lock()
	customs := ui.customOverlays
	ui.customOverlays = nil
	ui.mu.Unlock()
	for _, dialog := range dialogs {
		dialog.handle.Hide()
	}
	for _, custom := range slices.Backward(customs) {
		custom.release()
	}
	ui.clearTerminalInputListeners()
	ui.SetFooter(nil)
	ui.SetHeader(nil)
	ui.clearWidgets()
	ui.mode.mu.Lock()
	clear(ui.mode.footerStatuses)
	ui.mode.thinkingLabel = "Thinking..."
	ui.mode.mu.Unlock()
	if ui.mode.footer != nil {
		ui.mode.footer.Invalidate()
	}
	ui.mu.Lock()
	ui.acProviders = nil
	ui.editorFactory = nil
	ui.workingMessage = nil
	ui.workingVisible = true
	ui.workingIndicator = nil
	ui.mu.Unlock()
	if ui.mode.editor != nil {
		ui.mode.editor.OnExtensionShortcut = nil
		if ui.mode.editorContainer != nil && ui.mode.ui != nil {
			ui.mode.installEditorFactory(nil)
		}
	}
	if ui.mode.session != nil {
		ui.mode.setupAutocomplete()
	}
	if ui.mode.ui != nil {
		ui.mode.updateTerminalTitle()
	}
	ui.mutateWorkingIndicator(func(indicator *StatusIndicator) {
		indicator.SetIndicator(nil)
		indicator.SetMessage(fmt.Sprintf("Working... (%s to interrupt)", KeyText("app.interrupt")))
	})
	ui.SetHiddenThinkingLabel(nil)
}

// ─── Layout ──────────────────────────────────────────────

func (ui *InteractiveUI) SetFooter(factory extensions.FooterFactory) {
	ui.mu.Lock()
	previous := ui.customFooter
	ui.customFooter = nil
	ui.mu.Unlock()
	disposeExtensionComponent(previous)
	if ui.mode.footer == nil {
		return
	}
	ui.mode.footer.Clear()
	if factory == nil {
		if len(ui.builtInFooter) > 0 {
			for _, component := range ui.builtInFooter {
				ui.mode.footer.AddChild(component)
			}
		} else if ui.mode.session != nil {
			ui.mode.footer.AddChild(NewFooterComponent(ui.mode.session, ui.mode, ui.mode.options.Verbose))
		}
	} else if component := factory(ui.mode, ui.Theme(), ui.mode); component != nil {
		ui.mu.Lock()
		ui.customFooter = component
		ui.mu.Unlock()
		ui.mode.footer.AddChild(component)
	}
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) SetHeader(factory extensions.HeaderFactory) {
	ui.mu.Lock()
	previous := ui.customHeader
	ui.customHeader = nil
	ui.mu.Unlock()
	disposeExtensionComponent(previous)
	if ui.mode.header == nil {
		return
	}
	ui.mode.header.Clear()
	if factory != nil {
		if component := factory(ui.mode, ui.Theme()); component != nil {
			setExpandedComponent(component, ui.mode.currentToolsExpanded())
			ui.mu.Lock()
			ui.customHeader = component
			ui.mu.Unlock()
			ui.mode.header.AddChild(component)
		}
	} else if len(ui.builtInHeader) > 0 {
		expanded := ui.mode.currentToolsExpanded()
		for _, component := range ui.builtInHeader {
			setExpandedComponent(component, expanded)
			ui.mode.header.AddChild(component)
		}
	} else {
		ui.mode.addDefaultHeader()
	}
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) SetTitle(title string) {
	ui.mode.ui.Terminal().SetTitle(title)
}

func (ui *InteractiveUI) Custom(ctx context.Context, factory extensions.CustomFactory, opts *extensions.CustomOptions) (any, bool, error) {
	if factory == nil {
		return nil, false, nil
	}
	savedText := ui.mode.activeEditorText(true)
	overlay := opts != nil && opts.Overlay
	result := make(chan any, 1)
	var transactionMu sync.Mutex
	closed := false
	var component extensions.Component
	var tuiOverlay tui.OverlayHandle
	entry := &inlineComponent{}
	restoreEditor := func() {
		ui.mu.Lock()
		open := slices.Contains(ui.inline, entry)
		ui.inline = slices.DeleteFunc(ui.inline, func(open *inlineComponent) bool { return open == entry })
		var below *inlineComponent
		if count := len(ui.inline); count > 0 {
			below = ui.inline[count-1]
		}
		ui.mu.Unlock()
		if !open {
			return // never shown, or dropped by a reset
		}
		ui.mode.editorContainer.Clear()
		var focus tui.Component
		if below != nil {
			ui.mode.editorContainer.AddChild(below.view)
			focus = below.focus
		} else {
			ui.mode.restoreEditorComponent()
			ui.mode.setActiveEditorText(savedText)
			focus = ui.mode.activeEditorFocus()
		}
		// Overlays, shown or hidden, hand focus back to what replaced this one; one that owns the keyboard keeps it.
		ui.mode.ui.RetargetFocus(entry.focus, focus)
		if !ui.mode.ui.HasOverlay() {
			ui.mode.ui.SetFocus(focus)
		}
		ui.mode.ui.RequestRender()
	}
	done := func(value any) {
		transactionMu.Lock()
		if closed {
			transactionMu.Unlock()
			return
		}
		closed = true
		installedComponent := component
		installedOverlay := tuiOverlay
		transactionMu.Unlock()
		if overlay {
			if installedOverlay != nil {
				ui.untrackCustomOverlay(installedOverlay)
				installedOverlay.Hide()
			} else {
				ui.mode.ui.HideOverlay()
			}
		} else {
			restoreEditor()
		}
		disposeExtensionComponent(installedComponent)
		result <- value
	}
	created, err := factory(ui.mode, ui.Theme(), extensionKeybindings{ui.mode.keybindings}, done)
	transactionMu.Lock()
	if closed {
		transactionMu.Unlock()
		return <-result, true, nil
	}
	if err != nil {
		closed = true
		transactionMu.Unlock()
		if !overlay {
			restoreEditor()
		}
		return nil, false, err
	}
	if created == nil {
		closed = true
		transactionMu.Unlock()
		return nil, false, nil
	}
	component = created
	view := tuiInputComponent(component)
	var overlayHandle *interactiveOverlayHandle
	if overlay {
		resolved := resolveCustomOverlayOptions(opts, component)
		if resolved == nil {
			tuiOverlay = ui.mode.ui.ShowOverlay(view, tui.OverlayOptions{Backdrop: backdropStyle()})
		} else {
			tuiOverlay = ui.mode.ui.ShowOverlay(view, toTUIOverlayOptions(*resolved))
		}
		ui.trackCustomOverlay(tuiOverlay, func() { done(customReleased{}) })
		overlayHandle = &interactiveOverlayHandle{overlay: tuiOverlay}
	} else {
		entry.view, entry.focus = view, extensionFocus(view)
		ui.mu.Lock()
		if len(ui.inline) > 0 {
			savedText = ui.inline[0].savedText // the editor's text, from before the first one
		}
		entry.savedText = savedText
		ui.inline = append(ui.inline, entry)
		ui.mu.Unlock()
		ui.mode.editorContainer.Clear()
		ui.mode.editorContainer.AddChild(view)
		ui.mode.ui.SetFocus(entry.focus)
	}
	transactionMu.Unlock()
	if overlay && opts.OnHandle != nil {
		opts.OnHandle(overlayHandle)
	}
	ui.mode.ui.RequestRender()
	// A custom component answering a runtime input request asks a question.
	if extensions.InputOptionsFromContext(ctx).Presentation != nil {
		ui.mode.ui.Attention("Orb", "Waiting for your answer")
	}
	select {
	case value := <-result:
		if _, released := value.(customReleased); released {
			return nil, false, nil
		}
		return value, true, nil
	case <-ctx.Done():
		transactionMu.Lock()
		if !closed {
			closed = true
			installedComponent := component
			installedOverlay := tuiOverlay
			transactionMu.Unlock()
			if overlay {
				if installedOverlay != nil {
					ui.untrackCustomOverlay(installedOverlay)
					installedOverlay.Hide()
				}
			} else {
				restoreEditor()
			}
			disposeExtensionComponent(installedComponent)
		} else {
			transactionMu.Unlock()
		}
		return nil, false, ctx.Err()
	}
}

func disposeExtensionComponent(component extensions.Component) {
	disposable, ok := component.(extensions.DisposableComponent)
	if !ok {
		return
	}
	defer func() { _ = recover() }()
	disposable.Dispose()
}

// tuiInputComponent adapts raw-input extension components (the JS host's wire
// components) to TUI key events; native TUI components pass through.
func tuiInputComponent(component extensions.Component) extensions.Component {
	if _, native := component.(tui.InputHandler); native {
		return component
	}
	switch typed := component.(type) {
	case extensions.FocusableComponent:
		return &rawFocusableComponent{rawInputComponent{typed}, typed}
	case extensions.InputComponent:
		return &rawInputComponent{typed}
	}
	return component
}

type rawInputComponent struct{ extensions.InputComponent }

func (component *rawInputComponent) HandleInput(event tui.KeyEvent) {
	component.HandleRawInput(event.Raw)
}

type rawFocusableComponent struct {
	rawInputComponent
	focus extensions.FocusableComponent
}

func (component *rawFocusableComponent) SetFocused(focused bool) { component.focus.SetFocused(focused) }

// extensionFocus is what takes focus for an extension component: an editor through its adapter.
func extensionFocus(component extensions.Component) tui.Component {
	if editor, ok := component.(extensions.EditorComponent); ok {
		return extensionEditorAdapter{EditorComponent: editor}
	}
	return component
}

func resolveCustomOverlayOptions(opts *extensions.CustomOptions, component extensions.Component) *extensions.OverlayOptions {
	if opts != nil {
		if opts.DynamicOverlayOptions != nil {
			resolved := opts.DynamicOverlayOptions()
			return &resolved
		}
		if opts.StaticOverlayOptions != nil {
			resolved := *opts.StaticOverlayOptions
			return &resolved
		}
	}
	if sized, ok := component.(interface{ Width() int }); ok && sized.Width() > 0 {
		return &extensions.OverlayOptions{Width: sized.Width()}
	}
	return nil
}

func toTUIOverlayOptions(value extensions.OverlayOptions) tui.OverlayOptions {
	var backdrop tui.StyleFunc
	if value.Backdrop || !value.NonCapturing {
		backdrop = backdropStyle()
	}
	return tui.OverlayOptions{
		Backdrop:     backdrop,
		Width:        overlaySizeValue(value.Width),
		MinWidth:     value.MinWidth,
		MaxHeight:    overlaySizeValue(value.MaxHeight),
		Anchor:       overlayAnchor(value.Anchor),
		OffsetX:      value.OffsetX,
		OffsetY:      value.OffsetY,
		Row:          overlaySizeValue(value.Row),
		Col:          overlaySizeValue(value.Column),
		Margin:       overlayMargin(value.Margin),
		Visible:      value.Visible,
		NonCapturing: value.NonCapturing,
	}
}

func overlaySizeValue(value any) tui.SizeValue {
	switch typed := value.(type) {
	case int:
		return tui.AbsoluteSize(typed)
	case int64:
		return tui.AbsoluteSize(int(typed))
	case float64:
		return tui.AbsoluteSize(int(typed))
	case string:
		if strings.HasSuffix(typed, "%") {
			var percent float64
			if _, err := fmt.Sscanf(strings.TrimSuffix(typed, "%"), "%f", &percent); err == nil {
				return tui.PercentSize(percent)
			}
		}
	}
	return tui.SizeValue{}
}

func overlayAnchor(value extensions.OverlayAnchor) tui.OverlayAnchor {
	switch value {
	case extensions.OverlayTop:
		return tui.OverlayTopCenter
	case extensions.OverlayLeft:
		return tui.OverlayLeftCenter
	case extensions.OverlayRight:
		return tui.OverlayRightCenter
	case extensions.OverlayBottom:
		return tui.OverlayBottomCenter
	default:
		return tui.OverlayAnchor(value)
	}
}

func overlayMargin(value any) *tui.OverlayMargin {
	switch typed := value.(type) {
	case int:
		return tui.UniformOverlayMargin(typed)
	case int64:
		return tui.UniformOverlayMargin(int(typed))
	case float64:
		return tui.UniformOverlayMargin(int(typed))
	case map[string]int:
		return &tui.OverlayMargin{Top: typed["top"], Right: typed["right"], Bottom: typed["bottom"], Left: typed["left"]}
	case *tui.OverlayMargin:
		if typed == nil {
			return nil
		}
		copy := *typed
		return &copy
	case tui.OverlayMargin:
		copy := typed
		return &copy
	}
	return nil
}

type interactiveOverlayHandle struct {
	overlay tui.OverlayHandle
}

func (handle *interactiveOverlayHandle) Hide()                 { handle.overlay.Hide() }
func (handle *interactiveOverlayHandle) SetHidden(hidden bool) { handle.overlay.SetHidden(hidden) }
func (handle *interactiveOverlayHandle) IsHidden() bool        { return handle.overlay.IsHidden() }
func (handle *interactiveOverlayHandle) Focus()                { handle.overlay.Focus() }
func (handle *interactiveOverlayHandle) Unfocus(options ...extensions.OverlayUnfocusOptions) {
	if len(options) == 0 {
		handle.overlay.Unfocus()
		return
	}
	target := tui.Component(options[0].Target)
	if editor, ok := options[0].Target.(extensions.EditorComponent); ok {
		target = extensionEditorAdapter{EditorComponent: editor}
	}
	handle.overlay.Unfocus(tui.OverlayUnfocusOptions{Target: target})
}
func (handle *interactiveOverlayHandle) IsFocused() bool { return handle.overlay.IsFocused() }

// ─── Editor ──────────────────────────────────────────────

func (ui *InteractiveUI) PasteToEditor(text string) {
	ui.mode.sendActiveEditorInput("\x1b[200~" + text + "\x1b[201~")
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) SetEditorText(text string) {
	ui.mode.setActiveEditorText(text)
	ui.mode.ui.RequestRender()
}

func (ui *InteractiveUI) GetEditorText() string {
	return ui.mode.activeEditorText(true)
}

func (ui *InteractiveUI) Editor(ctx context.Context, title string, prefill *string) (string, bool, error) {
	result, submit, cancel := dialogResolvers()
	prefillValue := ""
	if prefill != nil {
		prefillValue = *prefill
	}
	externalEditorCommand := ""
	if ui.mode.session != nil {
		externalEditorCommand = ui.mode.session.InteractiveModeSettings().ExternalEditor
	}
	editor := NewExtensionEditorComponent(ui.mode.ui, ui.mode.keybindings, title, prefillValue, submit, cancel, externalEditorCommand)
	defer ui.showDialog(editor, editor.cancel, title)()
	return awaitDialog(ctx, context.Background(), result)
}

func (ui *InteractiveUI) trackCustomOverlay(handle tui.OverlayHandle, release func()) {
	if handle == nil {
		return
	}
	ui.mu.Lock()
	ui.customOverlays = append(ui.customOverlays, customOverlay{handle, release})
	ui.mu.Unlock()
}

func (ui *InteractiveUI) untrackCustomOverlay(handle tui.OverlayHandle) {
	ui.mu.Lock()
	ui.customOverlays = slices.DeleteFunc(ui.customOverlays, func(open customOverlay) bool { return open.handle == handle })
	ui.mu.Unlock()
}

func backdropStyle() tui.StyleFunc {
	return func(text string) string {
		current := theme.Current()
		if current != nil {
			background, bgErr := current.BackgroundANSI("modalBackdropBg")
			foreground, fgErr := current.ForegroundANSI("modalBackdropText")
			if bgErr == nil && fgErr == nil {
				return background + foreground + text + "\x1b[39m\x1b[49m"
			}
		}
		style := "\x1b[48;5;234m\x1b[38;5;244m"
		if current != nil {
			var red, green, blue int
			if _, err := fmt.Sscanf(current.ExportColors()["pageBg"], "#%02x%02x%02x", &red, &green, &blue); err == nil && red+green+blue > 384 {
				style = "\x1b[48;5;252m\x1b[38;5;243m"
			}
		}
		return style + text + "\x1b[0m"
	}
}

func configOverlayOptions() tui.OverlayOptions {
	return toTUIOverlayOptions(*extensions.ModalOptions().StaticOverlayOptions)
}

// floatDialog wraps a dialog component in the shared window chrome and shows
// it as a centered floating overlay over the veiled page.
func (ui *InteractiveUI) floatDialog(component tui.Component) tui.OverlayHandle {
	frame := menuFrame("", component)
	if dialog, ok := component.(*ExtensionSelectorComponent); ok && dialog.interrupt {
		return ui.mode.ui.ShowOverlay(interruptFrame{frame}, configOverlayOptions())
	}
	return ui.mode.ui.ShowOverlay(frame, configOverlayOptions())
}

func dialogTimeout(opts *extensions.DialogOptions) *int64 {
	if opts == nil {
		return nil
	}
	return opts.Timeout
}

func (ui *InteractiveUI) AddAutocompleteProvider(factory extensions.AutocompleteProviderFactory) {
	ui.mu.Lock()
	ui.acProviders = append(ui.acProviders, factory)
	ui.mu.Unlock()
	ui.mode.setupAutocomplete()
}

func (ui *InteractiveUI) SetEditorComponent(factory extensions.EditorFactory) {
	ui.mu.Lock()
	ui.editorFactory = factory
	ui.mu.Unlock()
	ui.mode.installEditorFactory(factory)
}

func (ui *InteractiveUI) GetEditorComponent() extensions.EditorFactory {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	return ui.editorFactory
}

// ─── Theme ───────────────────────────────────────────────

func (ui *InteractiveUI) Theme() extensions.Theme {
	return themeAdapter{value: theme.Current()}
}

func (ui *InteractiveUI) GetAllThemes() []extensions.ThemeInfo {
	return theme.GetAllThemes()
}

func (ui *InteractiveUI) GetTheme(name string) extensions.Theme {
	value := theme.GetTheme(name)
	if value == nil {
		return nil
	}
	return themeAdapter{value: value}
}

func (ui *InteractiveUI) SetTheme(value any) extensions.ThemeSetResult {
	switch typed := value.(type) {
	case themeAdapter:
		if ui.mode.themeController == nil {
			return extensions.ThemeSetResult{Error: "theme controller is not initialized"}
		}
		if err := ui.mode.themeController.SetInstance(typed.value); err != nil {
			return extensions.ThemeSetResult{Error: err.Error()}
		}
		ui.mode.applyTheme()
		return extensions.ThemeSetResult{Success: true}
	case string:
		if err := theme.SetTheme(typed); err != nil {
			return extensions.ThemeSetResult{Error: err.Error()}
		}
		if err := ui.mode.session.SetTheme(typed); err != nil {
			return extensions.ThemeSetResult{Error: err.Error()}
		}
		// The choice is now persisted, so the --use-theme override is spent.
		ui.mode.themeSetting = ""
		ui.mode.applyTheme()
		return extensions.ThemeSetResult{Success: true}
	default:
		return extensions.ThemeSetResult{Error: "theme must be a string name or theme instance"}
	}
}

type extensionEditorAdapter struct{ extensions.EditorComponent }

func (adapter extensionEditorAdapter) HandleInput(event tui.KeyEvent) {
	adapter.EditorComponent.HandleInput(event.Raw)
}
func (adapter extensionEditorAdapter) SetFocused(focused bool) {
	if component, ok := adapter.EditorComponent.(interface{ SetFocused(bool) }); ok {
		component.SetFocused(focused)
	}
}

type extensionKeybindings struct{ manager *tui.KeybindingsManager }

func (bindings extensionKeybindings) Matches(input, binding string) bool {
	return bindings.manager.Matches(input, binding)
}
func (bindings extensionKeybindings) Keys(binding string) []string {
	return keyStrings(bindings.manager.Keys(binding))
}
func (bindings extensionKeybindings) Definition(binding string) extensions.KeybindingDefinition {
	definition, _ := bindings.manager.Definition(binding)
	return extensions.KeybindingDefinition{DefaultKeys: keyStrings(definition.DefaultKeys), Description: definition.Description}
}
func (bindings extensionKeybindings) Conflicts() []extensions.KeybindingConflict {
	conflicts := bindings.manager.Conflicts()
	result := make([]extensions.KeybindingConflict, len(conflicts))
	for index := range conflicts {
		result[index] = extensions.KeybindingConflict{Key: string(conflicts[index].Key), Bindings: append([]string(nil), conflicts[index].Keybindings...)}
	}
	return result
}
func (bindings extensionKeybindings) UserBindings() map[string][]string {
	return keybindingStrings(bindings.manager.UserBindings())
}
func (bindings extensionKeybindings) ResolvedBindings() map[string][]string {
	return keybindingStrings(bindings.manager.ResolvedBindings())
}

func keybindingStrings(values tui.KeybindingsConfig) map[string][]string {
	result := make(map[string][]string, len(values))
	for name, keys := range values {
		result[name] = keyStrings(keys)
	}
	return result
}

func keyStrings(keys []tui.KeyID) []string {
	result := make([]string, len(keys))
	for index, key := range keys {
		result[index] = string(key)
	}
	return result
}

type extensionAutocompleteAdapter struct {
	provider extensions.AutocompleteProvider
}

func (adapter extensionAutocompleteAdapter) GetSuggestions(ctx context.Context, lines []string, cursorLine, cursorCol int, force bool) *tui.AutocompleteSuggestions {
	result, err := adapter.provider.GetSuggestions(ctx, extensions.AutocompleteRequest{Lines: lines, CursorLine: cursorLine, CursorCol: cursorCol, Signal: ctx, Force: force})
	if err != nil || result == nil {
		return nil
	}
	items := make([]tui.AutocompleteItem, len(result.Items))
	for index, item := range result.Items {
		items[index] = tui.AutocompleteItem{Value: item.Value, Label: item.Label, Description: item.Description}
	}
	return &tui.AutocompleteSuggestions{Prefix: result.Prefix, Items: items}
}
func (adapter extensionAutocompleteAdapter) ApplyCompletion(lines []string, cursorLine, cursorCol int, item tui.AutocompleteItem, prefix string) tui.CompletionResult {
	request := extensions.AutocompleteRequest{Lines: lines, CursorLine: cursorLine, CursorCol: cursorCol, Signal: context.Background()}
	newLines, line, col := adapter.provider.ApplyCompletion(request, extensions.AutocompleteItem{Value: item.Value, Label: item.Label, Description: item.Description}, prefix)
	return tui.CompletionResult{Lines: newLines, CursorLine: line, CursorCol: col}
}
func (adapter extensionAutocompleteAdapter) TriggerCharacters() []string {
	return adapter.provider.TriggerCharacters()
}
func (adapter extensionAutocompleteAdapter) ShouldTriggerFileCompletion(lines []string, cursorLine, cursorCol int) bool {
	return adapter.provider.ShouldTriggerFileCompletion(extensions.AutocompleteRequest{Lines: lines, CursorLine: cursorLine, CursorCol: cursorCol, Signal: context.Background()})
}

type tuiAutocompleteAdapter struct{ provider tui.AutocompleteProvider }

func (adapter tuiAutocompleteAdapter) TriggerCharacters() []string {
	if value, ok := adapter.provider.(tui.TriggerCharacterProvider); ok {
		return value.TriggerCharacters()
	}
	return nil
}
func (adapter tuiAutocompleteAdapter) GetSuggestions(ctx context.Context, request extensions.AutocompleteRequest) (*extensions.AutocompleteResult, error) {
	result := adapter.provider.GetSuggestions(ctx, request.Lines, request.CursorLine, request.CursorCol, request.Force)
	if result == nil {
		return nil, nil
	}
	items := make([]extensions.AutocompleteItem, len(result.Items))
	for index, item := range result.Items {
		items[index] = extensions.AutocompleteItem{Value: item.Value, Label: item.Label, Description: item.Description}
	}
	return &extensions.AutocompleteResult{Prefix: result.Prefix, Items: items}, nil
}
func (adapter tuiAutocompleteAdapter) ApplyCompletion(request extensions.AutocompleteRequest, item extensions.AutocompleteItem, prefix string) ([]string, int, int) {
	result := adapter.provider.ApplyCompletion(request.Lines, request.CursorLine, request.CursorCol, tui.AutocompleteItem{Value: item.Value, Label: item.Label, Description: item.Description}, prefix)
	return result.Lines, result.CursorLine, result.CursorCol
}
func (adapter tuiAutocompleteAdapter) ShouldTriggerFileCompletion(request extensions.AutocompleteRequest) bool {
	if value, ok := adapter.provider.(tui.FileCompletionGate); ok {
		return value.ShouldTriggerFileCompletion(request.Lines, request.CursorLine, request.CursorCol)
	}
	return false
}

// ─── Tools ───────────────────────────────────────────────

func (ui *InteractiveUI) GetToolsExpanded() bool {
	return ui.mode.currentToolsExpanded()
}

func (ui *InteractiveUI) SetToolsExpanded(expanded bool) {
	ui.mode.setToolsExpanded(expanded)
}

func setExpandedComponent(component tui.Component, expanded bool) {
	if expandable, ok := component.(interface{ SetExpanded(bool) }); ok {
		expandable.SetExpanded(expanded)
	}
}

// Verify interface compliance.
var _ extensions.UI = (*InteractiveUI)(nil)

// ─── Helpers ─────────────────────────────────────────────

func newStyledText(color, text string) *styledTextComponent {
	return &styledTextComponent{color: color, text: text}
}

type styledTextComponent struct {
	color string
	text  string
}

func (c *styledTextComponent) Invalidate() {}
func (c *styledTextComponent) Render(width int) []string {
	return tui.WrapTextWithANSI(theme.FG(c.color, c.text), width)
}

func selectListTheme() tui.SelectListTheme {
	return tui.SelectListTheme{
		SelectedPrefix: func(s string) string { return theme.FG("accent", s) },
		SelectedText:   func(s string) string { return theme.FG("accent", s) },
		Description:    func(s string) string { return theme.FG("muted", s) },
		ScrollInfo:     func(s string) string { return theme.FG("muted", s) },
		NoMatch:        func(s string) string { return theme.FG("muted", s) },
	}
}
