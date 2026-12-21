import OrbKit
import SwiftUI

/// A conversation: the header (title, device diamond, device and folder; elapsed and cost in Light
/// numerals, then the menu), the log as one centred reading column, and the dock floating over the
/// bottom of the log: the running pill while the agent works, then the composer. The user's
/// messages are right-aligned bubbles; an agent turn puts its prose, code and tables first, with
/// each group of steps folded into one quiet work line in place that opens into the step list.
/// Keeps every feature of the old screen:
/// editing and branching messages, subagent exchanges, plugin slots, pictures and the gallery,
/// earlier messages, the peer-acting banner, the pull to the roster, and the tabletop split (the
/// log, Overview or Usage above the hinge; the window strip, running pill and composer below it).
/// Lays its content out in a share of the width it is offered, at most `cap`, against its leading
/// or trailing edge: a bubble's measure follows the column it sits in.
private struct Share: Layout {
    let fraction: CGFloat
    var cap: CGFloat = .infinity
    var trailing = false

    private func inner(_ width: CGFloat) -> CGFloat { min(cap, width * fraction) }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        guard let width = proposal.width, width.isFinite else {
            return child.sizeThatFits(ProposedViewSize(width: cap.isFinite ? cap : nil, height: proposal.height))
        }
        let size = child.sizeThatFits(ProposedViewSize(width: inner(width), height: proposal.height))
        return CGSize(width: width, height: size.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let child = subviews.first else { return }
        let offer = ProposedViewSize(width: inner(bounds.width), height: bounds.height)
        let width = child.sizeThatFits(offer).width
        child.place(at: CGPoint(x: trailing ? bounds.maxX - width : bounds.minX, y: bounds.minY), anchor: .topLeading, proposal: offer)
    }
}

