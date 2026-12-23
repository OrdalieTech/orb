import OrbKit
import SwiftUI

/// One conversation in the activity list, with no prefix of any kind: the title and, right-aligned,
/// another device's name, then the age, the running time in amber Light numerals while working or
/// `now` in red ink when it needs you, then the dot of an unread answer. A second line opens only
/// for the question, the current step or a failure; search (`detailed`) always says the device and
/// folder there.
struct ActivityRow: View {
    @Environment(Orb.self) private var orb
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let e: Entry
    var selected = false
    var detailed = false
    @State private var hovering = false

    var body: some View {
        let kind = StampKind(state: e.state)
        let second = detailed ? subtitle(kind) : said(kind)
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 8) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(namedTitle(e.title))
                        .font(.sans(duo.uiSize, selected || kind == .asking || e.unread > 0 ? .semibold : .regular))
                        .foregroundStyle(Ink.fg)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if !detailed && !e.machine.isEmpty && e.machine != orb.state.here && !whereName.isEmpty {
                        Capped(width: 84) {
                            Text(whereName).font(.sans(12)).foregroundStyle(Ink.faint).lineLimit(1)
                        }
                    }
                    trailing(kind)
                }
                if e.unread > 0 && kind != .asking { UnreadDot() }
            }
            if let second {
                second
                    .font(.sans(duo.smallSize))
                    .lineLimit(1)
                    .contentTransition(.opacity)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .frame(minHeight: (duo.mode.isCompact ? 48 : 34) + (second == nil ? 0 : 18))
        .background(selected || hovering ? Ink.sunk : .clear, in: RoundedRectangle(cornerRadius: Metric.row))
        .contentShape(Rectangle())
        .animation(still ? nil : Motion.out(0.15), value: e.state + "|" + e.detail)
        .onHover { inside in
            withAnimation(still ? nil : Motion.out(0.12)) { hovering = inside }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(e.unread > 0 ? "new answer" : kind.word)
    }

    private var whereName: String {
        if !e.where.isEmpty { return e.where }
        if e.machine == orb.state.here { return device }
        return orb.machine(e.machine)?.name ?? ""
    }

    /// What the conversation says: the question, the step or the failure; nil at rest.
    private func said(_ kind: StampKind) -> Text? {
        guard !e.detail.isEmpty else { return nil }
        switch kind {
        case .asking: return Text(verbatim: e.detail).foregroundStyle(Ink.ruptureInk)
        case .working: return Text(verbatim: e.detail).foregroundStyle(Ink.meta)
        case .failed: return Text(verbatim: "Failed: " + e.detail).foregroundStyle(Ink.failInk)
        default: return nil
        }
    }

    /// The device name, then what the conversation says; at rest, who started it when another agent
    /// did (`from mac · Better-orb`), else its folder.
    private func subtitle(_ kind: StampKind) -> Text {
        let name = Text(verbatim: whereName).foregroundStyle(Ink.meta)
        let rest = e.from.map { $0.who.isEmpty ? "" : "from " + $0.who } ?? ""
        let what = said(kind) ?? Text(verbatim: rest.isEmpty ? e.folder : rest).foregroundStyle(Ink.meta)
        return whereName.isEmpty ? what : name + Text(verbatim: " · ").foregroundStyle(Ink.meta) + what
    }

    @ViewBuilder private func trailing(_ kind: StampKind) -> some View {
        let size: CGFloat = duo.mode.isCompact ? 13 : 12
        if kind == .asking {
            Text("now")
                .font(.sans(size))
                .foregroundStyle(Ink.ruptureInk)
                .fixedSize()
        } else if kind == .working && e.since > 0 {
            TimelineView(.periodic(from: .now, by: 1)) { tl in
                Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - e.since))
                    .font(.numerals(size + 0.5))
                    .foregroundStyle(Ink.amber)
                    .lineLimit(1)
                    .fixedSize()
            }
        } else if !e.modified.ago.isEmpty {
            Text(e.modified.ago)
                .font(.sans(size))
                .foregroundStyle(e.unread > 0 ? Ink.fg : Ink.faint)
                .lineLimit(1)
                .fixedSize()
        }
    }
}

