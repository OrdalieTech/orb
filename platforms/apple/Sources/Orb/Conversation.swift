import OrbKit
import SwiftUI

/// Full conversation view matching Android Chat.kt + native iPhone Duo Tabletop posture split:
/// - Info strip (where · state, context gauge %, `活動限界` plan quota popover, cost, Files, Terminal)
/// - PatternBlue peer-acting banner
/// - Transcript with user message editing + branch switching (`< 1 / 2 >`), stacked parallel
///   subagents (`Exchange.children` 1-line click-to-expand rows), selectable Markdown prose,
///   copyable code blocks, horizontally scrollable tables, progressive thumbnails + full-screen
///   swipeable pinch-to-zoom Image Gallery, expandable tool inspector
/// - PluginSlots, LiveActivityBar, PromptBox
/// - Tabletop split: transcript & strip on angled upper screen, window switcher + LiveActivity +
///   PromptBox on flat bottom deck cleanly clearing the physical hinge crease.
struct Conversation: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let t: Tab

    @State private var follow = true
    @State private var userScrolling = false
    @State private var scrollToBottomTick = 0
    @State private var kept: String? = nil
    @State private var dismissedActing = false
    @State private var showUsagePopover = false
    @State private var pullState = BottomPullOverviewState(deadzone: 20, commit: 72)
    @State private var dragging = false
    @State private var pullHintAlpha: CGFloat = 0
    @State private var pullArmed = false

    private var peer: String { t.peer.isEmpty ? orb.state.here : t.peer }

    var body: some View {
        let feed = orb.feed(t.id)
        let activity = collectTabActivity(tab: t, rows: feed.rows)
        Group {
            if case .tabletopSplit(let topH, let gap) = duo.mode {
                tabletopBody(topHeight: topH, hingeGap: gap, feed: feed, activity: activity)
            } else {
                standardBody(feed: feed, activity: activity)
            }
        }
        .background(Ink.bg)
        .onChange(of: t.acting) { _, acting in if !acting { dismissedActing = false } }
    }

    private func standardBody(feed: Feed, activity: TabActivitySnapshot) -> some View {
        VStack(spacing: 0) {
            infoStrip(hasLive: !activity.isEmpty)
            if t.acting && !dismissedActing {
                PatternBlue(stop: { orb.send("abort", ["tab": t.id]) }, dismiss: { dismissedActing = true })
            }
            ZStack(alignment: .bottomTrailing) {
                transcript(feed: feed, hasLive: !activity.isEmpty)
                jumpToBottomButton
            }
            footerChrome(compact: duo.mode == .compactLandscape, activity: activity)
        }
    }

    private func tabletopBody(topHeight: CGFloat, hingeGap: CGFloat, feed: Feed, activity: TabActivitySnapshot) -> some View {
        VStack(spacing: 0) {
            // Upper angled display: info strip + live streaming transcript
            VStack(spacing: 0) {
                infoStrip(hasLive: !activity.isEmpty)
                if t.acting && !dismissedActing {
                    PatternBlue(stop: { orb.send("abort", ["tab": t.id]) }, dismiss: { dismissedActing = true })
                }
                ZStack(alignment: .bottomTrailing) {
                    transcript(feed: feed, hasLive: !activity.isEmpty)
                    jumpToBottomButton
                }
            }
            .frame(height: max(120, topHeight))

            // Physical crease clearance
            Color.clear.frame(height: hingeGap)

            // Lower flat control deck: window switcher + status + LiveActivity + PromptBox
            VStack(spacing: 0) {
                TabletopWindowStrip()
                Rule()
                Spacer(minLength: 0)
                footerChrome(compact: true, activity: activity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Ink.bg)
        }
    }

    @ViewBuilder private var jumpToBottomButton: some View {
        if !follow {
            Button {
                selectionHaptic()
                follow = true
                scrollToBottomTick += 1
            } label: {
                ArrowIcon(dir: .down, color: Ink.fg, size: 15)
                    .frame(width: 38, height: 38)
                    .glassSurface(in: Circle())
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Jump to bottom")
            .padding(.trailing, duo.mode.showsSidebar ? 18 : 10)
            .padding(.bottom, 10)
            .transition(.opacity.combined(with: .scale(scale: 0.85)))
            .animation(.easeOut(duration: 0.15), value: follow)
        }
    }

    private func footerChrome(compact: Bool, activity: TabActivitySnapshot) -> some View {
        VStack(spacing: 0) {
            // Only show persistent error/ended notices above PromptBox; transient loading/sync
            // states stay in infoStrip so the transcript ScrollView never jumps while loading.
            if !t.status.isEmpty && !t.status.hasPrefix("opening") && !t.status.hasPrefix("checking") && !t.status.hasPrefix("catching") {
                HStack(spacing: 8) {
                    if !t.online { Dot(color: Ink.meta, size: 6) }
                    Text(t.status)
                        .font(.mono(Size.small))
                        .foregroundStyle(Ink.mute)
                        .lineLimit(2)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, Metric.margin)
                .padding(.vertical, 4)
            }
            ForEach(t.slots, id: \.key) { slot in
                Folded(text: slot.lines.joined(separator: "\n"), color: slot.alarm ? Ink.rupture : Ink.meta)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 2)
            }
            LiveActivityBar(snapshot: activity)
                .padding(.horizontal, Metric.margin)
            PromptBox(tab: t, placeholder: "Message…", compact: compact) { text in
                follow = true
                let feed = orb.feed(t.id)
                if !text.hasPrefix("/") && !text.hasPrefix("!") {
                    feed.markPendingSend(text)
                }
                scrollToBottomTick += 1
                Task {
                    do {
                        let out = try await orb.ask("send", ["tab": t.id, "text": text], as: Outcome.self)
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
        .frame(maxWidth: 820)
        .frame(maxWidth: .infinity)
    }

    private func infoStrip(hasLive: Bool) -> some View {
        let showBusy = t.busy && !hasLive
        let word = orb.word(t)
        let label = word.isEmpty ? (showBusy ? "working" : "") : word
        let whereAndState = dotted(t.remote ? t.where : device, label)
        let isWide = duo.mode.showsSidebar || duo.mode.isTabletop
        let hPad: CGFloat = duo.stageHPad
        let topPad: CGFloat = duo.mode.showsSidebar ? (duo.safeAreaInsets.top > 20 ? 10 : 18) : 6

        return VStack(spacing: 0) {
            HStack(alignment: .center, spacing: 12) {
                if duo.mode.showsSidebar && nav.sidebarCollapsed {
                    Button {
                        haptic(.light)
                        withAnimation(.easeInOut(duration: 0.2)) { nav.sidebarCollapsed = false }
                    } label: {
                        SidebarIcon(active: false, color: Ink.fg, size: 17)
                            .frame(width: 40, height: 40)
                            .glassSurface(in: Circle())
                    }
                    .buttonStyle(.plain)
                }

                VStack(alignment: .leading, spacing: 2) {
                    if isWide {
                        Text(t.displayName)
                            .font(.mono(16.5, .semibold))
                            .foregroundStyle(Ink.fg)
                            .lineLimit(1)
                    }
                    HStack(spacing: 8) {
                        if showBusy || t.ask != nil {
                            Dot(color: t.ask != nil ? Ink.amber : Ink.fg, size: 6, pulse: true)
                        }
                        Text(whereAndState)
                            .font(.mono(Size.label + 0.5, showBusy ? .medium : .regular))
                            .foregroundStyle(showBusy ? Ink.fg : Ink.meta)
                            .lineLimit(1)
                        if t.context >= 0.01 {
                            HStack(spacing: 5) {
                                ContextGauge(fraction: t.context, width: 36)
                                Text("\(Int((t.context * 100).rounded()))%")
                                    .font(.mono(Size.label))
                                    .foregroundStyle(t.context > 0.8 ? Ink.rupture : Ink.meta)
                            }
                        }
                        if t.cost >= 0.005 {
                            Text(String(format: "$%.2f", t.cost))
                                .font(.mono(Size.label))
                                .foregroundStyle(Ink.meta)
                        }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                if let u = t.usage, let w = u.windows.min(by: { $0.left < $1.left }) {
                    let ink = w.left < 15 ? Ink.rupture : Ink.meta
                    Button { showUsagePopover.toggle() } label: {
                        HStack(spacing: 4) {
                            Text("活動限界").font(.mono(11)).foregroundStyle(ink)
                            Text("\(w.name) \(Int(w.left.rounded()))%").font(.mono(Size.label)).foregroundStyle(ink).lineLimit(1)
                        }
                        .padding(.horizontal, 8).padding(.vertical, 4)
                    }
                    .buttonStyle(.plain)
                    .popover(isPresented: $showUsagePopover) {
                        VStack(alignment: .leading, spacing: 8) {
                            Caps(dotted(t.providerID, u.plan, "read " + u.at.ago))
                            ForEach(u.windows, id: \.self) { QuotaRow(w: $0) }
                        }
                        .padding(14)
                        .frame(minWidth: 280)
                        .font(.mono())
                        .background(Ink.bg)
                        .presentationCompactAdaptation(.popover)
                    }
                }

                // Keep header layout constant across keyboard up/down on Duo (no button reflow).
                if !duo.hasTrailingHardwareRail {
                    HStack(spacing: 0) {
                        Button {
                            nav.openRoute(.files(peer: peer, path: t.cwd))
                        } label: {
                            FolderIcon(color: Ink.fg, size: 16)
                                .frame(width: 44, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Files")

                        Button {
                            nav.openRoute(.terminal(peer: peer, cwd: t.cwd, label: t.remote ? t.where : device))
                        } label: {
                            TerminalIcon(color: Ink.fg, size: 17)
                                .frame(width: 44, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Terminal")
                    }
                    .layoutPriority(1)
                }
            }
            .frame(minHeight: 44)
            .padding(.leading, hPad)
            .padding(.trailing, max(hPad, duo.topTrailingOcclusionInset + 10))
            .padding(.top, topPad)
            .padding(.bottom, isWide ? 10 : 6)
            if isWide {
                Rule(color: Ink.rule.opacity(0.45))
                    .padding(.horizontal, hPad)
            }
        }
        .background(Ink.bg)
        .zIndex(2)
    }

    private struct ScrollSnapshot: Equatable {
        let nearBottom: Bool
        let overscroll: CGFloat
    }

    private func transcript(feed: Feed, hasLive: Bool) -> some View {
        let rows = feed.rows
        let grouped = groupTurns(rows)
        let lastRowLive = rows.last?.live == true

        return ScrollViewReader { proxy in
            ScrollView {
                // Use eager VStack (bounded by Go's tail=80 window, with Equatable TurnView + cached
                // Prose.Coordinator) so UIScrollView.contentSize is exact from frame 1 and jumping
                // to the bottom never lands in LazyVStack unmeasured blank void.
                VStack(alignment: .leading, spacing: 0) {
                    if t.earlier {
                        Button {
                            kept = grouped.first?.first?.k
                            orb.send("earlier", ["tab": t.id])
                        } label: {
                            Text("earlier messages")
                                .font(.mono(Size.small, .medium))
                                .foregroundStyle(Ink.meta)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 12)
                        }
                        .buttonStyle(.plain)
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
                    }
                    // Optimistic bubble while a remote/asleep session wakes so the user's message is visible immediately.
                    if let pending = feed.pendingSend, !pending.isEmpty {
                        VStack(alignment: .trailing, spacing: 4) {
                            Text(pending)
                                .font(.mono(duo.bodySize))
                                .lineSpacing(3.5)
                                .padding(.horizontal, 14)
                                .padding(.vertical, 9)
                                .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
                            HStack(spacing: 5) {
                                Dot(color: Ink.meta, size: 5, pulse: true)
                                Text(t.status.isEmpty ? "sending…" : t.status)
                                    .font(.mono(duo.labelSize))
                                    .foregroundStyle(Ink.meta)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .trailing)
                        .padding(.leading, duo.mode.showsSidebar ? (duo.size.width >= 760 ? 72 : 44) : 36)
                        .padding(.trailing, duo.stageHPad)
                        .padding(.top, 16)
                        .padding(.bottom, 8)
                        .id("__pending__")
                    }
                    Group {
                        if t.streaming {
                            Rectangle().fill(Ink.rupture).frame(width: 8, height: 16)
                        } else if t.busy && !lastRowLive && !hasLive && !grouped.isEmpty {
                            WorkingCue(text: t.status.isEmpty ? "working…" : t.status)
                        } else {
                            Color.clear
                        }
                    }
                    .frame(height: 24, alignment: .leading)
                    .padding(.leading, duo.stageHPad)
                    .padding(.top, 6)
                    .padding(.bottom, 14)

                    Color.clear
                        .frame(height: 1)
                        .id("__bottom__")
                }
                .frame(maxWidth: 820)
                .frame(maxWidth: .infinity)
                .textSelection(.enabled)
            }
            .defaultScrollAnchor(.bottom, for: .initialOffset)
            .scrollBounceBehavior(.always)
            .scrollDismissesKeyboard(.interactively)
            .clipped()
            .overlay {
                if grouped.isEmpty && feed.pendingSend == nil {
                    VStack(spacing: 10) {
                        if t.busy && !hasLive {
                            WorkingCue(text: t.status.isEmpty ? "working…" : t.status)
                        } else if !t.busy {
                            if !t.loaded { TelemetryLoader(color: Ink.mute, width: 16, height: 12) }
                            else if !t.asleep { OrdalieMark(size: 26, color: Ink.rule) }
                            Caps(t.emptyLabel)
                        }
                    }
                }
            }
            .overlay(alignment: .bottom) {
                if pullHintAlpha > 0.02 {
                    Text(pullArmed ? "release for grid" : "pull for grid")
                        .font(.mono(11.5, pullArmed ? .medium : .regular))
                        .foregroundStyle(pullArmed ? Ink.fg : Ink.meta)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 5)
                        .background(Ink.raised.opacity(0.92), in: Capsule())
                        .overlay(Capsule().stroke(pullArmed ? Ink.fg.opacity(0.5) : Ink.rule, lineWidth: 1))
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
                withAnimation(.easeOut(duration: 0.22)) {
                    proxy.scrollTo("__bottom__", anchor: .bottom)
                }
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
                if let k = kept {
                    proxy.scrollTo(k, anchor: .top)
                    kept = nil
                }
            }
            .onScrollGeometryChange(for: ScrollSnapshot.self) { g in
                let maxY = max(g.contentSize.height - g.containerSize.height + g.contentInsets.bottom, -g.contentInsets.top)
                let distFromBottom = maxY - g.contentOffset.y
                let nearBottom = g.contentSize.height <= g.containerSize.height || distFromBottom <= 36
                let overscroll = max(0, g.contentOffset.y - maxY)
                return ScrollSnapshot(nearBottom: nearBottom, overscroll: overscroll)
            } action: { _, snap in
                // Disarm follow immediately the moment a user drag moves upward away from bottom
                // so incoming stream chunks never yank the viewport back down mid-drag.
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
                let maxY = max(g.contentSize.height - g.containerSize.height + g.contentInsets.bottom, -g.contentInsets.top)
                let atBottom = g.contentSize.height <= g.containerSize.height || g.contentOffset.y >= maxY - 48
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
            }
        }
    }

    private func finishBottomPull() {
        let shouldOpenGrid = pullState.finish()
        pullArmed = false
        pullHintAlpha = 0
        if shouldOpenGrid && duo.mode.isCompact && !duo.keyboardVisible && !orb.state.tabs.isEmpty {
            haptic(.medium)
            withAnimation(.spring(response: 0.28, dampingFraction: 0.86)) {
                nav.overview = true
            }
        }
    }

    private func snapToBottom(_ proxy: ScrollViewProxy) {
        guard !userScrolling else { return }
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

/// One speaker turn: user message (with inline Edit + Branch switcher) or assistant run.
/// Equatable so streaming tokens only re-render the single active turn, never earlier turns.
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
            if !you.via.isEmpty { Caps("from a peer", color: Ink.blue) }
            PicturesRow(refs: you.images, tab: tabID)

            if editing {
                VStack(alignment: .leading, spacing: 8) {
                    TextField("Edit message", text: $editDraft, axis: .vertical)
                        .font(.mono(Size.body))
                        .textFieldStyle(.plain)
                        .lineLimit(1...8)
                    if !editError.isEmpty {
                        Text(editError).font(.mono(Size.label)).foregroundStyle(Ink.rupture)
                    }
                    HStack {
                        Spacer()
                        OrbButton(label: "cancel") {
                            if !saving { editing = false; editError = "" }
                        }
                        OrbButton(label: saving ? "saving…" : "save", inverted: true) {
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
                .surface(Metric.paneRadius)
            } else if !you.text.isEmpty {
                Text(styledUserTokens(you.text))
                    .font(.mono(duo.bodySize))
                    .lineSpacing(3.5)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
                    .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
                    .environment(\.openURL, OpenURLAction { url in
                        if url.scheme == "orb-file", let raw = url.host(percentEncoded: false) ?? url.path.removingPercentEncoding {
                            let path = url.query?.removingPercentEncoding ?? raw
                            openCitedFile(path)
                            return .handled
                        }
                        return .systemAction
                    })
                    .contextMenu {
                        Button("Copy") { copy(you.text) }
                        if !you.entry_id.isEmpty {
                            Button("Edit & branch") {
                                editDraft = you.text
                                editError = ""
                                editing = true
                            }
                        }
                        Button("Copy into composer") {
                            nav.drafts[tabID] = you.text
                            nav.requestFocus(for: tabID)
                        }
                    }
            }

            // Branch switcher & inline edit action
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
                                ChevronIcon(dir: .left, color: Ink.fg, size: 11).frame(width: 20, height: 20)
                            }
                            .buttonStyle(.plain)
                            Text("\(current) / \(total)")
                                .font(.mono(Size.label, .medium))
                                .foregroundStyle(Ink.fg)
                            Button {
                                haptic(.light)
                                let nextID = you.branches[(idx + 1) % total]
                                orb.send("branch", ["tab": tabID, "entry_id": nextID])
                            } label: {
                                ChevronIcon(dir: .right, color: Ink.fg, size: 11).frame(width: 20, height: 20)
                            }
                            .buttonStyle(.plain)
                        }
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                    }
                    if !you.entry_id.isEmpty {
                        Button {
                            editDraft = you.text
                            editError = ""
                            editing = true
                        } label: {
                            EditIcon(color: Ink.meta, size: 12)
                                .frame(width: 24, height: 22)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Edit message")
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, duo.mode.showsSidebar ? (duo.size.width >= 760 ? 72 : 44) : 36)
        .padding(.trailing, duo.stageHPad)
        .padding(.top, first ? 14 : 22)
        .padding(.bottom, 12)
    }

    private var assistantTurn: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(pieces, id: \.first!.k) { piece in
                if piece.count > 1 || piece[0].block.map(Prose.holds) == true {
                    Prose(blocks: piece.compactMap(\.block), fontSize: duo.bodySize)
                        .equatable()
                } else if let r = piece.first {
                    switch r.kind {
                    case "md":
                        if let b = r.block { MarkdownBlock(b: b) }
                    case "run":
                        if r.actions.count == 1 {
                            ActionView(a: r.actions[0], tab: tabID)
                        } else {
                            WorkedView(r: r, tab: tabID)
                        }
                    case "peer":
                        if let ex = r.exchange { PeerExchangeView(ex: ex) }
                    case "note":
                        Folded(text: r.text, color: r.alarm ? Ink.rupture : Ink.meta)
                    default:
                        EmptyView()
                    }
                    if r.kind == "run" && !r.images.isEmpty {
                        PicturesRow(refs: r.images, tab: tabID)
                    }
                }
            }
        }
        .padding(.horizontal, duo.stageHPad)
        .padding(.vertical, 6)
        .contextMenu {
            Button("Copy answer") {
                let text = plainAnswer
                if !text.isEmpty { copy(text) }
            }
        }
    }

    private var plainAnswer: String {
        rows.compactMap(\.block).map(\.plainText).filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    private var pieces: [[Row]] {
        rows.reduce(into: []) { out, r in
            if let b = r.block, Prose.holds(b), let last = out.last?.last?.block, Prose.holds(last) {
                out[out.count - 1].append(r)
            } else {
                out.append([r])
            }
        }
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
                out[range].font = .mono(Size.body, .medium)
            } else if token.hasPrefix("/") {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                out[range].foregroundColor = Ink.bg
                out[range].backgroundColor = Ink.fg
            } else {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                out[range].foregroundColor = Ink.meta
                out[range].font = .mono(Size.body, .medium)
            }
        }
        return out
    }
}

/// Stacked parallel subagents & Mitosis peer exchanges: compact 1-line click-to-expand rows
/// showing live prompt & step per child agent, matching Android/Web/Desktop v0.34.7.
private struct PeerExchangeView: View {
    let ex: Exchange
    @State private var open = false
    @State private var expandedChildren: Set<Int> = []

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button {
                withAnimation(.easeInOut(duration: 0.16)) { open.toggle() }
            } label: {
                HStack(spacing: 6) {
                    if ex.live {
                        TelemetryLoader(color: Ink.fg, width: 12, height: 10)
                    } else {
                        ChevronIcon(dir: open ? .down : .right, color: Ink.meta, size: 11)
                    }
                    ArrowIcon(dir: ex.dir == "in" ? .left : .right, color: ex.failed ? Ink.rupture : Ink.blue, size: 11)
                    Text(ex.who.isEmpty ? "subagent" : ex.who)
                        .font(.mono(Size.small, .semibold))
                        .foregroundStyle(ex.live ? Ink.fg : Ink.mute)
                        .lineLimit(1)
                    if !ex.children.isEmpty {
                        Text("×\(ex.children.count)")
                            .font(.mono(Size.label, .medium))
                            .foregroundStyle(Ink.meta)
                    } else if !ex.text.isEmpty {
                        Text(ex.text)
                            .font(.mono(Size.small))
                            .foregroundStyle(Ink.meta)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                    if !ex.status.isEmpty {
                        Text(ex.status)
                            .font(.mono(Size.label))
                            .foregroundStyle(ex.failed ? Ink.rupture : Ink.meta)
                            .lineLimit(1)
                    }
                }
                .padding(.vertical, 3)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            // Stacked 1-line rows for parallel subagents (always visible compactly; tap expands prompt/step)
            if !ex.children.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(Array(ex.children.enumerated()), id: \.offset) { idx, child in
                        let isChildOpen = expandedChildren.contains(idx) || open
                        let running = child.state == "running" || (ex.live && child.state.isEmpty)
                        VStack(alignment: .leading, spacing: 3) {
                            Button {
                                if expandedChildren.contains(idx) { expandedChildren.remove(idx) }
                                else { expandedChildren.insert(idx) }
                            } label: {
                                HStack(spacing: 6) {
                                    if running {
                                        Dot(color: Ink.fg, size: 5, pulse: true)
                                    } else {
                                        Dot(color: child.error ? Ink.rupture : Ink.active, size: 5)
                                    }
                                    Text(child.agent.isEmpty ? "agent" : child.agent)
                                        .font(.mono(Size.label, .semibold))
                                        .foregroundStyle(running ? Ink.fg : Ink.mute)
                                        .lineLimit(1)
                                    let preview = !child.step.isEmpty ? child.step : child.prompt
                                    if !preview.isEmpty {
                                        Text(preview)
                                            .font(.mono(Size.label))
                                            .foregroundStyle(Ink.meta)
                                            .lineLimit(1)
                                            .frame(maxWidth: .infinity, alignment: .leading)
                                    } else {
                                        Spacer(minLength: 0)
                                    }
                                    if !child.state.isEmpty {
                                        Text(child.state)
                                            .font(.mono(11))
                                            .foregroundStyle(child.error ? Ink.rupture : Ink.meta)
                                    }
                                }
                                .padding(.vertical, 2)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)

                            if isChildOpen {
                                VStack(alignment: .leading, spacing: 4) {
                                    if !child.prompt.isEmpty {
                                        Text(child.prompt).font(.mono(12)).foregroundStyle(Ink.mute)
                                    }
                                    if !child.step.isEmpty {
                                        Text(child.step).font(.mono(12)).foregroundStyle(child.error ? Ink.rupture : Ink.fg)
                                    }
                                }
                                .padding(8)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .surface(Metric.softRadius)
                            }
                        }
                    }
                }
                .padding(.leading, 16)
            } else if open {
                VStack(alignment: .leading, spacing: 6) {
                    if !ex.text.isEmpty {
                        Caps("prompt")
                        Text(ex.text).font(.mono(Size.small)).foregroundStyle(Ink.mute)
                    }
                    if !ex.steps.isEmpty {
                        Caps("steps")
                        Text(ex.steps).font(.mono(Size.small)).foregroundStyle(Ink.meta)
                    }
                    if !ex.reply.isEmpty {
                        Caps("reply")
                        Text(ex.reply).font(.mono(Size.small)).foregroundStyle(ex.failed ? Ink.rupture : Ink.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
                .surface(Metric.paneRadius)
                .padding(.leading, 16)
            }
        }
    }
}

private struct WorkedView: View {
    let r: Row, tab: String
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button { open.toggle() } label: {
                ActionLine(
                    verb: r.live ? "working" : "worked",
                    target: dotted(r.what, open ? "" : r.now),
                    result: r.failed > 0 ? "\(r.failed) failed" : "",
                    live: r.live, failed: r.failed > 0, open: open
                )
            }
            .buttonStyle(.plain)
            if open {
                ForEach(r.actions) { ActionView(a: $0, tab: tab).padding(.leading, 14) }
            }
        }
    }
}

private struct ActionView: View {
    @Environment(Orb.self) private var orb
    let a: Action, tab: String
    @State private var open = false
    @State private var detail: [String: String] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button { open.toggle() } label: {
                ActionLine(verb: a.verb, target: a.target, result: a.result, live: a.live, failed: a.failed, open: open)
            }
            .buttonStyle(.plain)
            if open {
                VStack(alignment: .leading, spacing: 8) {
                    if a.verb == "thought" {
                        Text(detail["text"] ?? "…").font(.mono(Size.small)).foregroundStyle(Ink.mute)
                    } else {
                        if let args = detail["args"], !args.isEmpty {
                            Caps("input")
                            Text(args).font(.mono(Size.small)).foregroundStyle(Ink.mute)
                        }
                        Caps("output")
                        Text(detail["output"] ?? "…").font(.mono(Size.small)).foregroundStyle(a.failed ? Ink.rupture : Ink.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
                .surface(Metric.paneRadius)
                .padding(.leading, 14)
                .padding(.top, 4)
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
}

private struct ActionLine: View {
    let verb: String, target: String, result: String
    let live: Bool, failed: Bool, open: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 8) {
                Group {
                    if live { TelemetryLoader(color: Ink.fg, width: 13, height: 10) }
                    else { ChevronIcon(dir: open ? .down : .right, color: Ink.meta, size: 12) }
                }
                .frame(width: 14, alignment: .leading)
                Text(verb).font(.mono(Size.small, .semibold)).lineLimit(1)
                if !target.isEmpty {
                    Text(target).font(.mono(Size.small)).frame(maxWidth: .infinity, alignment: .leading).lineLimit(1)
                } else {
                    Spacer(minLength: 0)
                }
                if !failed && !result.isEmpty {
                    Text(result).font(.mono(Size.label)).foregroundStyle(Ink.meta).padding(.leading, 8).lineLimit(1)
                }
            }
            .foregroundStyle(live ? Ink.fg : Ink.mute)
            if failed && !result.isEmpty {
                Text(result).font(.mono(Size.small)).foregroundStyle(Ink.rupture).lineLimit(2).padding(.leading, 22)
            }
        }
        .padding(.vertical, 3)
        .contentShape(Rectangle())
    }
}

private struct Folded: View {
    let text: String, color: Color
    @State private var open = false
    var body: some View {
        Text(text).font(.mono(Size.small)).foregroundStyle(color).lineLimit(open ? nil : 3)
            .onTapGesture { open.toggle() }
    }
}

struct MarkdownBlock: View {
    let b: Block
    var body: some View {
        Group {
            if b.type == "table" { TableBlock(rows: b.rows) }
            else { CodeBlock(b: b) }
        }
        .padding(.leading, CGFloat(b.depth) * 16)
    }
}

func renderSpans(_ spans: [Span], fontSize: CGFloat = Size.body) -> AttributedString {
    spans.reduce(into: AttributedString()) { out, s in
        var a = AttributedString(s.t)
        if s.b { a.font = .mono(fontSize, .semibold) }
        if s.i { a.font = (a.font ?? .mono(fontSize)).italic() }
        if s.c { a.foregroundColor = Ink.mute; a.backgroundColor = Ink.raised }
        if s.s { a.strikethroughStyle = .single }
        if !s.h.isEmpty, let url = URL(string: s.h) { a.link = url; a.underlineStyle = .single }
        out += a
    }
}

private struct CodeBlock: View {
    let b: Block
    @State private var copied = false
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Caps(b.lang.isEmpty ? "code" : b.lang)
                Spacer()
                Button(copied ? "copied" : "copy") {
                    copy(b.text)
                    haptic(.light)
                    copied = true
                    Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
                }
                .buttonStyle(.plain)
                .font(.mono(Size.label, .medium))
                .foregroundStyle(copied ? Ink.fg : Ink.meta)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                Text(b.text).font(.mono(Size.small)).lineSpacing(b.type == "art" ? 0 : 2).fixedSize()
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Metric.paneRadius)
    }
}

private struct TableBlock: View {
    @Environment(\.duo) private var duo
    let rows: [[[Span]]]

    var body: some View {
        let cellFontSize = max(12.5, duo.bodySize - 1)
        let maxColW: CGFloat = duo.mode.showsSidebar ? 300 : 240
        let colWidths = tableColumnWidths(rows: rows, fontSize: cellFontSize, minWidth: 68, maxWidth: maxColW, horizontalPadding: 20)
        if !colWidths.isEmpty {
            let totalWidth = colWidths.reduce(0, +)
            ScrollView(.horizontal, showsIndicators: true) {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(rows.indices, id: \.self) { r in
                        if r > 0 { Rule() }
                        HStack(alignment: .top, spacing: 0) {
                            ForEach(colWidths.indices, id: \.self) { c in
                                let cellSpans: [Span] = c < rows[r].count ? rows[r][c] : []
                                Text(renderSpans(cellSpans, fontSize: cellFontSize))
                                    .font(.mono(cellFontSize, r == 0 ? .semibold : .regular))
                                    .foregroundStyle(Ink.fg)
                                    .lineSpacing(3)
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                                    .padding(.horizontal, 10)
                                    .padding(.vertical, 7)
                                    .frame(width: colWidths[c], alignment: .topLeading)
                            }
                        }
                        .background(r == 0 ? Ink.raised : .clear)
                    }
                }
                .overlay {
                    HStack(spacing: 0) {
                        ForEach(colWidths.indices, id: \.self) { c in
                            Color.clear
                                .frame(width: colWidths[c])
                                .overlay(alignment: .leading) {
                                    if c > 0 {
                                        Rectangle()
                                            .fill(Ink.rule.opacity(0.35))
                                            .frame(width: 0.5)
                                    }
                                }
                        }
                    }
                    .allowsHitTesting(false)
                }
                .frame(width: totalWidth, alignment: .leading)
                .clipShape(RoundedRectangle(cornerRadius: Metric.softRadius))
                .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(Ink.rule.opacity(0.6)))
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
                        Text("image").font(.mono(Size.label)).foregroundStyle(Ink.meta)
                    }
                } else {
                    ZStack {
                        Ink.recessed
                        TelemetryLoader(color: Ink.meta, width: 14, height: 10)
                    }
                }
            }
            .frame(width: 120, height: 120)
            .clipShape(RoundedRectangle(cornerRadius: Metric.paneRadius))
            .overlay(RoundedRectangle(cornerRadius: Metric.paneRadius).stroke(Ink.rule, lineWidth: 1))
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

struct ImageGalleryViewer: View {
    @Environment(Orb.self) private var orb
    let gallery: ImageGalleryState
    let close: () -> Void

    @State private var page: Int
    @State private var images: [String: UIImage] = [:]
    @State private var scale: CGFloat = 1

    init(gallery: ImageGalleryState, close: @escaping () -> Void) {
        self.gallery = gallery
        self.close = close
        _page = State(initialValue: min(max(gallery.index, 0), max(0, gallery.refs.count - 1)))
    }

    var body: some View {
        ZStack(alignment: .top) {
            Color.black.ignoresSafeArea()
            TabView(selection: $page) {
                ForEach(Array(gallery.refs.enumerated()), id: \.offset) { idx, ref in
                    Group {
                        if let img = images[ref] {
                            Image(uiImage: img)
                                .resizable()
                                .scaledToFit()
                                .scaleEffect(page == idx ? scale : 1)
                                .gesture(MagnifyGesture().onChanged { val in scale = min(max(val.magnification, 1), 6) }.onEnded { _ in if scale < 1.05 { withAnimation { scale = 1 } } })
                                .onTapGesture(count: 2) { withAnimation { scale = scale > 1.1 ? 1 : 2.5 } }
                        } else {
                            ProgressView().tint(.white)
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .tag(idx)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            .task(id: page) {
                scale = 1
                await loadAround(page)
            }

            HStack {
                if gallery.refs.count > 1 {
                    Text("\(page + 1) / \(gallery.refs.count)")
                        .font(.mono(Size.small, .medium))
                        .foregroundStyle(.white)
                        .padding(.horizontal, 12).padding(.vertical, 6)
                        .background(.black.opacity(0.6), in: Capsule())
                }
                Spacer()
                Button(action: close) {
                    CloseIcon(color: .white, size: 15)
                        .frame(width: 44, height: 44)
                        .background(.black.opacity(0.6), in: Circle())
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Close image gallery")
            }
            .padding(.horizontal, 16)
            .padding(.top, 12)
        }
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