struct Conversation: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let t: Tab

    @State private var follow = true
    @State private var userScrolling = false
    @State private var scrollToBottomTick = 0
    @State private var awayFromBottom = false
    /// A row to bring under the header (your last message, or the start of a new one).
    @State private var scrollTarget: String? = nil
    /// Your latest message has scrolled above the log's top edge.
    @State private var mineAbove = false
    /// Where the last turn starts, from the top of what shows; and how tall that is.
    @State private var lastTurnTop: CGFloat = 0
    @State private var viewport: CGFloat = 0
    /// The start of a message that finished out of sight, for the `↓ New message` chip.
    @State private var newMessage: String? = nil
    /// The floating dock's real height, so the log's end never hides under it.
    @State private var dockHeight: CGFloat = 0
    /// Earlier messages were asked for and have not arrived yet.
    @State private var loadingEarlier = false
    @State private var dismissedActing = false
    @State private var pullState = BottomPullOverviewState(deadzone: 20, commit: 72)
    @State private var dragging = false
    @State private var pullHintAlpha: CGFloat = 0
    @State private var pullArmed = false
    @State private var deleting = false

    private var peer: String { t.peer.isEmpty ? orb.state.here : t.peer }
    private var phone: Bool { duo.mode.isCompact }

    var body: some View {
        let feed = orb.feed(t.id)
        Group {
            if case .tabletopSplit(let topH, let gap) = duo.mode {
                tabletopBody(topHeight: topH, hingeGap: gap, feed: feed)
            } else {
                standardBody(feed: feed)
            }
        }
        .background(Ink.panel)
        .onChange(of: t.acting) { _, acting in if !acting { dismissedActing = false } }
        .confirmationDialog("Delete \(t.displayName)?", isPresented: $deleting) {
            Button("Delete forever", role: .destructive) {
                if let key = entry?.key { orb.send("delete", ["key": key]) }
                nav.showHome()
            }
            Button("Keep it", role: .cancel) {}
        } message: {
            Text("This conversation cannot be recovered.")
        }
    }

    private func standardBody(feed: Feed) -> some View {
        VStack(spacing: 0) {
            header
            actingBanner
            transcript(feed: feed, docked: true)
        }
    }

    private func tabletopBody(topHeight: CGFloat, hingeGap: CGFloat, feed: Feed) -> some View {
        VStack(spacing: 0) {
            // Upper angled display reads: header and the log, or the Overview roster, or Usage.
            VStack(spacing: 0) {
                if nav.usage {
                    UsageView()
                } else if nav.overview {
                    OverviewView()
                } else {
                    header
                    actingBanner
                    transcript(feed: feed, docked: false)
                }
            }
            .frame(height: max(120, topHeight))

            // Physical crease clearance
            Color.clear.frame(height: hingeGap)

            // Lower flat deck: window switcher, then the dock.
            VStack(spacing: 0) {
                TabletopWindowStrip()
                Spacer(minLength: 0)
                dock(feed: feed)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Ink.panel)
        }
    }

    @ViewBuilder private var actingBanner: some View {
        if t.acting && !dismissedActing {
            PatternBlue(stop: { orb.send("abort", ["tab": t.id]) }, dismiss: { dismissedActing = true })
                .frame(maxWidth: Metric.column)
                .padding(.horizontal, duo.stageHPad)
                .padding(.bottom, 6)
        }
    }

    // MARK: Header

    private var entry: Entry? { orb.entry(tab: t.id) }

    private var whereName: String {
        if let e = entry, !e.where.isEmpty { return e.where }
        return t.remote ? t.where : device
    }

    private var folder: String {
        if let e = entry, !e.folder.isEmpty { return e.folder }
        return base(t.cwd)
    }

    private var hueColor: Color { Ink.hue(entry?.hue ?? orb.hueIndex(t.peer)) }

    /// When the running turn began, from the tab or its Home row; 0 when unknown.
    private var since: Int64 {
        if t.since > 0 { return t.since }
        return entry?.since ?? 0
    }

    private var stateWord: String {
        if !t.online { return "offline" }
        if t.asleep { return "asleep" }
        return ""
    }

    private var header: some View {
        Group {
            if phone || duo.isNarrowStage {
                phoneHeader
            } else {
                wideHeader
            }
        }
        .background(Ink.panel.ignoresSafeArea(edges: .top))
        .zIndex(2)
    }

    @ViewBuilder private var showSidebar: some View {
        if duo.mode.showsSidebar && nav.sidebarCollapsed {
            Button {
                nav.sidebarCollapsed = false
            } label: {
                SidebarIcon(active: false, color: Ink.meta, size: 16)
                    .frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .accessibilityLabel("Show sidebar")
        }
    }

    private var wideHeader: some View {
        HStack(spacing: 12) {
            showSidebar
            Text(t.displayName)
                .font(.sans(15, .semibold))
                .foregroundStyle(Ink.fg)
                .lineLimit(1)
                .layoutPriority(1)
            HStack(spacing: 7) {
                Diamond(color: hueColor, size: 8)
                Text(dotted(whereName, folder, stateWord))
                    .font(.sans(13))
                    .foregroundStyle(Ink.meta)
                    .lineLimit(1)
                starterLink(size: 13)
            }
            Spacer(minLength: 12)
            HStack(spacing: 18) {
                if t.busy && since > 0 {
                    TimelineView(.periodic(from: .now, by: 1)) { tl in
                        measure(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - since), caption: "elapsed")
                    }
                }
                if t.cost >= 0.005 {
                    measure(dollars(t.cost), caption: "cost")
                }
            }
            conversationMenu
        }
        .frame(height: 52)
        .padding(.leading, 28)
        .padding(.trailing, max(16, duo.topTrailingOcclusionInset + 8))
        .padding(.top, duo.isUnfoldedDuo ? 18 : (duo.safeAreaInsets.top > 20 ? 0 : 6))
    }

    /// Phones, and panes too narrow for the wide header (book's trailing page, the inner screen's pane
    /// beside the sidebar): the title over the device line. Beside the list there is no Home to go
    /// back to, and the menu is the conversation menu.
    private var phoneHeader: some View {
        HStack(spacing: 6) {
            if phone {
                Button {
                    nav.showHome()
                } label: {
                    ChevronIcon(dir: .left, color: Ink.fg, size: 18)
                        .frame(width: 40, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Home")
            } else {
                showSidebar
            }
            VStack(alignment: .leading, spacing: 2) {
                Text(t.displayName)
                    .font(.sans(14.5, .semibold))
                    .foregroundStyle(Ink.fg)
                    .lineLimit(1)
                HStack(spacing: 6) {
                    Diamond(color: hueColor, size: 8)
                    Text(dotted(whereName, folder, stateWord))
                        .font(.sans(12))
                        .foregroundStyle(Ink.meta)
                        .lineLimit(1)
                    starterLink(size: 12)
                }
            }
            Spacer(minLength: 8)
            if t.busy && since > 0 {
                TimelineView(.periodic(from: .now, by: 1)) { tl in
                    Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - since))
                        .font(.numerals(15))
                        .foregroundStyle(Ink.mute)
                        .fixedSize()
                }
            } else if t.cost >= 0.005 {
                Text(dollars(t.cost))
                    .font(.numerals(15))
                    .foregroundStyle(Ink.mute)
                    .fixedSize()
            }
            conversationMenu
        }
        .padding(.leading, phone ? max(6, duo.topLeadingOcclusionInset) : max(duo.stageHPad, duo.topLeadingOcclusionInset + 8))
        .padding(.trailing, max(phone ? 8 : 12, duo.topTrailingOcclusionInset))
        .padding(.top, duo.isUnfoldedDuo ? 18 : (phone || duo.safeAreaInsets.top > 20 ? 0 : 6))
        .padding(.bottom, 4)
        .frame(minHeight: 52)
    }

    /// `↳ Better-orb` after the device line when another agent started this conversation; it opens
    /// the starter.
    @ViewBuilder private func starterLink(size: CGFloat) -> some View {
        if let from = entry?.from {
            Button { nav.openKey(from.key, orb: orb) } label: {
                (Text(verbatim: "↳ ").foregroundStyle(Ink.faint) + Text(verbatim: orb.starter(from)).foregroundStyle(Ink.meta))
                    .font(.sans(size))
                    .lineLimit(1)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .disabled(from.key.isEmpty)
            .accessibilityLabel("Started by \(orb.starter(from))")
        }
    }

    private func measure(_ value: String, caption: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 5) {
            Text(value).font(.numerals(15)).foregroundStyle(Ink.mute).fixedSize()
            Text(caption).font(.sans(12.5)).foregroundStyle(Ink.meta).fixedSize()
        }
    }

    private var conversationMenu: some View {
        Menu {
            Section {
                Button("Rename…") {
                    nav.renaming = RenamePrompt(title: t.title) { newName in
                        orb.send("rename", ["tab": t.id, "name": newName])
                    }
                }
                Button("Files") { nav.openRoute(.files(peer: peer, path: t.cwd)) }
                Button("Terminal") { nav.openRoute(.terminal(peer: peer, cwd: t.cwd, label: whereName)) }
                Button("Model and reasoning") {
                    if !t.models.isEmpty { nav.openModel(t, from: .composer) } else { nav.openSetting(.providers(peer: peer)) }
                }
            }
            if let e = entry {
                Section {
                    Button("Archive") {
                        Task { _ = try? await orb.ask("archive", ["key": e.key, "archived": true]) }
                        nav.showHome()
                    }
                    if e.deletable {
                        Button("Delete forever…", role: .destructive) { deleting = true }
                    }
                }
            }
            Section {
                Button("Overview") { nav.showOverview() }
                Button("Usage") { nav.showUsage() }
                Button("Settings…") { nav.settings = [] }
                if duo.mode.showsSidebar {
                    Button(nav.sidebarCollapsed ? "Show sidebar" : "Hide sidebar") { nav.sidebarCollapsed.toggle() }
                }
            }
        } label: {
            MoreIcon(color: Ink.meta, size: phone ? 17 : 16)
                .frame(width: phone ? 40 : 32, height: phone ? 44 : 32)
                .contentShape(Rectangle())
        }
        .accessibilityLabel("Conversation menu")
    }

    // MARK: Dock

    /// Full dock for tabletop's lower deck: floating controls stacked directly over the composer.
    private func dock(feed: Feed) -> some View {
        VStack(spacing: 10) {
            floatingControls(feed: feed)
            promptBox(feed: feed)
        }
        .frame(maxWidth: Metric.column)
        .padding(.horizontal, phone ? 10 : duo.stageHPad)
        .padding(.top, 10)
        .padding(.bottom, dockBottom)
        .frame(maxWidth: .infinity)
    }

    /// Only the input field reserves bottom inset so the scroll zone reaches right down to its top edge.
    private func composerBar(feed: Feed) -> some View {
        promptBox(feed: feed)
            .frame(maxWidth: Metric.column)
            .padding(.horizontal, phone ? 10 : duo.stageHPad)
            .padding(.top, 6)
            .padding(.bottom, dockBottom)
            .frame(maxWidth: .infinity)
            .background(Ink.panel.ignoresSafeArea(edges: .bottom))
    }

    /// Jump-to-end arrow, live running pill and notices float lightly over the bottom of the scroll zone.
    private func floatingControls(feed: Feed) -> some View {
        let kind = orb.kind(t)
        let running = (t.busy || t.waiting) && t.ask == nil && kind != .asking
        return VStack(spacing: 8) {
            if awayFromBottom {
                HStack {
                    Spacer()
                    Button {
                        selectionHaptic()
                        follow = true
                        scrollToBottomTick += 1
                    } label: {
                        ArrowIcon(dir: .down, color: Ink.fg, size: 14)
                            .frame(width: 34, height: 34)
                            .glassSurface(in: RoundedRectangle(cornerRadius: Metric.row))
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel("Jump to the end")
                }
            }
            // Persistent notices only; transient loading states never move the log.
            if !t.status.isEmpty && !t.status.hasPrefix("opening") && !t.status.hasPrefix("checking") && !t.status.hasPrefix("catching") {
                Text(t.status)
                    .font(.sans(12.5))
                    .foregroundStyle(Ink.meta)
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            ForEach(t.slots, id: \.key) { slot in
                Folded(text: slot.lines.joined(separator: "\n"), color: slot.alarm ? Ink.failInk : Ink.meta)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let ask = t.ask, nav.deferred.contains(ask.id) {
                DeferredQuestion(
                    ask: ask,
                    reopen: { _ = nav.deferred.remove(ask.id) },
                    dismiss: {
                        _ = nav.deferred.remove(ask.id)
                        orb.send("answer", ["tab": t.id, "value": NSNull()])
                    }
                )
            }
            if running {
                let step = currentStep(feed: feed)
                RunningPill(tab: t, step: step.text, more: step.more, since: since) {
                    orb.send("abort", ["tab": t.id])
                }
                .shadow(color: .black.opacity(0.05), radius: 3, y: 1)
                .transition(pillTransition)
            } else if let key = newMessage {
                NewMessageChip(remote: t.remote, hue: entry?.hue ?? orb.hueIndex(t.peer)) {
                    newMessage = nil
                    scrollTarget = key
                }
                .transition(pillTransition)
            }
            if !t.queued.isEmpty {
                QueuedRows(queued: t.queued)
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { dockHeight = $0 }
    }

    private func promptBox(feed: Feed) -> some View {
        PromptBox(tab: t, compact: duo.mode == .compactLandscape) { text in
            follow = true
            newMessage = nil
            let feed = orb.feed(t.id)
            if !text.hasPrefix("/") && !text.hasPrefix("!") {
                feed.markPendingSend(text)
            }
            scrollToBottomTick += 1
            Task {
                do {
                    let out = try await orb.ask("send", ["tab": t.id, "text": text], as: Outcome.self)
                    feed.acceptPendingSend(text)
                    nav.apply(out, orb: orb)
                } catch {
                    feed.clearPendingSend(matching: text)
                    if nav.drafts[t.id, default: ""].trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        nav.drafts[t.id] = text
                    }
                }
            }
        }
    }

    /// The running pill rises 6px and fades in over 160 ms, and fades out over 120 ms.
    private var pillTransition: AnyTransition {
        if still { return .identity }
        return .asymmetric(
            insertion: AnyTransition.opacity.combined(with: AnyTransition.offset(x: 0, y: 6)).animation(Motion.out(0.16)),
            removal: AnyTransition.opacity.animation(Motion.out(0.12))
        )
    }

    private var dockBottom: CGFloat {
        if duo.isUnfoldedDuo { return 22 }
        if duo.mode.showsSidebar || duo.hasTrailingHardwareRail { return 16 }
        if duo.keyboardVisible { return 8 }
        return max(12, duo.safeAreaInsets.bottom)
    }

    /// The running step: the live group's `now`, else the Home row's detail, else a live process.
    /// What happens now, in the present, from the view's processes: the newest tool running
    /// (`running go test ./...`) with how many others run beside it, `writing` while the answer
    /// streams, `thinking` before any tool.
    private func currentStep(feed: Feed) -> (text: String, more: Int) {
        let tools = t.processes.filter { $0.kind == "tool" && ($0.state == "running" || $0.state.isEmpty) }
        if let newest = tools.max(by: { $0.started < $1.started }) {
            return (newest.target.isEmpty ? newest.verb : "\(newest.verb) \(newest.target)", tools.count - 1)
        }
        if t.streaming { return ("writing", 0) }
        if let r = feed.rows.last(where: { $0.kind == "run" && $0.live }), !r.now.isEmpty { return (r.now, 0) }
        return ("thinking", 0)
    }

    // MARK: Log

    private struct ScrollSnapshot: Equatable {
        let nearBottom: Bool
        /// Far enough up that the way back down is worth a button.
        let away: Bool
        let overscroll: CGFloat
    }

    private func transcript(feed: Feed, docked: Bool) -> some View {
        let rows = feed.rows
        let grouped = groupTurns(rows)
        let mine = grouped.last { $0.count == 1 && $0[0].kind == "you" }?.first
        // A message waiting behind the run shows over the composer (`queued`), not as a bubble too.
        let pending = feed.pendingSend.flatMap { p in
            t.queued.contains { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == p.trimmingCharacters(in: .whitespacesAndNewlines) } ? nil : p
        }
        let lastRowLive = rows.last?.live == true

        return ScrollViewReader { proxy in
            followAnswers(grouped: grouped, mine: mine, proxy: proxy, ScrollView {
                // Eager VStack (bounded by Go's tail=80 window, with Equatable TurnView + cached
                // Prose.Coordinator) so the content size is exact from the first frame and jumping
                // to the bottom never lands in an unmeasured void.
                VStack(alignment: .leading, spacing: 18) {
                    if t.earlier {
                        Button {
                            loadingEarlier = true
                            orb.send("earlier", ["tab": t.id])
                        } label: {
                            HStack(spacing: 8) {
                                if loadingEarlier {
                                    TelemetryLoader(color: Ink.meta, width: 14, height: 10)
                                }
                                Text(loadingEarlier ? "Loading earlier messages" : "Earlier messages")
                                    .font(.sans(13, .medium))
                                    .foregroundStyle(Ink.meta)
                            }
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 10)
                        }
                        .buttonStyle(.press)
                        .disabled(loadingEarlier)
                    }
                    ForEach(Array(grouped.enumerated()), id: \.element.first!.k) { idx, run in
                        TurnView(
                            rows: run,
                            first: idx == 0,
                            tabID: t.id,
                            tabPeer: t.peer,
                            tabCWD: t.cwd
                        )
                        .equatable()
                        .id(run.first!.k)
                        .onGeometryChange(for: CGFloat.self) { g in
                            run.first?.k == mine?.k || idx == grouped.count - 1 ? g.frame(in: .scrollView).minY : 0
                        } action: { top in
                            if idx == grouped.count - 1 { lastTurnTop = top }
                        }
                        .onGeometryChange(for: Bool.self) { g in
                            run.first?.k == mine?.k && g.frame(in: .scrollView).maxY < 0
                        } action: { above in
                            if run.first?.k == mine?.k { mineAbove = above }
                        }
                    }
                    // Optimistic bubble while a remote or asleep session wakes, so the message is
                    // visible at once.
                    if let pending, !pending.isEmpty {
                        VStack(alignment: .trailing, spacing: 6) {
                            Text(pending)
                                .font(.sans(duo.bodySize))
                                .lineSpacing(4)
                                .padding(.horizontal, 15)
                                .padding(.vertical, 10)
                                .background(Ink.sunk, in: RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
                            Text(t.status.isEmpty ? "Sending…" : t.status)
                                .font(.sans(12.5))
                                .foregroundStyle(Ink.meta)
                        }
                        .layout(Share(fraction: phone ? 0.86 : 0.72, trailing: true))
                        .id("__pending__")
                    }
                    if t.busy && !lastRowLive && !grouped.isEmpty && feed.pendingSend == nil {
                        WorkingCue(text: t.status.isEmpty ? "Working…" : t.status)
                    }

                    // The log ends above the dock, whatever it holds (pill, processes, queued).
                    Color.clear
                        .frame(height: docked ? Swift.max(6, dockHeight + 6) : 6)
                        .id("__bottom__")
                }
                .frame(maxWidth: Metric.column, alignment: .leading)
                .padding(.horizontal, duo.stageHPad)
                .padding(.top, 28)
                .padding(.bottom, 8)
                .frame(maxWidth: .infinity)
            }
            .defaultScrollAnchor(Orb.demoScene == .table ? .top : .bottom, for: .initialOffset)
            // While earlier messages load, growth above keeps what is on screen where it is: the
            // scroll holds its distance from the bottom instead of its offset from the top.
            .defaultScrollAnchor(loadingEarlier ? .bottom : .top, for: .sizeChanges)
            .scrollBounceBehavior(.always)
            .scrollDismissesKeyboard(.interactively)
            .mask {
                VStack(spacing: 0) {
                    LinearGradient(
                        stops: [
                            .init(color: .clear, location: 0),
                            .init(color: .clear, location: 0.16),
                            .init(color: .black, location: 1),
                        ],
                        startPoint: .top,
                        endPoint: .bottom
                    )
                    .frame(height: 48)
                    Color.black
                }
            }
            .overlay(alignment: .bottom) {
                if docked {
                    // Close over the field: the composer's own top padding is the gap.
                    floatingControls(feed: feed)
                        .frame(maxWidth: Metric.column)
                        .padding(.horizontal, phone ? 10 : duo.stageHPad)
                }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if docked { composerBar(feed: feed) }
            }
            .overlay {
                if grouped.isEmpty && feed.pendingSend == nil {
                    VStack(spacing: 10) {
                        if t.busy {
                            WorkingCue(text: t.status.isEmpty ? "Working…" : t.status)
                        } else if !t.loaded {
                            TelemetryLoader(color: Ink.mute, width: 16, height: 12)
                        } else {
                            Caps(namedTitle(t.emptyLabel), color: Ink.faint)
                        }
                    }
                    .allowsHitTesting(false)
                }
            }
            .overlay(alignment: .bottom) {
                if pullHintAlpha > 0.02 {
                    Text(pullArmed ? "Release for the overview" : "Pull for the overview")
                        .font(.sans(12.5, pullArmed ? .medium : .regular))
                        .foregroundStyle(pullArmed ? Ink.fg : Ink.meta)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        .glassSurface(in: RoundedRectangle(cornerRadius: Metric.row))
                        .padding(.bottom, 10)
                        .opacity(pullHintAlpha)
                        .allowsHitTesting(false)
                }
            }
            .onAppear {
                follow = true
                userScrolling = false
                snapToBottom(proxy)
            }
            .onChange(of: nav.tab) { _, active in
                if active == t.id {
                    follow = true
                    userScrolling = false
                    snapToBottom(proxy)
                }
            }
            .onChange(of: grouped.isEmpty) { wasEmpty, isEmpty in
                if wasEmpty && !isEmpty && follow && !userScrolling {
                    snapToBottom(proxy)
                }
            }
            .onChange(of: feed.revision) { _, _ in
                // Only auto-follow actual row changes, never while the user is actively dragging
                // or decelerating, and never on mere busy/loading status flickers.
                if follow && !userScrolling && nav.tab == t.id {
                    proxy.scrollTo("__bottom__", anchor: .bottom)
                }
            }
            .onChange(of: scrollToBottomTick) { _, _ in
                userScrolling = false
                // Sending is instant: the new message appears without a slide.
                proxy.scrollTo("__bottom__", anchor: .bottom)
            }
            .onChange(of: duo.keyboardVisible) { _, open in
                if open {
                    _ = pullState.finish()
                    dragging = false
                    pullHintAlpha = 0
                    pullArmed = false
                    if follow && !userScrolling {
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) {
                            if follow && !userScrolling { proxy.scrollTo("__bottom__", anchor: .bottom) }
                        }
                    }
                }
            }
            .onChange(of: grouped.first?.first?.k) { _, _ in
                // The earlier rows are in; release the bottom anchor once they are laid out.
                if loadingEarlier {
                    DispatchQueue.main.async { loadingEarlier = false }
                }
            }
            .task(id: loadingEarlier) {
                // A request that never answers does not leave the button spinning.
                guard loadingEarlier else { return }
                do { try await Task.sleep(for: .seconds(10)) } catch { return }
                loadingEarlier = false
            }
            .onScrollGeometryChange(for: ScrollSnapshot.self) { g in
                // How much content lies below what shows: read off the visible rectangle, so the
                // composer's inset is never counted twice and the very bottom reads as the bottom.
                let distFromBottom = g.contentSize.height - g.visibleRect.maxY
                let nearBottom = distFromBottom <= 36
                // The pull to Overview keeps its own measure, as tuned.
                let maxY = max(g.contentSize.height - g.containerSize.height + g.contentInsets.bottom, -g.contentInsets.top)
                let overscroll = max(0, g.contentOffset.y - maxY)
                return ScrollSnapshot(nearBottom: nearBottom, away: !nearBottom && distFromBottom > 80, overscroll: overscroll)
            } action: { _, snap in
                if awayFromBottom != snap.away { awayFromBottom = snap.away }
                // Back at the bottom by any way (a scroll, a keyboard, content shrinking): follow again.
                if snap.nearBottom && !follow && !dragging && !userScrolling { follow = true }
                // Disarm follow the moment a drag moves away from the bottom, so incoming stream
                // chunks never yank the viewport back down mid-drag.
                if dragging && !snap.nearBottom && follow {
                    follow = false
                }
                let pullEnabled = dragging && duo.mode.isCompact && !duo.keyboardVisible && !nav.overview && !orb.state.tabs.isEmpty
                guard pullEnabled || pullHintAlpha > 0 || pullArmed else { return }
                let crossed = pullState.update(overscroll: snap.overscroll, enabled: pullEnabled)
                if crossed { selectionHaptic() }
                let nextAlpha = pullState.dampedProgress
                if abs(pullHintAlpha - nextAlpha) > 0.02 { pullHintAlpha = nextAlpha }
                if pullArmed != pullState.armed { pullArmed = pullState.armed }
            }
            .onScrollPhaseChange { oldPhase, phase, context in
                let g = context.geometry
                let atBottom = g.contentSize.height - g.visibleRect.maxY <= 48
                switch phase {
                case .interacting:
                    userScrolling = true
                    if oldPhase != .interacting {
                        dragging = true
                        pullState.beginInteraction(atBottom: atBottom)
                    }
                    if !atBottom { follow = false }
                case .decelerating:
                    userScrolling = true
                    if dragging {
                        dragging = false
                        finishBottomPull()
                    }
                case .idle:
                    userScrolling = false
                    if dragging {
                        dragging = false
                        finishBottomPull()
                    }
                    follow = atBottom
                default:
                    break
                }
            })
        }
    }

    /// Leads back to what scrolled out of sight: your last message (a band under the header) and the
    /// start of an answer that finished below or above what shows (the `↓ New message` chip).
    private func followAnswers(grouped: [[Row]], mine: Row?, proxy: ScrollViewProxy, _ log: some View) -> some View {
        log
            .onChange(of: scrollTarget) { _, key in
                guard let key else { return }
                withAnimation(still ? nil : Motion.out(0.24)) { proxy.scrollTo(key, anchor: .top) }
                scrollTarget = nil
            }
            .onScrollGeometryChange(for: CGFloat.self) { $0.containerSize.height } action: { _, h in viewport = h }
            // Your last message, while it is above the top: a band under the header leads back to it.
            .overlay(alignment: .top) {
                if mineAbove, let mine {
                    YourLastMessage(text: mine.text) { scrollTarget = mine.k }
                        .transition(.opacity.animation(still ? nil : Motion.out(0.12)))
                }
            }
            .animation(still ? nil : Motion.out(0.12), value: mineAbove)
            // A run that finishes out of sight leaves the chip to its new message's start.
            .onChange(of: t.busy && !t.waiting) { was, now in
                guard was, !now, let last = grouped.last, !(last.count == 1 && last[0].kind == "you") else { return }
                if lastTurnTop < 0 || lastTurnTop > viewport - dockHeight { newMessage = last.first?.k }
            }
            .onChange(of: lastTurnTop) { _, top in
                if newMessage != nil && top >= 0 && top <= viewport - dockHeight { newMessage = nil }
            }
    }

    private func finishBottomPull() {
        let shouldOpenGrid = pullState.finish()
        pullArmed = false
        pullHintAlpha = 0
        if shouldOpenGrid && duo.mode.isCompact && !duo.keyboardVisible && !orb.state.tabs.isEmpty {
            haptic(.medium)
            nav.showOverview()
        }
    }

    private func snapToBottom(_ proxy: ScrollViewProxy) {
        guard !userScrolling, Orb.demoScene != .table else { return }
        proxy.scrollTo("__bottom__", anchor: .bottom)
        DispatchQueue.main.async {
            if follow && !userScrolling { proxy.scrollTo("__bottom__", anchor: .bottom) }
        }
    }

    private func groupTurns(_ rows: [Row]) -> [[Row]] {
        var out: [[Row]] = [], run: [Row] = []
        for r in rows {
            if r.kind == "you" {
                if !run.isEmpty { out.append(run) }
                out.append([r])
                run = []
            } else {
                run.append(r)
            }
        }
        if !run.isEmpty { out.append(run) }
        return out
    }
}

/// The running pill, centred above the composer and 6 above it, 30 tall: 作業中, what happens now
/// in a fixed slot (a new step flies in from below), `+N` when more tools run at once, the live
/// trace, the running time in amber Light numerals and `esc` to stop. Waiting (the run answered,
/// its turn held open on background work) it says 待機 and `waiting on` the newest background task,
/// its time in `meta`. Everything else that runs (subagents, jobs, peers) is listed over it by
/// itself; parallel tools fold behind `+N` until the pill is tapped.
private struct RunningPill: View {
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let tab: Tab
    let step: String
    let more: Int
    let since: Int64
    let stop: () -> Void
    @State private var open = false
    @State private var all = false

    private var background: [LiveProc] {
        tab.processes.filter { $0.kind != "tool" }
    }

    var body: some View {
        let phone = duo.mode.isCompact || duo.isNarrowStage
        let waitingOn = tab.waiting
            ? background.filter { ["running", "waiting", "queued", ""].contains($0.state) }.max { $0.started < $1.started }
            : nil
        let waitingMore = tab.waiting ? Swift.max(0, background.filter { ["running", "waiting", "queued", ""].contains($0.state) }.count - 1) : 0
        let listed = open ? tab.processes : background
        let shown = all ? listed : Array(listed.prefix(4))
        let text = waitingOn.map { "waiting on " + ($0.target.isEmpty ? $0.verb : $0.target) } ?? (tab.waiting ? "waiting" : step)
        let extra = tab.waiting ? waitingMore : more
        VStack(spacing: 4) {
            ForEach(shown) { ProcessRow(process: $0) }
            if listed.count > shown.count {
                Button { all = true } label: {
                    Text("+\(listed.count - shown.count) more").font(.mono(12)).foregroundStyle(Ink.faint)
                        .frame(minHeight: 28).contentShape(Rectangle())
                }
                .buttonStyle(.press)
            }
            HStack(spacing: phone ? 8 : 11) {
                Button {
                    withAnimation(still ? nil : Motion.out(0.16)) { open.toggle() }
                } label: {
                    HStack(spacing: phone ? 8 : 11) {
                        Stamp(kind: tab.waiting ? .idle : .working)
                        // A fixed slot: the pill keeps its width, and each new step rises into it
                        // from below as the last one leaves through the top, clipped by the pill.
                        HStack(spacing: 6) {
                            ZStack(alignment: .leading) {
                                Text(text)
                                    .font(.mono(12.5))
                                    .foregroundStyle(Ink.mute)
                                    .lineLimit(1)
                                    .truncationMode(.tail)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .id(text)
                                    .transition(still ? .identity : .asymmetric(
                                        insertion: .move(edge: .bottom).combined(with: .opacity),
                                        removal: .move(edge: .top).combined(with: .opacity)
                                    ))
                            }
                            .clipped()
                            .animation(still ? nil : Motion.out(0.16), value: text)
                            if extra > 0 {
                                Text("+\(extra)").font(.mono(12.5)).foregroundStyle(Ink.faint).fixedSize()
                            }
                        }
                        .frame(width: phone ? 150 : 260, height: 20, alignment: .leading)
                        if tab.trace != nil && !tab.waiting {
                            TraceLine(trace: tab.trace, tone: .working, width: phone ? 56 : 120, height: 18)
                        }
                        let start = waitingOn?.started ?? since
                        if start > 0 {
                            TimelineView(.periodic(from: .now, by: 1)) { tl in
                                Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - start))
                                    .font(.numerals(13.5))
                                    .foregroundStyle(tab.waiting ? Ink.meta : Ink.amber)
                                    .fixedSize()
                            }
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel(tab.waiting ? "Waiting, \(text)" : "Working, \(text)")
                .accessibilityHint(tab.processes.isEmpty ? "" : "Shows what runs")
                Button(action: stop) {
                    KeyCap(glyph: "esc", fill: Ink.sunk)
                        .frame(minWidth: 28, minHeight: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Stop")
            }
            .padding(.horizontal, 7)
            .frame(height: 30)
            .floating(Metric.row)
        }
        .frame(maxWidth: .infinity)
        .animation(still ? nil : Motion.out(0.12), value: listed.map(\.id))
    }
}

/// One process over the pill: its state stamp, the verb in `faint`, what it works on in Term Curly,
/// its latest progress after a ` · ` when there is room, and its time from `started` at the right.
private struct ProcessRow: View {
    let process: LiveProc

    private var stamp: StampKind {
        switch process.state {
        case "queued", "waiting": return .idle
        case "completed": return .done
        case "failed": return .failed
        default: return .working
        }
    }

    var body: some View {
        HStack(spacing: 8) {
            Stamp(kind: stamp, height: 18)
            Text(process.verb.isEmpty ? process.kind : process.verb)
                .font(.sans(12.5)).foregroundStyle(Ink.faint).lineLimit(1).fixedSize()
            Text(process.target).font(.mono(12.5)).foregroundStyle(Ink.fg).lineLimit(1).truncationMode(.middle)
                .layoutPriority(1)
            if !process.detail.isEmpty {
                Text("· " + process.detail).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
            }
            Spacer(minLength: 6)
            if process.started > 0 {
                TimelineView(.periodic(from: .now, by: 1)) { tl in
                    Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - process.started))
                        .font(.numerals(13)).foregroundStyle(Ink.meta).fixedSize()
                }
            }
        }
        .padding(.horizontal, 10)
        .frame(maxWidth: 560, minHeight: 32)
        .floating(6)
        .transition(.opacity)
    }
}

/// Messages waiting behind the run, over the composer: `queued` or `steering` in Term Curly, then
/// the message's first line; three at most, then `+N queued`. Each leaves as it lands in the log.
private struct QueuedRows: View {
    let queued: [Queued]

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(queued.prefix(3).enumerated()), id: \.offset) { _, q in
                HStack(spacing: 8) {
                    Text(q.steer ? "steering" : "queued").font(.mono(12)).foregroundStyle(Ink.faint).fixedSize()
                    Text(q.text.split(separator: "\n").first.map(String.init) ?? q.text)
                        .font(.sans(13)).foregroundStyle(Ink.fg).lineLimit(1)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 10)
                .frame(minHeight: 30)
                .floating(6)
            }
            if queued.count > 3 {
                Text("+\(queued.count - 3) queued").font(.mono(12)).foregroundStyle(Ink.faint).padding(.leading, 10)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// `↓ New message`, in the pill's place when a run finished while its message's start was out of
/// sight; it brings that start under the header.
private struct NewMessageChip: View {
    let remote: Bool
    let hue: Int
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 7) {
                if remote { WherePip(hue: hue, size: 7) }
                Text("↓ New message").font(.sans(13)).foregroundStyle(Ink.fg)
            }
            .padding(.horizontal, 14)
            .frame(height: 30)
            .background(Ink.float, in: Capsule())
            .shadow(color: .black.opacity(0.05), radius: 3, y: 1)
            .contentShape(Capsule())
        }
        .buttonStyle(.press)
        .frame(maxWidth: .infinity)
    }
}

/// Under the header while your latest message is above the top: `↑` and its first line; a tap brings
/// it back under the header.
private struct YourLastMessage: View {
    let text: String
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            HStack(spacing: 8) {
                Text("↑").font(.mono(12.5)).foregroundStyle(Ink.meta)
                Text(text.split(separator: "\n").first.map(String.init) ?? text)
                    .font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 14)
            .frame(height: 28)
            .frame(maxWidth: .infinity)
            .background(Ink.float.opacity(0.92))
            .overlay(alignment: .bottom) { Rectangle().fill(Ink.track).frame(height: 0.5) }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Your last message")
    }
}