/// As wide as its content, up to `width`.
private struct Capped: Layout {
    let width: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let ideal = subviews[0].sizeThatFits(.unspecified)
        return CGSize(width: min(ideal.width, width), height: ideal.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews[0].place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }

    func explicitAlignment(of guide: VerticalAlignment, in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGFloat? {
        subviews[0].dimensions(in: ProposedViewSize(bounds.size))[explicit: guide].map { bounds.minY + $0 }
    }
}

/// An answer that finished out of sight: a 7px dot at the right end of its conversation's row.
struct UnreadDot: View {
    var body: some View {
        Circle().fill(Ink.active).frame(width: 7, height: 7).accessibilityLabel("New answer")
    }
}

extension Orb {
    /// The starter's name as the list shows it now, else as the starting message gave it.
    func starter(_ from: Origin) -> String {
        if !from.key.isEmpty, let e = home.entries.first(where: { $0.key == from.key }) { return e.title }
        let parts = from.who.components(separatedBy: " · ")
        return parts.count > 1 ? parts.dropFirst().joined(separator: " · ") : from.who
    }
}

/// The activity list: every conversation on every machine in the order the view sends (latest
/// activity first), split by date labels. The order on screen never moves under a hand
/// (`HeldOrder`): it holds while a finger is down, while it scrolls or while the pointer is over
/// it, and for 1.5 s after; then it takes the view's order at most once every 2 s, rows sliding to
/// their place in 180 ms and new rows fading in over 150 ms. Row contents (times, steps) stay live
/// throughout. Search is its own page (`ConversationSearch`).
struct ActivityList: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.accessibilityReduceMotion) private var still
    var hovering = false
    var bottomInset: CGFloat = 0

    @State private var hold = OrderHold()
    @State private var handsDown = false
    @State private var deleting: Entry? = nil
    /// The row whose archive and delete keys a left swipe has revealed.
    @State private var swiped: String? = nil
    /// Just archived, for `Archived · undo` at the foot for 5 s.
    @State private var archived: Entry? = nil

    private var holding: Bool { handsDown || hovering }

    var body: some View {
        let rows = hold.arrange(orb.home.entries, key: \.key)
        let sections = dateSections(rows)
        ScrollView {
            LazyVStack(alignment: .leading, spacing: Metric.gap) {
                if orb.home.machines.isEmpty {
                    Text("Reading conversations…")
                        .font(.sans(13))
                        .foregroundStyle(Ink.faint)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 14)
                }
                ForEach(Array(sections.enumerated()), id: \.offset) { i, section in
                    DateLabel(text: section.label, first: i == 0)
                    ForEach(section.rows) { e in
                        SwipeRow(open: swiped == e.key, deletable: e.deletable, onOpen: { swiped = $0 ? e.key : nil },
                                 archive: { archive(e) }, delete: { orb.send("delete", ["key": e.key]); swiped = nil }) {
                            Button {
                                if swiped != nil { swiped = nil } else { nav.openEntry(e, orb: orb) }
                            } label: {
                                ActivityRow(e: e, selected: isSelected(e))
                            }
                            .buttonStyle(.press)
                        }
                        .contextMenu { menu(e) }
                        .transition(.opacity.animation(still ? nil : Motion.out(0.15)))
                    }
                }
                if orb.home.older > 0 {
                    // Reaching it asks for the next ones; each batch is a new row to reach.
                    Button { orb.send("older") } label: {
                        DateLabel(text: "Older conversations · \(orb.home.older)", first: false)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .id(orb.home.older)
                    .onAppear { orb.send("older") }
                }
                Color.clear.frame(height: max(bottomInset, 22))
            }
            .padding(.top, 8)
            .padding(.bottom, 2)
            .animation(still ? nil : Motion.out(0.18), value: rows.map(\.key))
        }
        .scrollIndicators(.hidden)
        // Rows fade out at both ends instead of being cut where the list meets the bar and footer.
        .mask {
            VStack(spacing: 0) {
                LinearGradient(colors: [.clear, .black], startPoint: .top, endPoint: .bottom).frame(height: 18)
                Color.black
                LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom).frame(height: 28)
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .overlay(alignment: .bottom) {
            if let a = archived {
                HStack(spacing: 10) {
                    Text("Archived").font(.sans(13)).foregroundStyle(Ink.fg)
                    Button {
                        hold.letThrough(a.key)
                        Task { _ = try? await orb.ask("archive", ["key": a.key, "archived": false]) }
                        archived = nil
                    } label: {
                        Text("undo").font(.mono(12.5)).foregroundStyle(Ink.fg).frame(minHeight: 32).contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                }
                .padding(.horizontal, 12)
                .frame(minHeight: 36)
                .floating(Metric.row)
                .padding(.bottom, 10)
                .transition(.opacity)
                .task(id: a.key) {
                    try? await Task.sleep(for: .seconds(5))
                    if archived?.key == a.key { archived = nil }
                }
            }
        }
        .animation(still ? nil : Motion.out(0.15), value: archived?.key)
        .handsOn { handsDown = $0 }
        .onChange(of: orb.home.entries.map(\.key), initial: true) { _, keys in hold.update(keys, holding: holding) }
        .onChange(of: holding) { _, on in hold.update(orb.home.entries.map(\.key), holding: on) }
        .confirmationDialog(
            "Delete \(namedTitle(deleting?.title ?? ""))?",
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            presenting: deleting
        ) { entry in
            Button("Delete forever", role: .destructive) {
                orb.send("delete", ["key": entry.key])
                deleting = nil
            }
            Button("Keep it", role: .cancel) { deleting = nil }
        } message: { _ in
            Text("This conversation cannot be recovered.")
        }
    }

    private func archive(_ e: Entry) {
        swiped = nil
        archived = e
        Task { _ = try? await orb.ask("archive", ["key": e.key, "archived": true]) }
    }

    private func isSelected(_ e: Entry) -> Bool {
        nav.route == nil && !nav.overview && !nav.usage && !e.tab.isEmpty && nav.tab == e.tab
    }

    @ViewBuilder private func menu(_ e: Entry) -> some View {
        let peer = e.machine.isEmpty ? orb.state.here : e.machine
        Button("Rename…") {
            nav.renaming = RenamePrompt(title: e.title) { newName in
                orb.send("rename", ["key": e.key, "name": newName])
            }
        }
        Button("Files") { nav.openRoute(.files(peer: peer, path: e.cwd)) }
        Button("Terminal") { nav.openRoute(.terminal(peer: peer, cwd: e.cwd, label: e.where.isEmpty ? device : e.where)) }
        Button("Archive") {
            Task { _ = try? await orb.ask("archive", ["key": e.key, "archived": true]) }
        }
        if e.deletable {
            Divider()
            Button("Delete forever…", role: .destructive) { deleting = e }
        }
    }
}

/// A square icon control on the floating fill, `sunk` while on: search, new conversation and the
/// grid of Overview, Usage and Settings.
struct SquareIcon<Icon: View>: View {
    var on = false
    var size: CGFloat = 32
    let icon: Icon

    init(on: Bool = false, size: CGFloat = 32, @ViewBuilder icon: () -> Icon) {
        self.on = on
        self.size = size
        self.icon = icon()
    }

    var body: some View {
        icon
            .frame(width: size, height: size)
            .background(on ? Ink.sunk : Ink.float, in: RoundedRectangle(cornerRadius: Metric.row))
            .contentShape(Rectangle())
    }
}

/// This device and how many devices it knows (opening devices and pairing), then the square grid
/// button that opens Overview, Usage and Settings.
struct SideFooter: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    var grid = true

    var body: some View {
        let count = orb.home.machines.count
        let on = nav.overview || nav.usage
        HStack(spacing: 8) {
            Button { nav.openSetting(.mitosis) } label: {
                HStack(spacing: 10) {
                    Text(device).font(.sans(13.5)).foregroundStyle(Ink.mute).lineLimit(1)
                    if count > 0 {
                        Text(count == 1 ? "1 device" : "\(count) devices")
                            .font(.sans(12.5))
                            .foregroundStyle(Ink.faint)
                            .fixedSize()
                    }
                    Spacer(minLength: 0)
                }
                .frame(height: 52)
                .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .accessibilityLabel("Devices and pairing")
            if grid {
                Menu {
                    Button("Overview") { nav.showOverview() }
                    Button("Usage") { nav.showUsage() }
                    Button("Settings…") { nav.settings = [] }
                } label: {
                    SquareIcon(on: on, size: duo.mode.isCompact ? 36 : 32) {
                        GridIcon(color: on ? Ink.fg : Ink.mute, size: 15)
                    }
                }
                .accessibilityLabel("Overview, usage and settings")
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, 2)
    }
}

/// The Orb wordmark.
struct Wordmark: View {
    var body: some View {
        Text("ORB")
            .font(.mono(18, .bold))
            .foregroundStyle(Ink.fg)
            .scaleEffect(x: 0.92, y: 1.4, anchor: .leading)
            .fixedSize()
            .accessibilityLabel("Orb")
    }
}

/// The wide layout's sidebar (iPad, iPhone Duo unfolded or in book posture): the wordmark with search
/// and new conversation as square buttons, the activity list split by time (no navigation list), and
/// this device with the grid. The pane is `side` with no seam beside it.
struct DuoSidebar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    @State private var hovering = false

    var body: some View {
        let leadingPad: CGFloat = max(duo.isUnfoldedDuo ? 20 : 10, duo.topLeadingOcclusionInset)
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Button { nav.showHome() } label: {
                    Wordmark().frame(height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.press)
                Spacer(minLength: 0)
                Button { nav.searching = true } label: {
                    SquareIcon(on: nav.searching) {
                        SearchIcon(color: nav.searching ? Ink.fg : Ink.mute, size: 15)
                    }
                }
                .buttonStyle(.press)
                .accessibilityLabel("Search")
                Button {
                    nav.showHome()
                    nav.requestFocus(for: "")
                } label: {
                    SquareIcon {
                        PlusIcon(color: Ink.mute, size: 15)
                    }
                }
                .buttonStyle(.press)
                .accessibilityLabel("New conversation")
            }
            .padding(.leading, 8)
            .padding(.trailing, 2)
            .padding(.top, duo.isUnfoldedDuo ? 18 : (duo.safeAreaInsets.top > 20 ? 0 : 6))
            .frame(minHeight: 52)

            if !orb.linuxStatus.isEmpty {
                let failed = orb.linuxStatus.localizedCaseInsensitiveContains("failed") || orb.linuxStatus.localizedCaseInsensitiveContains("unavailable")
                Text(orb.linuxStatus)
                    .font(.mono(12))
                    .foregroundStyle(failed ? Ink.failInk : Ink.faint)
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
                    .padding(.bottom, 6)
            }

            ActivityList(hovering: hovering)

            // On the unfolded Duo the footer drops into the bottom inset so its grid key sits on the
            // composer's and the rail's bottom line, 22 above the glass: 12 below the 52 row, whose
            // 32 key leaves 10 under it.
            SideFooter()
                .padding(.bottom, duo.isUnfoldedDuo ? 12 : (duo.safeAreaInsets.bottom > 0 ? 0 : 4))
        }
        .padding(.leading, leadingPad)
        .padding(.trailing, duo.isUnfoldedDuo ? 14 : 10)
        .ignoresSafeArea(.container, edges: duo.isUnfoldedDuo ? .bottom : [])
        .background(Ink.side.ignoresSafeArea())
        .onHover { hovering = $0 }
    }
}

