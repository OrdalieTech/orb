import OrbKit
import SwiftUI

/// One conversation in the activity list: two lines and no prefix of any kind (no stamp, trace or
/// diamond in front). Line one is the title and, right-aligned, the age, or the running time in
/// amber Light numerals while working, or `now` in red ink when it needs you. Line two is a plain
/// subtitle: the device name, then the question in red ink, the current step while working, or
/// `Failed: …`; the folder when nothing else is said. The list is never grouped by device.
struct ActivityRow: View {
    @Environment(Orb.self) private var orb
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still
    let e: Entry
    var selected = false
    var onSide = true
    @State private var hovering = false

    var body: some View {
        let kind = StampKind(state: e.state)
        VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(namedTitle(e.title))
                    .font(.sans(duo.uiSize, selected || kind == .asking || e.unread > 0 ? .semibold : .regular))
                    .foregroundStyle(Ink.fg)
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                trailing(kind)
            }
            subtitle(kind)
        }
        .padding(.horizontal, 10)
        .padding(.top, 7)
        .padding(.bottom, 8)
        .background(selected || hovering ? Ink.sunk : .clear, in: RoundedRectangle(cornerRadius: Metric.row))
        .contentShape(Rectangle())
        .onHover { inside in
            withAnimation(still ? nil : Motion.out(0.12)) { hovering = inside }
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(kind.word)
    }

    private var whereName: String {
        if !e.where.isEmpty { return e.where }
        if e.machine == orb.state.here { return device }
        return orb.machine(e.machine)?.name ?? ""
    }

    /// What the row says after the device: the question, the step or the failure; nil at rest.
    private func said(_ kind: StampKind) -> Text? {
        guard !e.detail.isEmpty else { return nil }
        switch kind {
        case .asking: return Text(verbatim: e.detail).foregroundStyle(Ink.ruptureInk)
        case .working: return Text(verbatim: e.detail).foregroundStyle(Ink.meta)
        case .failed: return Text(verbatim: "Failed: " + e.detail).foregroundStyle(Ink.failInk)
        default: return nil
        }
    }

    /// The device name, then what the conversation says; at rest, who started it when another
    /// agent did (`from mac · Better-orb`), else its folder. The line cross-fades in 150 ms when it
    /// changes.
    private func subtitle(_ kind: StampKind) -> some View {
        let name = whereName
        let sep = name.isEmpty ? "" : " · "
        var line = Text(verbatim: name).foregroundStyle(Ink.meta)
        if let what = said(kind) {
            line = line + Text(verbatim: sep).foregroundStyle(Ink.meta) + what
        } else if let from = e.from, !from.who.isEmpty {
            line = line + Text(verbatim: sep + "from " + from.who).foregroundStyle(Ink.meta)
        } else if !e.folder.isEmpty {
            line = line + Text(verbatim: sep + e.folder).foregroundStyle(Ink.meta)
        }
        return line
            .font(.sans(duo.smallSize))
            .lineLimit(1)
            .truncationMode(.tail)
            .contentTransition(.opacity)
            .animation(still ? nil : Motion.out(0.15), value: e.state + "|" + e.detail)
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
                .foregroundStyle(Ink.faint)
                .lineLimit(1)
                .fixedSize()
        }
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
/// activity first), split by sentence-case time labels. The order on screen never moves under a
/// hand (`HeldOrder`): it holds while a finger is down, while it scrolls, while the pointer is over
/// it or its filter has focus, and for 1.5 s after; then it takes the view's order at most once
/// every 2 s, rows sliding to their place in 180 ms and new rows fading in over 150 ms. A search
/// narrows the held order. Row contents (times, steps) stay live throughout.
struct ActivityList: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.accessibilityReduceMotion) private var still
    let query: String
    let machineFilter: String
    var onSide = true
    var hovering = false
    var focused = false
    var bottomInset: CGFloat = 0

    @State private var hold = OrderHold()
    @State private var handsDown = false
    @State private var deleting: Entry? = nil

    private var filtered: [Entry] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        return orb.home.entries.filter { e in
            (machineFilter.isEmpty || e.machine == machineFilter)
                && (q.isEmpty
                    || e.title.localizedCaseInsensitiveContains(q)
                    || e.where.localizedCaseInsensitiveContains(q)
                    || e.folder.localizedCaseInsensitiveContains(q)
                    || e.detail.localizedCaseInsensitiveContains(q))
        }
    }

    private var holding: Bool { handsDown || hovering || focused }

    /// Consecutive rows under one label; a label starts wherever the group changes.
    private func groups(_ rows: [Entry]) -> [(label: String, rows: [Entry])] {
        var out: [(label: String, rows: [Entry])] = []
        for e in rows {
            let label = timeGroup(e.modified, live: e.state == "working" || e.state == "asking")
            if let last = out.last, last.label == label {
                out[out.count - 1].rows.append(e)
            } else {
                out.append((label, [e]))
            }
        }
        return out
    }

    var body: some View {
        let rows = hold.arrange(filtered, key: \.key)
        let sections = groups(rows)
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 1) {
                if orb.home.machines.isEmpty {
                    Text("Reading conversations…")
                        .font(.sans(13))
                        .foregroundStyle(Ink.faint)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 14)
                } else if rows.isEmpty && !query.isEmpty {
                    Text("Nothing matches")
                        .font(.sans(13))
                        .foregroundStyle(Ink.faint)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 14)
                }
                ForEach(Array(sections.enumerated()), id: \.offset) { _, section in
                    Text(section.label)
                        .font(.sans(12.5))
                        .foregroundStyle(Ink.faint)
                        .padding(.horizontal, 8)
                        .padding(.top, 10)
                        .padding(.bottom, 4)
                        .accessibilityAddTraits(.isHeader)
                    ForEach(section.rows) { e in
                        Button {
                            nav.openEntry(e, orb: orb)
                        } label: {
                            ActivityRow(e: e, selected: isSelected(e), onSide: onSide)
                        }
                        .buttonStyle(.press)
                        .contextMenu { menu(e) }
                        .transition(.opacity.animation(still ? nil : Motion.out(0.15)))
                    }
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
            Button { nav.openSetting(.machines) } label: {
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

/// The search field, with the device filter inside it.
struct FilterField: View {
    @Environment(Orb.self) private var orb
    @Binding var query: String
    @Binding var machineFilter: String
    var focus: FocusState<Bool>.Binding
    var onSide = true

    var body: some View {
        HStack(spacing: 8) {
            SearchIcon(color: Ink.faint, size: 14)
            TextField("", text: $query, prompt: Text("Search").foregroundStyle(Ink.faint))
                .font(.sans(14))
                .foregroundStyle(Ink.fg)
                .textFieldStyle(.plain)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .focused(focus)
            if !query.isEmpty {
                Button { query = "" } label: {
                    CloseIcon(color: Ink.meta, size: 10)
                        .frame(width: 26, height: 26)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Clear search")
            }
            if orb.home.machines.count > 1 {
                Menu {
                    Button {
                        machineFilter = ""
                    } label: {
                        Label("All devices", systemImage: machineFilter.isEmpty ? "checkmark" : "")
                    }
                    Divider()
                    ForEach(orb.home.machines.sorted { a, b in a.here && !b.here }) { m in
                        Button {
                            machineFilter = m.id
                        } label: {
                            Label(m.here ? device : m.name, systemImage: machineFilter == m.id ? "checkmark" : "")
                        }
                    }
                } label: {
                    HStack(spacing: 5) {
                        Diamond(color: machineFilter.isEmpty ? Ink.faint : orb.hue(machineFilter), size: 8)
                        ChevronIcon(dir: .down, color: Ink.meta, size: 10)
                    }
                    .frame(width: 34, height: 30)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel("Filter by device")
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, 2)
        .frame(height: 36)
        .background(onSide ? Ink.onSide : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
    }
}

/// The wide layout's sidebar (iPad, iPhone Duo unfolded or in book posture): the wordmark with search
/// and new conversation as square buttons, the activity list split by time (no navigation list), and
/// this device with the grid. The pane is `side` with no seam beside it.
struct DuoSidebar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    @State private var query = ""
    @State private var machineFilter = ""
    @State private var searching = false
    @State private var hovering = false
    @FocusState private var filtering: Bool

    var body: some View {
        let leadingPad: CGFloat = max(duo.isUnfoldedDuo ? 20 : 10, duo.topLeadingOcclusionInset)
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Button { nav.showHome() } label: {
                    Wordmark().frame(height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.press)
                Spacer(minLength: 0)
                Button {
                    searching.toggle()
                    filtering = searching
                    if !searching { query = ""; machineFilter = "" }
                } label: {
                    SquareIcon(on: searching) {
                        SearchIcon(color: searching ? Ink.fg : Ink.mute, size: 15)
                    }
                }
                .buttonStyle(.press)
                .keyboardShortcut("f", modifiers: .command)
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

            if searching {
                FilterField(query: $query, machineFilter: $machineFilter, focus: $filtering, onSide: true)
                    .padding(.bottom, 8)
            }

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

            ActivityList(query: query, machineFilter: machineFilter, onSide: true, hovering: hovering, focused: filtering)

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
        .onChange(of: filtering) { _, on in nav.sideSearching = on }
        // Opening a result puts the keyboard away; the filter stays for the next pick.
        .onChange(of: nav.tab) { _, _ in filtering = false }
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

/// The view's order as `HeldOrder` lets it show, for SwiftUI: told the true order and whether the
/// list is held, it publishes `shown` and asks again by itself when a held change may apply.
@MainActor @Observable final class OrderHold {
    private(set) var shown: [String] = []
    @ObservationIgnored private var order = HeldOrder<String>()
    @ObservationIgnored private var truth: [String] = []
    @ObservationIgnored private var holding = false
    @ObservationIgnored private var due: Task<Void, Never>? = nil

    func update(_ truth: [String], holding: Bool) {
        self.truth = truth
        self.holding = holding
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