/// A question put off with `esc later`: one floating line in red ink that opens the takeover again.
private struct DeferredQuestion: View {
    let ask: Ask
    let reopen: () -> Void
    let dismiss: () -> Void

    var body: some View {
        let q = ask.title.isEmpty ? ask.message : ask.title
        Button(action: reopen) {
            HStack(spacing: 10) {
                Stamp(kind: .asking)
                Text(q.isEmpty ? "A question waits" : q)
                    .font(.sans(13.5))
                    .foregroundStyle(Ink.ruptureInk)
                    .lineLimit(1)
                Text("answer")
                    .font(.sans(13, .semibold))
                    .foregroundStyle(Ink.fg)
            }
            .padding(.leading, 8)
            .padding(.trailing, 14)
            .frame(height: 34)
            .floating(Metric.row)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .contextMenu {
            Button("Answer") { reopen() }
            Button("Dismiss the question", role: .destructive) { dismiss() }
        }
        .frame(maxWidth: .infinity)
    }
}

/// One speaker turn: the user's message (with edit and branch switcher) or the agent's turn.
/// Equatable so streaming only re-renders the active turn, never earlier ones.
private struct TurnView: View, Equatable {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let rows: [Row]
    let first: Bool
    let tabID: String
    let tabPeer: String
    let tabCWD: String

