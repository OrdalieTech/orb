import OrbKit
import SwiftUI

/// Overview (一覧): the roster, one row per open conversation, what needs you first. A row starts
/// with its title, never a stamp, icon or mark; state is carried by text alone. Wide: a table of
/// title with the question, step, failure or result underneath, device, the output trace of the
/// last 10 minutes, elapsed (amber while working, `now` in red ink when it needs you), cost and the
/// context dial; rows are transparent with a `raised` fill on hover and selection, keyboard hints
/// under the roster. Phones and panes under 760 wide: title and preview, then device, trace, elapsed
/// and the context dial.
/// On the first opening of a session the rows fade and rise 4px over 180 ms, 20 ms apart; later
/// openings are instant.
struct OverviewView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still

    @State private var selected: String? = nil
    @State private var filter = ""
    @State private var shown = false
    @State private var stagger = false
    @State private var handsDown = false
    @FocusState private var filterFocus: Bool

    struct Item: Identifiable {
        let t: Tab
        let e: Entry?
        let kind: StampKind
        var id: String { t.id }
    }

    /// The view's order (activity), held still under a finger, a scroll or the filter
    /// (`Nav.tabOrder`, shared with the tabletop strip); the filter narrows it.
    private var items: [Item] {
        let q = filter.trimmingCharacters(in: .whitespacesAndNewlines)
        return nav.tabOrder.arrange(orb.state.tabs, key: \.id)
            .map { Item(t: $0, e: orb.entry(tab: $0.id), kind: orb.kind($0)) }
            .filter { it in
                q.isEmpty
                    || it.t.title.localizedCaseInsensitiveContains(q)
                    || (it.e?.where ?? it.t.where).localizedCaseInsensitiveContains(q)
                    || (it.e?.detail ?? "").localizedCaseInsensitiveContains(q)
            }
    }

    var body: some View {
        let list = items
        // The table needs about 760 points; narrower panes (book's trailing page, the inner screen's
        // panes, tabletop's upper page) take the phone rows.
        let wide = !duo.mode.isCompact && duo.stageWidth >= 760
        VStack(alignment: .leading, spacing: 0) {
            header(list, wide: wide)
            let traced = list.compactMap { it in it.t.trace.map { (trace: $0, tone: TraceTone(it.kind)) } }
            if !traced.isEmpty {
                ActivityField(traces: traced, height: wide ? 136 : 118)
                    .padding(.horizontal, wide ? 32 : 16)
                    .padding(.bottom, wide ? 16 : 10)
            }
            if orb.state.tabs.isEmpty {
                empty
            } else {
                if wide { columns }
                ScrollView {
                    LazyVStack(spacing: Metric.gap) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, it in
                            Group {
                                if wide {
                                    WideRow(item: it, selected: selected == it.id)
                                } else {
                                    PhoneRow(item: it)
                                }
                            }
                            .opacity(shown ? 1 : 0)
                            .offset(y: shown ? 0 : 4)
                            .animation(stagger ? Motion.out(0.18).delay(0.02 * Double(i)) : nil, value: shown)
                            .contextMenu { menu(it) }
                        }
                    }
                    .padding(.horizontal, wide ? 28 : 8)
                    .padding(.bottom, 16)
                    .animation(still ? nil : Motion.out(0.18), value: list.map(\.id))
                }
                .scrollIndicators(.hidden)
                .handsOn { handsDown = $0 }
                if wide { keys }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(Ink.panel)
        .background(shortcuts(list))
        .onChange(of: handsDown || filterFocus || !filter.isEmpty, initial: true) { _, on in nav.holdOverview = on }
        .onDisappear { nav.holdOverview = false }
        .onAppear {
            stagger = !nav.overviewShown && !still
            nav.overviewShown = true
            shown = true
            if selected == nil { selected = nav.tab ?? list.first?.id }
        }
    }

    // MARK: Header

    private func header(_ list: [Item], wide: Bool) -> some View {
        let working = list.filter { $0.kind == .working }.count
        let asking = list.filter { $0.kind == .asking }.count
        let failed = list.filter { $0.kind == .failed }.count
        return HStack(alignment: .lastTextBaseline, spacing: wide ? 16 : 10) {
            if !wide {
                Button { nav.overview = false } label: {
                    ChevronIcon(dir: .left, color: Ink.fg, size: 18)
                        .frame(width: 36, height: 40)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Back")
                .alignmentGuide(.lastTextBaseline) { d in d[.bottom] - 8 }
            }
            Kanji(text: "一覧", size: wide ? 34 : 28)
            VStack(alignment: .leading, spacing: 2) {
                Text("Overview").font(.sans(16, .semibold)).foregroundStyle(Ink.fg)
                if !wide { counts(list.count, working: working, asking: asking, failed: failed) }
            }
            if wide { counts(list.count, working: working, asking: asking, failed: failed) }
            Spacer(minLength: 0)
            if wide && (filterFocus || !filter.isEmpty) {
                HStack(spacing: 8) {
                    KeyCap(glyph: "/")
                    TextField("", text: $filter, prompt: Text("filter").foregroundStyle(Ink.faint))
                        .font(.sans(14))
                        .textFieldStyle(.plain)
                        .focused($filterFocus)
                        .frame(width: 180)
                        .onSubmit { filterFocus = false }
                }
            }
        }
        .padding(.leading, wide ? 32 : max(6, duo.topLeadingOcclusionInset))
        .padding(.trailing, wide ? 32 : 16)
        .padding(.top, duo.isUnfoldedDuo ? 18 : (wide ? 26 : 8))
        .padding(.bottom, wide ? 18 : 12)
    }

    private func counts(_ n: Int, working: Int, asking: Int, failed: Int) -> some View {
        var text = Text(n == 1 ? "1 conversation" : "\(n) conversations").font(.sans(13)).foregroundStyle(Ink.meta)
        if working > 0 {
            text = text + Text(" · ").font(.sans(13)).foregroundStyle(Ink.meta)
                + Text("\(working) working").font(.sans(13, .semibold)).foregroundStyle(Ink.amber)
        }
        if asking > 0 {
            text = text + Text(" · ").font(.sans(13)).foregroundStyle(Ink.meta)
                + Text("\(asking) needs you").font(.sans(13, .semibold)).foregroundStyle(Ink.ruptureInk)
        }
        if failed > 0 {
            text = text + Text(" · \(failed) failed").font(.sans(13)).foregroundStyle(Ink.meta)
        }
        return text.lineLimit(2).fixedSize(horizontal: false, vertical: true)
    }

    private var columns: some View {
        HStack(spacing: 16) {
            Text("conversation").frame(maxWidth: .infinity, alignment: .leading)
            Text("device").frame(width: 150, alignment: .leading)
            Text("output, 10 min").frame(width: 136, alignment: .leading)
            Text("elapsed").frame(width: 60, alignment: .trailing)
            Text("cost").frame(width: 56, alignment: .trailing)
            Text("context").frame(width: 64, alignment: .trailing)
        }
        .font(.sans(12.5))
        .foregroundStyle(Ink.faint)
        .lineLimit(1)
        .padding(.horizontal, 40)
        .frame(minHeight: 30)
    }

    private var keys: some View {
        HStack(spacing: 18) {
            KeyHint(glyph: "↑↓", label: "select")
            KeyHint(glyph: "⏎", label: "open")
            KeyHint(glyph: "a", label: "answer")
            KeyHint(glyph: "/", label: "filter")
        }
        .padding(.horizontal, 32)
        .padding(.top, 12)
        .padding(.bottom, 20)
    }

    private var empty: some View {
        VStack(spacing: 14) {
            Text("No open conversations")
                .font(.sans(14))
                .foregroundStyle(Ink.meta)
            OrbButton(label: "New conversation", inverted: true) {
                nav.showHome()
                nav.requestFocus(for: "")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    @ViewBuilder private func menu(_ it: Item) -> some View {
        Button("Open") { nav.selectTab(it.id) }
        Button("Rename…") {
            nav.renaming = RenamePrompt(title: it.t.title) { newName in
                orb.send("rename", ["tab": it.id, "name": newName])
            }
        }
    }

    /// Hardware keys: ↑↓ select, ⏎ open, a answer, / filter. The letters stand down while
    /// the roster's filter or the sidebar's search has focus, so they type there.
    private func shortcuts(_ list: [Item]) -> some View {
        let typing = filterFocus || nav.sideSearching
        return Group {
            Button("") { move(-1, list) }.keyboardShortcut(.upArrow, modifiers: [])
            Button("") { move(1, list) }.keyboardShortcut(.downArrow, modifiers: [])
            Button("") {
                if let id = selected ?? list.first?.id { nav.selectTab(id) }
            }
            .keyboardShortcut(.return, modifiers: [])
            .disabled(typing)
            Button("") {
                if let it = list.first(where: { $0.id == selected && $0.kind == .asking }) ?? list.first(where: { $0.kind == .asking }) {
                    nav.selectTab(it.id)
                }
            }
            .keyboardShortcut("a", modifiers: [])
            .disabled(typing)
            Button("") { filterFocus = true }
                .keyboardShortcut("/", modifiers: [])
                .disabled(typing)
            Button("") {
                if filterFocus || !filter.isEmpty { filter = ""; filterFocus = false } else { nav.overview = false }
            }
            .keyboardShortcut(.escape, modifiers: [])
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }

    private func move(_ step: Int, _ list: [Item]) {
        guard !list.isEmpty else { return }
        let at = list.firstIndex(where: { $0.id == selected }) ?? (step > 0 ? -1 : list.count)
        let next = min(max(at + step, 0), list.count - 1)
        selected = list[next].id
    }
}

/// What a roster row shows under its title: the question in red ink, the running step in Term
/// Curly, the failure in crimson, or the last result. Nothing without an open conversation's
/// detail. It cross-fades in 150 ms when the state or the detail changes.
private struct RosterDetail: View {
    @Environment(\.accessibilityReduceMotion) private var still
    let item: OverviewView.Item
    var size: CGFloat = 13

    var body: some View {
        let detail = item.e?.detail ?? ""
        Group {
            switch item.kind {
            case .asking:
                Text(detail.isEmpty ? (item.t.ask?.title ?? "") : detail).font(.sans(size)).foregroundStyle(Ink.ruptureInk)
            case .working:
                Text(detail).font(.mono(size - 0.5)).foregroundStyle(Ink.meta)
            case .failed:
                Text(detail).font(.sans(size)).foregroundStyle(Ink.failInk)
            default:
                Text(detail).font(.sans(size)).foregroundStyle(Ink.meta)
            }
        }
        .lineLimit(1)
        .truncationMode(.tail)
        .animation(still ? nil : Motion.out(0.15), value: item.kind.rawValue + "|" + detail)
    }
}

/// The time on the right of a roster row: `now` in red ink when it needs you, else the running
/// time since the turn began, amber while working; nothing when unknown. Then the
/// dot of an unread answer.
private struct RosterTime: View {
    let item: OverviewView.Item
    var size: CGFloat = 14

    var body: some View {
        let start = since(item)
        HStack(spacing: 8) {
            if item.kind == .asking {
                Text("now")
                    .font(.sans(size))
                    .foregroundStyle(Ink.ruptureInk)
                    .fixedSize()
            } else if start > 0 {
                TimelineView(.periodic(from: .now, by: 1)) { tl in
                    Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - start))
                        .font(.numerals(size))
                        .foregroundStyle(item.kind == .working ? Ink.amber : Ink.mute)
                        .fixedSize()
                }
            }
            if item.t.unread > 0 && item.kind != .asking { UnreadDot() }
        }
    }
}

/// When a running turn began, from the tab or its Home row; 0 when unknown.
private func since(_ item: OverviewView.Item) -> Int64 {
    if item.t.since > 0 { return item.t.since }
    return item.kind == .working ? (item.e?.since ?? 0) : 0
}

@MainActor private func whereName(_ item: OverviewView.Item) -> String {
    if let e = item.e, !e.where.isEmpty { return e.where }
    return item.t.remote ? item.t.where : device
}

private struct WideRow: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.accessibilityReduceMotion) private var still
    let item: OverviewView.Item
    let selected: Bool
    @State private var hovering = false

    var body: some View {
        let t = item.t
        Button { nav.selectTab(t.id) } label: {
            HStack(spacing: 16) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(t.displayName)
                        .font(.sans(14.5, item.kind == .done || item.kind == .idle ? .medium : .semibold))
                        .foregroundStyle(item.kind == .done || item.kind == .idle ? Ink.mute : Ink.fg)
                        .lineLimit(1)
                    RosterDetail(item: item)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                HStack(spacing: 8) {
                    Diamond(color: Ink.hue(item.e?.hue ?? orb.hueIndex(t.peer)), size: 8)
                    Text(whereName(item)).font(.sans(13)).foregroundStyle(Ink.mute).lineLimit(1)
                }
                .frame(width: 150, alignment: .leading)
                TabTrace(tab: t, kind: item.kind, width: 136, height: 22)
                    .frame(width: 136, alignment: .leading)
                ZStack(alignment: .trailing) {
                    Color.clear.frame(height: 1)
                    RosterTime(item: item)
                }
                .frame(width: 60, alignment: .trailing)
                Text(t.cost >= 0.005 ? dollars(t.cost) : "")
                    .font(.numerals(14))
                    .foregroundStyle(Ink.mute)
                    .frame(width: 56, alignment: .trailing)
                HStack(spacing: 7) {
                    ContextDial(value: t.context > 0 ? t.context : nil, size: 17)
                    Text(t.context > 0 ? "\(Int((t.context * 100).rounded()))" : "")
                        .font(.mono(12.5))
                        .foregroundStyle(Ink.meta)
                        .frame(minWidth: 18, alignment: .trailing)
                }
                .frame(width: 64, alignment: .trailing)
            }
            .padding(.horizontal, 12)
            .frame(minHeight: 60)
            .background(selected || hovering ? Ink.raised : .clear, in: RoundedRectangle(cornerRadius: Metric.row))
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .onHover { inside in
            withAnimation(still ? nil : Motion.out(0.12)) { hovering = inside }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(item.kind.word)
    }
}

private struct PhoneRow: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let item: OverviewView.Item

    var body: some View {
        let t = item.t
        Button { nav.selectTab(t.id) } label: {
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 4) {
                    Text(t.displayName)
                        .font(.sans(15.5, item.kind == .done || item.kind == .idle ? .medium : .semibold))
                        .foregroundStyle(item.kind == .done || item.kind == .idle ? Ink.mute : Ink.fg)
                        .lineLimit(1)
                    RosterDetail(item: item, size: 13.5)
                    HStack(spacing: 8) {
                        Diamond(color: Ink.hue(item.e?.hue ?? orb.hueIndex(t.peer)), size: 8)
                        Text(whereName(item)).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1)
                        Spacer(minLength: 6)
                        TabTrace(tab: t, kind: item.kind, width: 64, height: 16)
                        RosterTime(item: item, size: 13.5)
                        ContextDial(value: t.context > 0 ? t.context : nil, size: 16)
                        if t.context > 0 {
                            Text("\(Int((t.context * 100).rounded()))")
                                .font(.mono(12.5))
                                .foregroundStyle(Ink.meta)
                                .fixedSize()
                        }
                    }
                    .padding(.top, 2)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 10)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .accessibilityElement(children: .combine)
        .accessibilityValue(item.kind.word)
    }
}