/// Compact window switcher at the top of the lower deck in tabletop posture. A chip starts with
/// its title, never a stamp or diamond; state follows it as text: the running time in amber while
/// working, `now` in red ink when it needs you, `failed` in crimson.
struct TabletopWindowStrip: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav

    var body: some View {
        // In Overview's order, held still under a finger or a swipe (`Nav.tabOrder`).
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: Metric.gap) {
                let onHome = nav.route == nil && nav.tab == nil
                Button {
                    nav.showHome()
                } label: {
                    Text("Home")
                        .font(.sans(13.5, onHome ? .semibold : .regular))
                        .foregroundStyle(onHome ? Ink.fg : Ink.mute)
                        .padding(.horizontal, 12)
                        .frame(minHeight: 32)
                        .background(onHome ? Ink.sunk : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                }
                .buttonStyle(.press)

                ForEach(nav.tabOrder.arrange(orb.state.tabs, key: \.id)) { t in
                    let on = nav.route == nil && nav.tab == t.id
                    let kind = orb.kind(t)
                    Button {
                        nav.selectTab(t.id)
                    } label: {
                        HStack(spacing: 8) {
                            Text(t.displayName)
                                .font(.sans(13.5, on ? .semibold : .regular))
                                .foregroundStyle(Ink.fg)
                                .lineLimit(1)
                                .frame(maxWidth: 160)
                            chipState(t, kind: kind)
                            if t.unread > 0 && kind != .asking { UnreadDot() }
                        }
                        .padding(.horizontal, 10)
                        .frame(minHeight: 32)
                        .background(on ? Ink.sunk : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                    }
                    .buttonStyle(.press)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
        }
        .handsOn { nav.holdStrip = $0 }
        .onDisappear { nav.holdStrip = false }
    }

    @ViewBuilder private func chipState(_ t: Tab, kind: StampKind) -> some View {
        let start = t.since > 0 ? t.since : (orb.entry(tab: t.id)?.since ?? 0)
        if kind == .asking {
            Text("now")
                .font(.sans(12.5))
                .foregroundStyle(Ink.ruptureInk)
                .fixedSize()
        } else if kind == .working && start > 0 {
            TimelineView(.periodic(from: .now, by: 1)) { tl in
                Text(clock(Int64(tl.date.timeIntervalSince1970 * 1000) - start))
                    .font(.numerals(13))
                    .foregroundStyle(Ink.amber)
                    .lineLimit(1)
                    .fixedSize()
            }
        } else if kind == .failed {
            Text("failed")
                .font(.sans(12.5))
                .foregroundStyle(Ink.failInk)
                .fixedSize()
        }
    }
}

/// A row that a left swipe opens onto two keys: archive (on `sunk`) and delete (in crimson), which
/// asks in the row first: `Delete forever?` with `delete` and `keep`. A tap on an open row closes it.
private struct SwipeRow<Content: View>: View {
    @Environment(\.accessibilityReduceMotion) private var still
    let open: Bool
    let deletable: Bool
    let onOpen: (Bool) -> Void
    let archive: () -> Void
    let delete: () -> Void
    @ViewBuilder let content: () -> Content
    @State private var drag: CGFloat = 0
    @State private var confirming = false

    private var reveal: CGFloat { deletable ? 112 : 56 }

    var body: some View {
        let shift = open ? -reveal + Swift.min(0, drag) : Swift.min(0, drag)
        ZStack(alignment: .trailing) {
            if open || drag < 0 {
                HStack(spacing: 4) {
                    key("archive", fill: Ink.sunk, ink: Ink.fg) { archive() }
                    if deletable {
                        key("delete", fill: Ink.crimson, ink: .white) { confirming = true }
                    }
                }
                .padding(.trailing, 4)
            }
            content()
                .background(Ink.panel)
                .offset(x: Swift.max(-reveal, shift))
                .overlay {
                    if confirming {
                        HStack(spacing: 8) {
                            Text("Delete forever?").font(.sans(13)).foregroundStyle(Ink.failInk)
                            Spacer(minLength: 6)
                            Button { confirming = false; delete() } label: {
                                Text("delete").font(.mono(12.5)).foregroundStyle(.white)
                                    .padding(.horizontal, 10).frame(minHeight: 30)
                                    .background(Ink.crimson, in: RoundedRectangle(cornerRadius: Metric.row))
                            }
                            .buttonStyle(.press)
                            Button { confirming = false; onOpen(false) } label: {
                                Text("keep").font(.mono(12.5)).foregroundStyle(Ink.fg)
                                    .padding(.horizontal, 10).frame(minHeight: 30)
                                    .background(Ink.sunk, in: RoundedRectangle(cornerRadius: Metric.row))
                            }
                            .buttonStyle(.press)
                        }
                        .padding(.horizontal, 10)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Ink.panel)
                    }
                }
        }
        .clipped()
        .simultaneousGesture(
            DragGesture(minimumDistance: 14)
                .onChanged { v in
                    guard abs(v.translation.width) > abs(v.translation.height) * 1.3 else { return }
                    drag = v.translation.width
                }
                .onEnded { v in
                    let opening = (open ? -reveal : 0) + v.translation.width < -reveal / 2 && abs(v.translation.width) > abs(v.translation.height)
                    withAnimation(still ? nil : Motion.out(0.18)) {
                        drag = 0
                        onOpen(opening)
                    }
                }
        )
        .onChange(of: open) { _, now in if !now { confirming = false } }
        .animation(still ? nil : Motion.out(0.18), value: open)
    }

    private func key(_ label: String, fill: Color, ink: Color, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label).font(.mono(12)).foregroundStyle(ink)
                .frame(width: 52)
                .frame(maxHeight: .infinity)
                .background(fill, in: RoundedRectangle(cornerRadius: Metric.row))
                .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .padding(.vertical, 2)
    }
}