    nonisolated static func == (lhs: TurnView, rhs: TurnView) -> Bool {
        lhs.rows == rhs.rows && lhs.first == rhs.first && lhs.tabID == rhs.tabID && lhs.tabPeer == rhs.tabPeer && lhs.tabCWD == rhs.tabCWD
    }

    /// The bubble whose words can be selected, after Select text in its menu; nil for none.
    @State private var selecting: String? = nil
    @State private var editing = false
    @State private var editDraft = ""
    @State private var saving = false
    @State private var editError = ""

    var body: some View {
        if rows.count == 1, let you = rows.first, you.kind == "you" {
            userTurn(you)
        } else {
            assistantTurn
        }
    }

    private func userTurn(_ you: Row) -> some View {
        VStack(alignment: .trailing, spacing: 6) {
            if !you.via.isEmpty { Caps("From a peer", color: Ink.blue) }
            PicturesRow(refs: you.images, tab: tabID)

            if editing {
                VStack(alignment: .leading, spacing: 8) {
                    TextField("Edit message", text: $editDraft, axis: .vertical)
                        .font(.sans(duo.bodySize))
                        .textFieldStyle(.plain)
                        .lineLimit(1...8)
                    if !editError.isEmpty {
                        Text(editError).font(.sans(12.5)).foregroundStyle(Ink.failInk)
                    }
                    HStack {
                        Spacer()
                        OrbButton(label: "Cancel") {
                            if !saving { editing = false; editError = "" }
                        }
                        OrbButton(label: saving ? "Saving…" : "Save", inverted: true) {
                            let trimmed = editDraft.trimmingCharacters(in: .whitespacesAndNewlines)
                            guard !saving, !trimmed.isEmpty else { return }
                            saving = true
                            editError = ""
                            Task {
                                do {
                                    _ = try await orb.ask("edit", ["tab": tabID, "entry_id": you.entry_id, "text": trimmed])
                                    editing = false
                                } catch { editError = error.localizedDescription }
                                saving = false
                            }
                        }
                    }
                }
                .padding(12)
                .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
            } else if !you.text.isEmpty {
                Text(styledUserTokens(you.text))
                    .font(.sans(duo.bodySize))
                    .lineSpacing(4)
                    .padding(.horizontal, 15)
                    .padding(.vertical, 10)
                    .background(Ink.sunk, in: RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
                    .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
                    .environment(\.openURL, OpenURLAction { url in
                        if url.scheme == "orb-file", let raw = url.host(percentEncoded: false) ?? url.path.removingPercentEncoding {
                            let path = url.query?.removingPercentEncoding ?? raw
                            openCitedFile(path)
                            return .handled
                        }
                        return .systemAction
                    })
                    .contextMenu {
                        Button { copy(you.text) } label: { Label("Copy", systemImage: "doc.on.doc") }
                        if !you.entry_id.isEmpty {
                            Button {
                                editDraft = you.text
                                editError = ""
                                editing = true
                            } label: { Label("Edit and branch", systemImage: "pencil") }
                        }
                        Button {
                            nav.drafts[tabID] = you.text
                            nav.requestFocus(for: tabID)
                        } label: { Label("Copy into the composer", systemImage: "text.cursor") }
                        ShareLink(item: you.text) { Label("Share…", systemImage: "square.and.arrow.up") }
                    }
            }

            // Branch switcher and inline edit
            if !editing && (you.branches.count > 1 || !you.entry_id.isEmpty) {
                HStack(spacing: 10) {
                    if you.branches.count > 1 {
                        let total = you.branches.count
                        let current = min(max(you.branch, 1), total)
                        let idx = current - 1
                        HStack(spacing: 4) {
                            BranchIcon(color: Ink.meta, size: 12)
                            Button {
                                haptic(.light)
                                let prevID = you.branches[(idx - 1 + total) % total]
                                orb.send("branch", ["tab": tabID, "entry_id": prevID])
                            } label: {
                                ChevronIcon(dir: .left, color: Ink.fg, size: 11).frame(width: 22, height: 22)
                            }
                            .buttonStyle(.press)
                            Text("\(current) / \(total)")
                                .font(.mono(12, .medium))
                                .foregroundStyle(Ink.fg)
                            Button {
                                haptic(.light)
                                let nextID = you.branches[(idx + 1) % total]
                                orb.send("branch", ["tab": tabID, "entry_id": nextID])
                            } label: {
                                ChevronIcon(dir: .right, color: Ink.fg, size: 11).frame(width: 22, height: 22)
                            }
                            .buttonStyle(.press)
                        }
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                    }
                    if !you.entry_id.isEmpty {
                        Button {
                            editDraft = you.text
                            editError = ""
                            editing = true
                        } label: {
                            EditIcon(color: Ink.faint, size: 12)
                                .frame(width: 26, height: 22)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.press)
                        .accessibilityLabel("Edit message")
                    }
                }
            }
        }
        .layout(Share(fraction: duo.mode.isCompact ? 0.86 : 0.72, trailing: true))
        .padding(.top, first ? 0 : 6)
    }

    /// The assistant's words sit in tinted bubbles on the left, one per message, at most 620 or 86%
    /// of the column (92% on phones) and never wider than about 70 characters; code, tables,
    /// images, rules, work lines and exchanges sit between them at the column's width. Two bubbles
    /// in a row stack 4 apart.
    private var assistantTurn: some View {
        let pieces = pieces
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(pieces.enumerated()), id: \.element.first!.k) { i, piece in
                let bubble = Self.words(piece[0])
                let gap: CGFloat = i == 0 ? 0 : (bubble && Self.words(pieces[i - 1][0]) ? 4 : 14)
                Group {
                    if bubble {
                        let key = piece[0].k
                        Prose(blocks: piece.compactMap(\.block), fontSize: duo.proseSize, selecting: selecting == key) {
                            if selecting == key { selecting = nil }
                        }
                        .equatable()
                        .padding(.vertical, 11)
                        .padding(.horizontal, 15)
                        .background(Ink.bubble, in: RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
                        .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: Metric.bubble, style: .continuous))
                        .contextMenu { bubbleMenu(piece, whole: pieces.count > 1) }
                        .layout(Share(fraction: duo.mode.isCompact ? 0.92 : 0.86, cap: min(620, duo.proseSize * 36 + 30)))
                    } else if let r = piece.first {
                        other(r)
                    }
                }
                .padding(.top, gap)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// What holding a bubble offers: copy it (or the whole answer), select some of its words,
    /// share it, or quote it in the reply.
    @ViewBuilder private func bubbleMenu(_ piece: [Row], whole: Bool) -> some View {
        let text = piece.compactMap(\.block).map(\.plainText).filter { !$0.isEmpty }.joined(separator: "\n\n")
        Button { copy(text) } label: { Label("Copy", systemImage: "doc.on.doc") }
        if whole {
            Button { copy(plainAnswer) } label: { Label("Copy whole answer", systemImage: "doc.on.doc.fill") }
        }
        Button { selecting = piece[0].k } label: { Label("Select text", systemImage: "character.cursor.ibeam") }
        Button { quote(text) } label: { Label("Quote in reply", systemImage: "arrowshape.turn.up.left") }
        ShareLink(item: text) { Label("Share…", systemImage: "square.and.arrow.up") }
    }

    /// Puts `text` in the composer as a Markdown quote, after what is already there.
    private func quote(_ text: String) {
        let quoted = text.split(separator: "\n", omittingEmptySubsequences: false).map { "> " + $0 }.joined(separator: "\n")
        let draft = nav.drafts[tabID, default: ""]
        nav.drafts[tabID] = (draft.isEmpty ? "" : draft + "\n\n") + quoted + "\n\n"
        nav.requestFocus(for: tabID)
    }

    @ViewBuilder private func other(_ r: Row) -> some View {
        VStack(alignment: .leading, spacing: 14) {
            switch r.kind {
            case "md":
                if let b = r.block { MarkdownBlock(b: b, peer: tabPeer.isEmpty ? orb.state.here : tabPeer, cwd: tabCWD) }
            case "run":
                // Nothing finished yet: the running pill carries the group alone.
                if r.hasWorkLine || r.open {
                    WorkLine(r: r, tab: tabID)
                }
            case "peer":
                if let ex = r.exchange { PeerExchangeView(ex: ex) }
            case "note":
                Folded(text: r.text, color: r.alarm ? Ink.failInk : Ink.meta)
            default:
                EmptyView()
            }
            if r.kind == "run" && !r.images.isEmpty {
                PicturesRow(refs: r.images, tab: tabID)
            }
        }
    }

    private var plainAnswer: String {
        rows.compactMap(\.block).map(\.plainText).filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    /// Rows in pieces: the words of one message together (the view keys a message's blocks
    /// `<message>.<n>`), every other row alone.
    private var pieces: [[Row]] {
        rows.reduce(into: []) { out, r in
            if let last = out.last?.last, Self.words(last), Self.words(r), Self.message(last) == Self.message(r) {
                out[out.count - 1].append(r)
            } else {
                out.append([r])
            }
        }
    }

    private static func words(_ r: Row) -> Bool { r.kind == "md" && r.block.map(Prose.holds) == true }

    private static func message(_ r: Row) -> Substring {
        r.k.lastIndex(of: ".").map { r.k[..<$0] } ?? r.k[...]
    }

    private func openCitedFile(_ raw: String) {
        let clean = raw.trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
        let resolved: String
        if clean.hasPrefix("/") || clean.hasPrefix("~") {
            resolved = clean
        } else if !tabCWD.isEmpty {
            resolved = (tabCWD as NSString).appendingPathComponent(clean)
        } else {
            resolved = clean
        }
        nav.openRoute(.file(peer: tabPeer.isEmpty ? orb.state.here : tabPeer, path: resolved))
    }

    private func styledUserTokens(_ text: String) -> AttributedString {
        var out = AttributedString(text)
        let size = duo.bodySize
        for m in text.matches(of: /(?:^|[\s("'<\[\{])(\/skill:[\w.-]+|@"[^"]+"|@\S+|#[\w-]+|https?:\/\/[^\s<>"]+)/) {
            let token = m.output.1
            if token.hasPrefix("http://") || token.hasPrefix("https://") {
                var trimmed = token
                while let last = trimmed.last, ".,;:!?'\">]}".contains(last) || (last == ")" && trimmed.filter({ $0 == ")" }).count > trimmed.filter({ $0 == "(" }).count) {
                    trimmed = trimmed.dropLast()
                }
                guard !trimmed.isEmpty,
                      let url = URL(string: String(trimmed)),
                      let range = Range(trimmed.startIndex..<trimmed.endIndex, in: out) else { continue }
                out[range].link = url
                out[range].underlineStyle = .single
            } else if token.hasPrefix("@") {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                let filePart = String(token.dropFirst()).trimmingCharacters(in: CharacterSet(charactersIn: "\""))
                if let encoded = filePart.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed),
                   let url = URL(string: "orb-file://open?\(encoded)") {
                    out[range].link = url
                }
                out[range].underlineStyle = .single
                out[range].font = .mono(size - 1.5, .regular)
            } else if token.hasPrefix("/") {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                out[range].font = .mono(size - 1.5, .medium)
                out[range].backgroundColor = Ink.sunk
            } else {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                out[range].foregroundColor = Ink.meta
                out[range].font = .sans(size, .medium)
            }
        }
        return out
    }
}

/// One work group, a quiet line where it happened between prose: the sentence the view wrote of
/// the steps done (`Read 3 files, edited bucket.go, ran tests twice`) in `faint`, a named file or
/// command in Term Curly `meta`, then once done the outcome (`42 passed` in active, `1 failed` in
/// crimson ink) and the total in Light numerals, and a chevron. Nothing in front of it, no box. It
/// stays one line: a sentence too long for it is cut short, never the outcome or the time. While the
/// run goes it says only what is done: the running pill carries the current step. Opening it shows
/// the step list, its height easing over 180 ms; a group where a step failed opens by itself until
/// someone closes it.
private struct WorkLine: View {
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let r: Row
    let tab: String
    /// The person's own choice; nil follows the view's `open`.
    @State private var chosen: Bool? = nil

    var body: some View {
        let open = r.stepsOpen(chosen: chosen)
        let size: CGFloat = duo.mode.isCompact || duo.isNarrowStage ? 12.5 : 13
        let ink = r.live ? Ink.meta : Ink.faint
        VStack(alignment: .leading, spacing: 8) {
            if r.hasWorkLine || open {
                Button {
                    withAnimation(still ? nil : Motion.out(0.18)) { chosen = !open }
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        if !r.say.isEmpty {
                            Text(sentence(size: size, ink: ink))
                                .lineLimit(1)
                                .truncationMode(.tail)
                        }
                        if !r.live {
                            if r.passed > 0 {
                                Text("\(r.passed) passed").font(.sans(size)).foregroundStyle(Ink.active).fixedSize()
                            }
                            if r.failed > 0 {
                                Text("\(r.failed) failed").font(.sans(size)).foregroundStyle(Ink.failInk).fixedSize()
                            }
                            if let ms = r.ms, ms > 0 {
                                Text(seconds(ms)).font(.numerals(size - 0.5)).foregroundStyle(ink).fixedSize()
                            }
                        }
                        ChevronIcon(dir: .right, color: Ink.faint, size: 10)
                            .rotationEffect(.degrees(open ? 90 : 0))
                            .alignmentGuide(.firstTextBaseline) { d in d[.bottom] - 1 }
                    }
                    .padding(.vertical, 3)
                    .frame(minHeight: 26)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel(spoken)
                .accessibilityHint(open ? "Hides the steps" : "Shows the steps")
            }
            if open {
                WorkSteps(r: r, tab: tab)
                    .transition(.opacity)
            }
        }
        .animation(still ? nil : Motion.out(0.18), value: r.open)
    }

    /// The view's sentence: plain words in the line's ink, named things in Term Curly `meta`.
    private func sentence(size: CGFloat, ink: Color) -> AttributedString {
        r.say.reduce(into: AttributedString()) { out, s in
            var run = AttributedString(s.t)
            run.font = s.c ? Font.mono(size - 0.5) : Font.sans(size)
            run.foregroundColor = s.c ? Ink.meta : ink
            out += run
        }
    }

    private var spoken: String {
        var parts = [r.sayText]
        if !r.live {
            if r.passed > 0 { parts.append("\(r.passed) passed") }
            if r.failed > 0 { parts.append("\(r.failed) failed") }
            if let ms = r.ms, ms > 0 { parts.append(seconds(ms)) }
        }
        return parts.filter { !$0.isEmpty }.joined(separator: ", ")
    }
}

/// The opened step list: a flat block one fill step up (`raised` in light, `recessed` in dark),
/// radius 4, with the labelled run timeline across its top and 承認 beside it when the last test run
/// passed, then a row per step. A long run shows its last steps; the rest unfold on demand.
private struct WorkSteps: View {
    @Environment(\.duo) private var duo
    let r: Row
    let tab: String
    @State private var all = false

    private static let shown = 8

    var body: some View {
        let tight = duo.mode.isCompact || duo.isNarrowStage
        let hidden = all ? 0 : max(0, r.actions.count - Self.shown)
        let timed = r.actions.contains { $0.ms != nil || ($0.live && $0.started > 0) }
        VStack(alignment: .leading, spacing: 2) {
            if timed || r.approved {
                // 承認 follows the timeline's end node, in the room the timeline leaves it.
                GeometryReader { geo in
                    HStack(alignment: .top, spacing: 14) {
                        if timed {
                            RunTimeline(actions: r.actions, live: r.live, room: geo.size.width - (r.approved ? 48 : 0))
                        }
                        if r.approved {
                            Stamp(kind: .approved)
                        }
                    }
                }
                .frame(height: timed ? RunTimeline.height : 20)
                .padding(.bottom, 6)
            }
            if hidden > 0 {
                Button { all = true } label: {
                    Text("\(hidden) earlier steps")
                        .font(.sans(12.5))
                        .foregroundStyle(Ink.faint)
                        .frame(minHeight: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
            }
            ForEach(r.actions.suffix(r.actions.count - hidden)) { a in
                StepRow(a: a, tab: tab, tight: tight)
            }
        }
        .padding(.horizontal, tight ? 12 : 14)
        .padding(.top, tight ? 10 : 12)
        .padding(.bottom, tight ? 8 : 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .floating(Metric.row)
    }
}

/// One step of an opened work line: the verb in Orb Sans `faint` (amber while it runs), the target
/// in Term Curly, what came of it (diff counts in their colours, 失敗 and the error in crimson ink),
/// and how long it took. Tapping it fetches and shows what it was given and returned.
private struct StepRow: View {
    @Environment(Orb.self) private var orb
    let a: Action
    let tab: String
    let tight: Bool
    @State private var open = false
    @State private var detail: [String: String] = [:]

    var body: some View {
        let size: CGFloat = tight ? 12 : 12.5
        let thought = a.verb == "thought"
        VStack(alignment: .leading, spacing: 0) {
            Button { open.toggle() } label: {
                HStack(alignment: .firstTextBaseline, spacing: tight ? 10 : 14) {
                    Text(a.did)
                        .font(.sans(size))
                        .foregroundStyle(a.live ? Ink.amber : Ink.faint)
                        .lineLimit(1)
                        .frame(width: tight ? 58 : 64, alignment: .leading)
                    Text(a.target)
                        .font(thought ? .sans(size) : .mono(size))
                        .foregroundStyle(open ? Ink.fg : Ink.mute)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    result(size: size)
                    if !tight || a.live {
                        duration(size: size)
                            .frame(minWidth: 44, alignment: .trailing)
                    }
                }
                .frame(minHeight: 24)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(dotted(a.did, a.target, a.failed ? "failed" : a.result))
            if open {
                VStack(alignment: .leading, spacing: 8) {
                    if thought {
                        Text(detail["text"] ?? "…").font(.sans(13.5)).foregroundStyle(Ink.mute)
                    } else {
                        if let args = detail["args"], !args.isEmpty {
                            Caps("input")
                            Text(args).font(.mono(12.5)).foregroundStyle(Ink.meta)
                        }
                        Caps("output")
                        Text(detail["output"] ?? "…").font(.mono(12.5)).foregroundStyle(a.failed ? Ink.failInk : Ink.mute)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .background(Ink.panel, in: RoundedRectangle(cornerRadius: Metric.row))
                .padding(.leading, tight ? 0 : 78)
                .padding(.top, 4)
                .padding(.bottom, 8)
                .task(id: "\(open)|\(a.live)|\(a.result)") {
                    if a.live && !detail.isEmpty {
                        do { try await Task.sleep(for: .milliseconds(300)) } catch { return }
                    }
                    guard !Task.isCancelled else { return }
                    if let fetched = try? await orb.ask("detail", ["tab": tab, "key": a.k], as: [String: String].self),
                       !Task.isCancelled {
                        detail = fetched
                    }
                }
            }
        }
    }

    @ViewBuilder private func result(size: CGFloat) -> some View {
        if a.live {
            EmptyView()
        } else if a.failed {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Stamp(kind: .failed)
                if !a.result.isEmpty {
                    Text(a.result)
                        .font(.mono(size))
                        .foregroundStyle(Ink.failInk)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: tight ? 150 : 260, alignment: .trailing)
            .fixedSize(horizontal: a.result.count < 16, vertical: false)
        } else if let diff = Diff(a.result) {
            HStack(spacing: 8) {
                if let plus = diff.plus { Text("+\(plus)").font(.mono(size)).foregroundStyle(Ink.plus) }
                if let minus = diff.minus { Text("−\(minus)").font(.mono(size)).foregroundStyle(Ink.minus) }
            }
            .fixedSize()
        } else if !a.result.isEmpty {
            Text(a.result)
                .font(.mono(size))
                .foregroundStyle(Ink.meta)
                .lineLimit(1)
                .frame(maxWidth: tight ? 120 : 260, alignment: .trailing)
                .fixedSize(horizontal: a.result.count < 16, vertical: false)
        }
    }

    @ViewBuilder private func duration(size: CGFloat) -> some View {
        if a.live {
            if a.started > 0 {
                TimelineView(.periodic(from: .now, by: 1)) { tl in
                    Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - a.started))
                        .font(.numerals(size))
                        .foregroundStyle(Ink.amber)
                        .fixedSize()
                }
            }
        } else if let ms = a.ms {
            Text(seconds(ms))
                .font(.numerals(size))
                .foregroundStyle(Ink.faint)
                .fixedSize()
        }
    }
}

/// Diff counts a step reports as its result: "+38 -12", "+41", "-6".
private struct Diff {
    let plus: Int?
    let minus: Int?

    init?(_ result: String) {
        let words = result.split(separator: " ").map(String.init)
        guard !words.isEmpty, words.count <= 2 else { return nil }
        var p: Int? = nil, m: Int? = nil
        for w in words {
            if w.hasPrefix("+"), let n = Int(w.dropFirst()) { p = n }
            else if w.hasPrefix("-") || w.hasPrefix("−"), let n = Int(w.dropFirst()) { m = n }
            else { return nil }
        }
        plus = p
        minus = m
    }
}

/// Parallel subagents and Mitosis peer exchanges: one line each, opening to their prompt and step.
private struct PeerExchangeView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let ex: Exchange
    @State private var open = false
    @State private var expandedChildren: Set<Int> = []

    var body: some View {
        let size = duo.stepSize
        VStack(alignment: .leading, spacing: 4) {
            Button {
                withAnimation(still ? nil : Motion.out(0.18)) { open.toggle() }
            } label: {
                HStack(spacing: 10) {
                    ChevronIcon(dir: open ? .down : .right, color: Ink.faint, size: 10)
                    ArrowIcon(dir: ex.dir == "in" ? .left : .right, color: ex.failed ? Ink.failInk : Ink.meta, size: 11)
                    Text(ex.who.isEmpty ? "Subagent" : ex.who)
                        .font(.sans(size, .medium))
                        .foregroundStyle(ex.live ? Ink.fg : Ink.mute)
                        .lineLimit(1)
                    if ex.children.isEmpty && !ex.text.isEmpty {
                        Text(ex.text)
                            .font(.sans(size))
                            .foregroundStyle(Ink.meta)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                    if !ex.status.isEmpty {
                        Text(ex.status)
                            .font(.sans(12.5))
                            .foregroundStyle(ex.failed ? Ink.failInk : Ink.meta)
                            .lineLimit(1)
                    }
                }
                .padding(.vertical, 2)
                .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .overlay(alignment: .trailing) {
                // Another conversation is on the other end: go to it.
                if ex.scope == "peer", !ex.peer.isEmpty, !ex.session.isEmpty {
                    Button { nav.openKey("t:\(ex.peer)|\(ex.session)", orb: orb) } label: {
                        HStack(spacing: 4) {
                            Text(ex.dir == "in" ? "starter" : "open").font(.sans(12.5)).foregroundStyle(Ink.meta)
                            ChevronIcon(dir: .right, color: Ink.meta, size: 9)
                        }
                        .padding(.leading, 12)
                        .frame(minHeight: 28)
                        .background(Ink.panel)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel(ex.dir == "in" ? "Open the conversation that started this one" : "Open that conversation")
                }
            }

            if !ex.children.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(Array(ex.children.enumerated()), id: \.offset) { idx, child in
                        let isChildOpen = expandedChildren.contains(idx) || open
                        let running = child.state == "running" || (ex.live && child.state.isEmpty)
                        VStack(alignment: .leading, spacing: 3) {
                            Button {
                                if expandedChildren.contains(idx) { expandedChildren.remove(idx) }
                                else { expandedChildren.insert(idx) }
                            } label: {
                                HStack(alignment: .firstTextBaseline, spacing: 8) {
                                    Text(child.agent.isEmpty ? "agent" : child.agent)
                                        .font(.mono(size - 0.5))
                                        .foregroundStyle(running ? Ink.amber : Ink.faint)
                                        .frame(width: 70, alignment: .leading)
                                        .lineLimit(1)
                                    let preview = !child.step.isEmpty ? child.step : child.prompt
                                    Text(preview)
                                        .font(.mono(size - 0.5))
                                        .foregroundStyle(child.error ? Ink.failInk : Ink.mute)
                                        .lineLimit(1)
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                    if !child.state.isEmpty {
                                        Text(child.state)
                                            .font(.sans(12.5))
                                            .foregroundStyle(child.error ? Ink.failInk : (running ? Ink.amber : Ink.meta))
                                    }
                                }
                                .frame(minHeight: 24)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)

                            if isChildOpen {
                                VStack(alignment: .leading, spacing: 4) {
                                    if !child.prompt.isEmpty {
                                        Text(child.prompt).font(.sans(13)).foregroundStyle(Ink.mute)
                                    }
                                    if !child.step.isEmpty {
                                        Text(child.step).font(.mono(12.5)).foregroundStyle(child.error ? Ink.failInk : Ink.fg)
                                    }
                                }
                                .padding(10)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .surface(Metric.row)
                            }
                        }
                    }
                }
                .padding(.leading, 22)
            } else if open {
                VStack(alignment: .leading, spacing: 6) {
                    if !ex.text.isEmpty {
                        Caps("prompt")
                        Text(ex.text).font(.sans(13.5)).foregroundStyle(Ink.mute)
                    }
                    if !ex.steps.isEmpty {
                        Caps("steps")
                        Text(ex.steps).font(.mono(12.5)).foregroundStyle(Ink.meta)
                    }
                    if !ex.reply.isEmpty {
                        Caps("reply")
                        Text(ex.reply).font(.sans(13.5)).foregroundStyle(ex.failed ? Ink.failInk : Ink.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .surface(Metric.row)
                .padding(.leading, 22)
            }
        }
    }
}

private struct Folded: View {
    let text: String, color: Color
    @State private var open = false
    var body: some View {
        Text(text).font(.mono(13)).foregroundStyle(color).lineLimit(open ? nil : 3)
            .onTapGesture { open.toggle() }
    }
}

struct MarkdownBlock: View {
    let b: Block
    let peer: String
    let cwd: String
    var body: some View {
        Group {
            if b.type == "table" { TableBlock(rows: b.rows) }
            else if b.type == "image" && !b.src.isEmpty { FigureBlock(b: b, peer: peer, cwd: cwd) }
            else if b.type == "rule" {
                Text(String(repeating: "─", count: 14)).font(.mono(12)).foregroundStyle(Ink.track).accessibilityHidden(true)
            }
            else { CodeBlock(b: b) }
        }
        .padding(.leading, CGFloat(b.depth) * 16)
    }
}

/// An image the answer shows with Markdown: the picture at its own proportions, no wider than the
/// column nor taller than 460, radius 6, its alt text beneath in `meta`. A file is read from the
/// conversation's device with `fs.read`, as the web app does; a web address loads directly. Tapping
/// a file opens it.
private struct FigureBlock: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let b: Block
    let peer: String
    let cwd: String
    @State private var image: UIImage? = nil
    @State private var failed = false
    /// Why the file could not be shown, as the read reported it.
    @State private var reason = ""

    private var path: String {
        let raw = b.src.trimmingCharacters(in: .whitespaces)
        if raw.hasPrefix("http://") || raw.hasPrefix("https://") || raw.hasPrefix("/") || raw.hasPrefix("~") || cwd.isEmpty {
            return raw
        }
        let rel = raw.hasPrefix("./") ? String(raw.dropFirst(2)) : raw
        return cwd.hasSuffix("/") ? cwd + rel : cwd + "/" + rel
    }
    private var web: URL? {
        path.hasPrefix("http://") || path.hasPrefix("https://") ? URL(string: path) : nil
    }
    private var caption: String { b.text.isEmpty ? base(path) : b.text }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Group {
                if let web {
                    AsyncImage(url: web) { phase in
                        if let img = phase.image { img.resizable().scaledToFit() } else { placeholder(phase.error != nil) }
                    }
                } else if let image {
                    Button {
                        nav.openRoute(.file(peer: peer, path: path))
                    } label: {
                        Image(uiImage: image).resizable().scaledToFit()
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(caption)
                    .accessibilityHint("Opens the image")
                } else {
                    placeholder(failed)
                }
            }
            .frame(maxHeight: 460, alignment: .leading)
            .clipShape(RoundedRectangle(cornerRadius: Metric.row))
            Text(caption)
                .font(.sans(12.5))
                .foregroundStyle(Ink.meta)
                .lineLimit(2)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .task(id: "\(peer)|\(path)") {
            guard web == nil else { return }
            let key = "file|\(peer)|\(path)" as NSString
            if let cached = thumbImageCache.object(forKey: key) {
                image = cached
                return
            }
            failed = false
            reason = ""
            let f: FsFile
            do {
                f = try await orb.ask("fs.read", ["machine": peer, "path": path], as: FsFile.self)
            } catch {
                if !Task.isCancelled { reason = error.localizedDescription; failed = true }
                return
            }
            guard !Task.isCancelled else { return }
            guard f.binary, f.mime.hasPrefix("image/"), let ui = await decodeImageOffMain(f.content), !Task.isCancelled else {
                if !Task.isCancelled { reason = f.mime.isEmpty ? "not an image" : f.mime; failed = true }
                return
            }
            thumbImageCache.setObject(ui, forKey: key, cost: Int(ui.size.width * ui.size.height * ui.scale * ui.scale * 4))
            image = ui
        }
    }

    private func placeholder(_ failed: Bool) -> some View {
        ZStack {
            Ink.recessed
            if failed {
                VStack(spacing: 4) {
                    Text("Image unavailable").font(.sans(12.5)).foregroundStyle(Ink.meta)
                    if !reason.isEmpty {
                        Text(reason).font(.mono(12)).foregroundStyle(Ink.faint).lineLimit(2).multilineTextAlignment(.center)
                    }
                }
                .padding(.horizontal, 16)
            } else {
                TelemetryLoader(color: Ink.meta, width: 14, height: 10)
            }
        }
        .frame(maxWidth: 420)
        .frame(height: 180)
    }
}

/// Styled runs as text in Orb Sans at `weight`, or in Term Curly with `machine`; each run carries its
/// own font, so a view's `.font` does not reach them.
func renderSpans(_ spans: [Span], fontSize: CGFloat = Size.body, weight: Font.Weight = .regular, machine: Bool = false) -> AttributedString {
    spans.reduce(into: AttributedString()) { out, s in
        var a = AttributedString(s.t)
        let w: Font.Weight = s.b ? .semibold : weight
        a.font = machine ? Font.mono(fontSize, w) : Font.sans(fontSize, w)
        if s.i { a.font = (a.font ?? .sans(fontSize)).italic() }
        if s.c { a.font = .mono(fontSize - 1, .regular); a.backgroundColor = Ink.recessed }
        if s.s { a.strikethroughStyle = .single }
        if !s.h.isEmpty, let url = URL(string: s.h) { a.link = url; a.underlineStyle = .single }
        out += a
    }
}

/// Code on `raised`, radius 6: the language and `copy ⌘C` above, the code in Term Curly.
private struct CodeBlock: View {
    @Environment(\.duo) private var duo
    let b: Block
    @State private var copied = false
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Text(b.lang.isEmpty ? "code" : b.lang).font(.mono(12)).foregroundStyle(Ink.meta)
                Spacer()
                Button {
                    copy(b.text)
                    haptic(.light)
                    copied = true
                    Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
                } label: {
                    HStack(spacing: 8) {
                        Text(copied ? "copied" : "copy").font(.sans(12.5)).foregroundStyle(copied ? Ink.fg : Ink.meta)
                        if !duo.mode.isCompact { KeyCap(glyph: "⌘C") }
                    }
                    .frame(minHeight: 32)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
            }
            .padding(.leading, 14)
            .padding(.trailing, 10)
            ScrollView(.horizontal, showsIndicators: false) {
                Text(b.text)
                    .font(.mono(duo.mode.isCompact ? 12 : 12.5))
                    .lineSpacing(b.type == "art" ? 0 : 4)
                    .foregroundStyle(Ink.fg)
                    .fixedSize()
                    .padding(.horizontal, 14)
                    .padding(.bottom, 13)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Metric.row)
        .contentShape(.contextMenuPreview, RoundedRectangle(cornerRadius: Metric.row, style: .continuous))
        .contextMenu {
            Button { copy(b.text) } label: { Label("Copy code", systemImage: "doc.on.doc") }
            ShareLink(item: b.text) { Label("Share…", systemImage: "square.and.arrow.up") }
        }
    }
}

/// A table flat on the pane, as the prototype draws it: no fills or rules, a faint header, the first
/// column in `fg` and the rest in `mute`, columns of quantities right-aligned in Term Curly with their
/// header. Each column is as wide as its cells; a table narrower than the room it has, up to 560,
/// spreads to it, its columns sharing it as a browser's do; a wide one scrolls sideways.
private struct TableBlock: View {
    @Environment(\.duo) private var duo
    let rows: [[[Span]]]
    @State private var room: CGFloat = 0

    var body: some View {
        let headSize = duo.smallSize, cellSize = duo.stepSize, figureSize = duo.stepSize - 0.5
        let numeric = numericColumns(rows)
        let maxColW: CGFloat = duo.mode.showsSidebar ? 300 : 240
        let natural = tableColumnWidths(rows: rows, fontSize: cellSize, minWidth: 32, maxWidth: maxColW, horizontalPadding: 12)
        if !natural.isEmpty {
            let total = natural.reduce(0, +)
            let fill = min(room, 560)
            let spread = total < fill ? fill / total : 1
            ScrollView(.horizontal, showsIndicators: false) {
                VStack(alignment: .leading, spacing: Metric.gap) {
                    ForEach(rows.indices, id: \.self) { r in
                        HStack(alignment: .firstTextBaseline, spacing: 0) {
                            ForEach(natural.indices, id: \.self) { c in
                                let cellSpans: [Span] = c < rows[r].count ? rows[r][c] : []
                                let figures = numeric[c] && r > 0
                                Text(r == 0 ? renderSpans(cellSpans, fontSize: headSize, weight: .medium)
                                     : renderSpans(cellSpans, fontSize: figures ? figureSize : cellSize, machine: figures))
                                    .foregroundStyle(r == 0 ? Ink.faint : c == 0 ? Ink.fg : Ink.mute)
                                    .lineSpacing(3)
                                    .lineLimit(figures ? 1 : nil)
                                    .multilineTextAlignment(numeric[c] ? .trailing : .leading)
                                    .fixedSize(horizontal: figures, vertical: true)
                                    .frame(maxWidth: .infinity, alignment: numeric[c] ? .trailing : .leading)
                                    .padding(.trailing, 12)
                                    .padding(.top, r == 0 ? 0 : 6)
                                    .padding(.bottom, r == 0 ? 2 : 6)
                                    .frame(width: natural[c] * spread, alignment: .leading)
                            }
                        }
                    }
                }
                .frame(width: total * spread, alignment: .leading)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { room = $0 }
            .contextMenu {
                // Tab-separated, so it pastes into a spreadsheet as a table.
                let text = rows.map { $0.map { $0.map(\.t).joined() }.joined(separator: "\t") }.joined(separator: "\n")
                Button { copy(text) } label: { Label("Copy table", systemImage: "tablecells") }
                ShareLink(item: text) { Label("Share…", systemImage: "square.and.arrow.up") }
            }
        }
    }
}

/// Bounded in-memory cache of decoded thumbnails so scrolling never re-decodes Base64 images.
@MainActor private let thumbImageCache: NSCache<NSString, UIImage> = {
    let c = NSCache<NSString, UIImage>()
    c.countLimit = 48
    c.totalCostLimit = 24 * 1024 * 1024
    return c
}()

private func decodeImageOffMain(_ base64: String) async -> UIImage? {
    await Task.detached(priority: .userInitiated) {
        guard let data = Data(base64Encoded: base64), let raw = UIImage(data: data) else { return nil }
        return await raw.byPreparingForDisplay() ?? raw
    }.value
}

/// Thumbnail strip opening a full-screen swipeable pinch-to-zoom image gallery (resolves all
/// images lazily on tap so streaming never pays an O(N) flatMap per token).
private struct PicturesRow: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let refs: [String], tab: String

    var body: some View {
        if !refs.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(Array(refs.enumerated()), id: \.offset) { _, ref in
                        PictureThumb(tab: tab, ref: ref) {
                            let all = orb.feed(tab).rows.flatMap(\.images)
                            let list = all.isEmpty ? refs : all
                            let idx = list.firstIndex(of: ref) ?? 0
                            nav.gallery = ImageGalleryState(tab: tab, refs: list, index: idx)
                        }
                    }
                }
            }
        }
    }
}

private struct PictureThumb: View {
    @Environment(Orb.self) private var orb
    let tab: String, ref: String
    let tap: () -> Void
    @State private var image: UIImage? = nil
    @State private var failed = false

    var body: some View {
        Button(action: tap) {
            Group {
                if let image {
                    Image(uiImage: image).resizable().scaledToFill()
                } else if failed {
                    ZStack {
                        Ink.recessed
                        Text("Image").font(.sans(12.5)).foregroundStyle(Ink.meta)
                    }
                } else {
                    ZStack {
                        Ink.recessed
                        TelemetryLoader(color: Ink.meta, width: 14, height: 10)
                    }
                }
            }
            .frame(width: 120, height: 120)
            .clipShape(RoundedRectangle(cornerRadius: Metric.bubble))
        }
        .buttonStyle(.plain)
        .task(id: "\(tab)|\(ref)") {
            let key = "\(tab)|\(ref)" as NSString
            if let cached = thumbImageCache.object(forKey: key) {
                image = cached
                return
            }
            failed = false
            guard let r = try? await orb.ask("image", ["tab": tab, "ref": ref, "px": 320], as: ImageReply.self),
                  !Task.isCancelled,
                  let ui = await decodeImageOffMain(r.data),
                  !Task.isCancelled else {
                if !Task.isCancelled { failed = true }
                return
            }
            let cost = Int(ui.size.width * ui.size.height * ui.scale * ui.scale * 4)
            thumbImageCache.setObject(ui, forKey: key, cost: cost)
            image = ui
        }
    }
}

struct ImageGalleryState: Equatable {
    let tab: String
    let refs: [String]
    let index: Int
}

/// The image viewer, over a `panel` veil at 96%: each picture fits the window (24 around it on
/// wide layouts, none on phones) and zooms from fit up to 8×, always about the fingers (a pinch, or
/// a double tap from fit to 2.5× there and back). Zoomed, a drag pans and never passes the
/// picture's edges, and the zoom reads `250%` at the bottom right; at fit nothing does. Keys: `+`
/// and `-` step by 1.5×, `0` fits, `←` `→` move through the gallery, `esc` closes. A tap on the
/// veil outside the picture closes it, a tap on the picture does not; at fit a swipe down closes
/// it and a sideways swipe moves through the gallery. Zoom eases in 160 ms, cut under reduced
/// motion.
struct ImageGalleryViewer: View {
    @Environment(Orb.self) private var orb
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.duo) private var duo
    let gallery: ImageGalleryState
    let close: () -> Void

    @State private var page: Int
    @State private var images: [String: UIImage] = [:]
    @State private var zoom: CGFloat = 1
    /// The last zoom a key asked of the picture on show.
    @State private var request = ZoomRequest(n: 0, factor: nil)

    init(gallery: ImageGalleryState, close: @escaping () -> Void) {
        self.gallery = gallery
        self.close = close
        _page = State(initialValue: min(max(gallery.index, 0), max(0, gallery.refs.count - 1)))
    }

    var body: some View {
        let several = gallery.refs.count > 1
        ZStack(alignment: .top) {
            TabView(selection: $page) {
                ForEach(Array(gallery.refs.enumerated()), id: \.offset) { idx, ref in
                    Group {
                        if let img = images[ref] {
                            ZoomImage(image: img, current: page == idx, still: still, request: page == idx ? request : nil,
                                      zoomed: { if page == idx { zoom = $0 } }, close: close)
                                .padding(duo.mode.isCompact ? 0 : 24)
                                .ignoresSafeArea(edges: duo.mode.isCompact ? .all : [])
                        } else {
                            ProgressView().tint(Ink.meta)
                                .contentShape(Rectangle())
                                .onTapGesture { close() }
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .tag(idx)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            .task(id: page) {
                zoom = 1
                await loadAround(page)
            }

            if zoom > 1.01 {
                Text("\(Int((zoom * 100).rounded()))%")
                    .font(.mono(12))
                    .foregroundStyle(Ink.faint)
                    .monospacedDigit()
                    .padding(16)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                    .allowsHitTesting(false)
            }

            if several && !duo.mode.isCompact {
                HStack {
                    step(-1, "←", "Previous image")
                    Spacer()
                    step(1, "→", "Next image")
                }
                .padding(.horizontal, 12)
                .frame(maxHeight: .infinity)
            }

            HStack {
                if several {
                    Text("\(page + 1) / \(gallery.refs.count)")
                        .font(.mono(13, .medium))
                        .foregroundStyle(Ink.fg)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .background(Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                }
                Spacer()
                Button(action: close) {
                    CloseIcon(color: Ink.fg, size: 15)
                        .frame(width: 44, height: 44)
                        .background(Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Close image gallery")
            }
            .padding(.horizontal, 16)
            .padding(.top, 12)
        }
        .presentationBackground(Ink.panel.opacity(0.96))
        .background(keys)
    }

    private func step(_ by: Int, _ glyph: String, _ label: String) -> some View {
        Button {
            page = min(max(page + by, 0), gallery.refs.count - 1)
        } label: {
            Text(glyph)
                .font(.mono(16))
                .foregroundStyle(Ink.fg)
                .frame(width: 44, height: 44)
                .background(Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .keyboardShortcut(by < 0 ? .leftArrow : .rightArrow, modifiers: [])
        .accessibilityLabel(label)
    }

    /// `+` and `-` step by 1.5×, `0` fits, `esc` closes.
    private var keys: some View {
        Group {
            Button("") { request = ZoomRequest(n: request.n + 1, factor: 1.5) }.keyboardShortcut("+", modifiers: [])
            Button("") { request = ZoomRequest(n: request.n + 1, factor: 1.5) }.keyboardShortcut("=", modifiers: [])
            Button("") { request = ZoomRequest(n: request.n + 1, factor: 1 / 1.5) }.keyboardShortcut("-", modifiers: [])
            Button("") { request = ZoomRequest(n: request.n + 1, factor: nil) }.keyboardShortcut("0", modifiers: [])
            Button("") { close() }.keyboardShortcut(.cancelAction)
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }

    private func loadAround(_ idx: Int) async {
        let keepIndices = [idx, idx - 1, idx + 1].filter { gallery.refs.indices.contains($0) }
        let keepRefs = Set(keepIndices.map { gallery.refs[$0] })
        // Evict distant decoded full-res images to keep memory bounded under iOS jetsam limits.
        images = images.filter { keepRefs.contains($0.key) }
        for i in keepIndices {
            if Task.isCancelled { return }
            let ref = gallery.refs[i]
            if images[ref] != nil { continue }
            guard let r = try? await orb.ask("image", ["tab": gallery.tab, "ref": ref, "px": 2048], as: ImageReply.self),
                  !Task.isCancelled,
                  let ui = await decodeImageOffMain(r.data),
                  !Task.isCancelled else { continue }
            images[ref] = ui
        }
    }
}

private extension View {
    /// Wraps the view in a layout that takes one subview.
    func layout<L: Layout>(_ l: L) -> some View { l { self } }
}

/// One picture of the viewer in a zooming scroll view, so a pinch zooms about the fingers and a
/// zoomed drag pans within the picture's edges, as Photos does.
/// A zoom a key asks for: `factor` times the current zoom, or fit when nil; `n` tells requests apart.
struct ZoomRequest: Equatable {
    let n: Int
    let factor: CGFloat?
}

private struct ZoomImage: UIViewRepresentable {
    let image: UIImage
    let current: Bool
    let still: Bool
    let request: ZoomRequest?
    let zoomed: (CGFloat) -> Void
    let close: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> ZoomScroll {
        let view = ZoomScroll()
        view.delegate = context.coordinator
        view.imageView.image = image
        let double = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.doubleTapped(_:)))
        double.numberOfTapsRequired = 2
        let single = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:)))
        single.require(toFail: double)
        let down = UIPanGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.pulled(_:)))
        down.delegate = context.coordinator
        [double, single, down].forEach(view.addGestureRecognizer)
        return view
    }

    func updateUIView(_ view: ZoomScroll, context: Context) {
        context.coordinator.parent = self
        if view.imageView.image !== image {
            view.imageView.image = image
            view.refit()
        }
        // A picture paged away from goes back to fit.
        if !current && view.zoomScale > view.minimumZoomScale { view.setZoomScale(view.minimumZoomScale, animated: false) }
        if let r = request, r.n != context.coordinator.applied {
            context.coordinator.applied = r.n
            let target = r.factor.map { Swift.min(Swift.max(view.zoomScale * $0, view.minimumZoomScale), view.maximumZoomScale) } ?? view.minimumZoomScale
            let change = { view.setZoomScale(target, animated: false) }
            if still { change() } else { UIView.animate(withDuration: 0.16, delay: 0, options: .curveEaseOut, animations: change) }
            zoomed(target)
        }
    }

    final class Coordinator: NSObject, UIScrollViewDelegate, UIGestureRecognizerDelegate {
        var parent: ZoomImage
        /// The last key request applied, so each is applied once.
        var applied = 0
        init(_ parent: ZoomImage) { self.parent = parent }

        func viewForZooming(in view: UIScrollView) -> UIView? { (view as? ZoomScroll)?.imageView }

        func scrollViewDidZoom(_ view: UIScrollView) {
            (view as? ZoomScroll)?.center()
            parent.zoomed(view.zoomScale)
        }

        /// From fit to 2.5× about the tap, and back.
        @objc func doubleTapped(_ g: UITapGestureRecognizer) {
            guard let view = g.view as? ZoomScroll else { return }
            let change = {
                if view.zoomScale > 1.01 {
                    view.setZoomScale(1, animated: false)
                } else {
                    let p = g.location(in: view.imageView)
                    let size = CGSize(width: view.bounds.width / 2.5, height: view.bounds.height / 2.5)
                    view.zoom(to: CGRect(x: p.x - size.width / 2, y: p.y - size.height / 2, width: size.width, height: size.height), animated: false)
                }
            }
            if parent.still { change() } else { UIView.animate(withDuration: 0.16, delay: 0, options: .curveEaseOut, animations: change) }
            parent.zoomed(view.zoomScale)
        }

        /// A tap on the veil closes; a tap on the picture does nothing.
        @objc func tapped(_ g: UITapGestureRecognizer) {
            guard let view = g.view as? ZoomScroll else { return }
            if !view.imageView.frame.contains(g.location(in: view)) { parent.close() }
        }

        /// At fit, a swipe down carries the picture with it and, far or fast enough, closes.
        @objc func pulled(_ g: UIPanGestureRecognizer) {
            guard let view = g.view as? ZoomScroll else { return }
            let drop = Swift.max(0, g.translation(in: view).y)
            switch g.state {
            case .changed:
                view.imageView.transform = CGAffineTransform(translationX: 0, y: drop)
            case .ended where drop > 120 || g.velocity(in: view).y > 900:
                parent.close()
            default:
                let back = { view.imageView.transform = .identity }
                if parent.still { back() } else { UIView.animate(withDuration: 0.18, delay: 0, options: .curveEaseOut, animations: back) }
            }
        }

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard let pan = g as? UIPanGestureRecognizer, let view = pan.view as? UIScrollView, pan.delegate === self else { return true }
            let v = pan.velocity(in: view)
            return view.zoomScale <= 1.01 && v.y > 0 && v.y > abs(v.x) * 1.2
        }
    }
}

/// The zooming scroll view: the picture fitted to the bounds, centred while smaller than them.
private final class ZoomScroll: UIScrollView {
    let imageView = UIImageView()
    private var fittedTo: CGSize = .zero

    override init(frame: CGRect) {
        super.init(frame: frame)
        minimumZoomScale = 1
        maximumZoomScale = 8
        bounces = false
        bouncesZoom = false
        showsHorizontalScrollIndicator = false
        showsVerticalScrollIndicator = false
        contentInsetAdjustmentBehavior = .never
        backgroundColor = .clear
        imageView.contentMode = .scaleAspectFit
        addSubview(imageView)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func layoutSubviews() {
        super.layoutSubviews()
        if fittedTo != bounds.size && zoomScale <= minimumZoomScale { refit() }
    }

    /// Sizes the picture to fit at zoom 1.
    func refit() {
        guard let size = imageView.image?.size, size.width > 0, size.height > 0, bounds.width > 0 else { return }
        fittedTo = bounds.size
        let fit = Swift.min(bounds.width / size.width, bounds.height / size.height)
        imageView.frame = CGRect(x: 0, y: 0, width: size.width * fit, height: size.height * fit)
        contentSize = imageView.frame.size
        center()
    }

    func center() {
        let x = Swift.max(0, (bounds.width - imageView.frame.width) / 2)
        let y = Swift.max(0, (bounds.height - imageView.frame.height) / 2)
        contentInset = UIEdgeInsets(top: y, left: x, bottom: y, right: x)
    }
}