/// The view's order as `HeldOrder` lets it show, for SwiftUI: told the true order and whether the
/// list is held, it publishes `shown` and asks again by itself when a held change may apply.
@MainActor @Observable final class OrderHold {
    private(set) var shown: [String] = []
    @ObservationIgnored private var order = HeldOrder<String>()
    @ObservationIgnored private var truth: [String] = []
    @ObservationIgnored private var holding = false
    @ObservationIgnored private var due: Task<Void, Never>? = nil
    @ObservationIgnored private var passing: String? = nil

    /// An undone archive's row comes back to its place at once, held or not: the hold is for what
    /// changes elsewhere, not for your own undo.
    func letThrough(_ key: String) { passing = key }

    func update(_ truth: [String], holding: Bool) {
        self.truth = truth
        self.holding = holding
        if let key = passing, truth.contains(key) {
            order = HeldOrder()
            passing = nil
        }
        let now = Date().timeIntervalSinceReferenceDate
        let next = order.order(truth, now: now, holding: holding)
        if next != shown { shown = next }
        due?.cancel()
        due = nil
        if !holding, let wait = order.wait(now: now) {
            due = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(wait))
                guard !Task.isCancelled, let self else { return }
                self.update(self.truth, holding: self.holding)
            }
        }
    }

    /// `items` in the held order: one that left goes at once, a new one waits at the end.
    func arrange<T>(_ items: [T], key: (T) -> String) -> [T] {
        let byKey = Dictionary(items.map { (key($0), $0) }, uniquingKeysWith: { a, _ in a })
        return HeldOrder.keep(shown, items.map(key)).compactMap { byKey[$0] }
    }
}

extension View {
    /// Says whether a hand is on a scroll view: a finger down anywhere on it, or it scrolling.
    func handsOn(_ changed: @escaping (Bool) -> Void) -> some View {
        modifier(HandsOn(changed: changed))
    }
}

private struct HandsOn: ViewModifier {
    let changed: (Bool) -> Void
    @State private var touching = false
    @State private var scrolling = false

    func body(content: Content) -> some View {
        content
            .gesture(TouchWatch { touching = $0 })
            .onScrollPhaseChange { _, phase in scrolling = phase != .idle }
            .onChange(of: touching || scrolling) { _, on in changed(on) }
    }
}

/// Reports a finger going down on, and lifting from, the view it is attached to, without taking
/// the touch from the buttons and scrolling inside.
private struct TouchWatch: UIGestureRecognizerRepresentable {
    let changed: (Bool) -> Void

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> UILongPressGestureRecognizer {
        let g = UILongPressGestureRecognizer()
        g.minimumPressDuration = 0
        g.cancelsTouchesInView = false
        g.delaysTouchesBegan = false
        g.delaysTouchesEnded = false
        g.delegate = context.coordinator
        return g
    }

    func handleUIGestureRecognizerAction(_ g: UILongPressGestureRecognizer, context: Context) {
        switch g.state {
        case .began: changed(true)
        case .ended, .cancelled, .failed: changed(false)
        default: break
        }
    }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }
}
