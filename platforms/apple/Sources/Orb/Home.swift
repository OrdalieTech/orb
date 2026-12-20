import OrbKit
import SwiftUI

/// Home. On a phone it is the activity list (search and new at the top, this device and the grid
/// at the bottom), with the route and the composer at the bottom starting a new conversation; on
/// wide layouts the list lives in the sidebar and Home is the New conversation page (新規): the
/// title card, the route of stops and the composer, all centred. In tabletop the list (or Overview,
/// or Usage) reads above the hinge and the route and composer act below it.
struct HomeView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    @State private var query = ""
    @State private var machineFilter = ""
    @State private var searching = false
    @State private var stop = 0
    /// Set once ⇥ moves through the route, so its focus shows only for keyboard use.
    @State private var keyed = false
    @FocusState private var filtering: Bool

    private var targetPeerID: String {
        if let t = nav.target, !t.machine.isEmpty { return t.machine }
        return orb.state.here
    }

    var body: some View {
        Group {
            if duo.mode.showsSidebar {
                newPage
            } else if case .tabletopSplit(let topH, let gap) = duo.mode {
                VStack(spacing: 0) {
                    VStack(spacing: 0) {
                        if nav.usage {
                            UsageView()
                        } else if nav.overview {
                            OverviewView()
                        } else {
                            phoneBar
                            if searching {
                                FilterField(query: $query, machineFilter: $machineFilter, focus: $filtering, onSide: false)
                                    .padding(.horizontal, Metric.margin)
                                    .padding(.bottom, 8)
                            }
                            ActivityList(query: query, machineFilter: machineFilter, onSide: false, focused: filtering)
                                .padding(.horizontal, 8)
                            SideFooter()
                                .padding(.horizontal, 8)
                        }
                    }
                    .frame(height: max(120, topH))
                    Color.clear.frame(height: gap)
                    VStack(spacing: 8) {
                        if !orb.state.tabs.isEmpty { TabletopWindowStrip() }
                        Spacer(minLength: 0)
                        RouteBar(compact: true, stop: $stop, focused: keyed)
                            .padding(.horizontal, Metric.margin)
                        composer(compact: true)
                            .padding(.horizontal, 10)
                            .padding(.bottom, 10)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            } else {
                phoneHome
            }
        }
        .background(Ink.panel)
        // Opening a result ends the search: the keyboard goes away and the list comes back whole.
        .onChange(of: nav.tab) { _, tab in
            guard tab != nil, searching else { return }
            filtering = false
            searching = false
            query = ""
            machineFilter = ""
        }
        .task(id: "\(orb.state.up)|\(targetPeerID)") {
            if orb.state.up { await orb.readDefault(peer: targetPeerID) }
        }
    }

    // MARK: Phone

    private var phoneHome: some View {
        VStack(spacing: 0) {
            phoneBar
            if searching {
                FilterField(query: $query, machineFilter: $machineFilter, focus: $filtering, onSide: false)
                    .padding(.horizontal, Metric.margin)
                    .padding(.bottom, 8)
            }
            HomeNotices(target: targetPeerID)
                .padding(.horizontal, Metric.margin)
            ActivityList(query: query, machineFilter: machineFilter, onSide: false, focused: filtering)
                .padding(.horizontal, 8)
            // Searching gives the results the whole height above the keyboard; the footer, route and
            // composer come back when the search closes.
            if !searching {
                // The Duo's trailing rail already holds Overview and the menu.
                SideFooter(grid: !duo.hasTrailingHardwareRail)
                    .padding(.horizontal, 8)
                VStack(spacing: 12) {
                    RouteBar(compact: true, stop: $stop, focused: keyed)
                        .padding(.horizontal, 6)
                    composer(compact: duo.mode == .compactLandscape)
                }
                .padding(.horizontal, 10)
                .padding(.top, 10)
                .padding(.bottom, duo.hasTrailingHardwareRail ? 16 : (duo.keyboardVisible ? 8 : max(14, duo.safeAreaInsets.bottom)))
            }
        }
    }

    /// The phone's top line: the wordmark, then search and new conversation as square buttons.
    private var phoneBar: some View {
        HStack(spacing: 8) {
            Wordmark()
                .padding(.leading, max(Metric.margin, duo.topLeadingOcclusionInset + 8))
            Spacer(minLength: 0)
            Button {
                searching.toggle()
                filtering = searching
                if !searching { query = ""; machineFilter = "" }
            } label: {
                SquareIcon(on: searching, size: 36) {
                    SearchIcon(color: searching ? Ink.fg : Ink.mute, size: 16)
                }
            }
            .buttonStyle(.press)
            .accessibilityLabel("Search")
            // The Duo's rail already carries New conversation.
            if !duo.hasTrailingHardwareRail {
                Button {
                    nav.requestFocus(for: "")
                } label: {
                    SquareIcon(size: 36) {
                        PlusIcon(color: Ink.mute, size: 16)
                    }
                }
                .buttonStyle(.press)
                .accessibilityLabel("New conversation")
            }
        }
        .padding(.trailing, max(10, duo.topTrailingOcclusionInset + 8))
        .frame(height: 56)
    }

    // MARK: Wide

    private var newPage: some View {
        GeometryReader { geo in
            ScrollView {
                VStack(spacing: 30) {
                    TitleCard(kanji: "新規", word: "New conversation", size: 56, wordSize: 16, wordColor: Ink.meta, wordWeight: .regular)
                    RouteBar(compact: false, stop: $stop, focused: keyed)
                        .frame(maxWidth: 600)
                    composer(compact: false)
                        .frame(maxWidth: 700)
                    HomeNotices(target: targetPeerID)
                        .frame(maxWidth: 700)
                }
                .padding(.horizontal, duo.stageHPad)
                .padding(.bottom, 60)
                .frame(maxWidth: .infinity, minHeight: geo.size.height)
            }
            .scrollBounceBehavior(.basedOnSize)
            .scrollDismissesKeyboard(.interactively)
        }
    }

    private func composer(compact: Bool) -> some View {
        PromptBox(
            tab: nil,
            placeholder: "Message, or / for commands",
            compact: compact,
            onSend: { sendFromHome($0) },
            nextStop: {
                // The first ⇥ shows the focus on the current stop; the next ones move it.
                if !keyed {
                    keyed = true
                    return
                }
                stop = (stop + 1) % max(RouteBar.stopCount(orb: orb, peer: targetPeerID), 1)
            }
        )
    }

    private func sendFromHome(_ text: String) {
        let target = nav.target
        Task {
            do {
                let outcome: Outcome
                if let target, !text.hasPrefix("/") {
                    outcome = try await orb.ask("start", ["machine": target.machine, "cwd": target.cwd, "text": text], as: Outcome.self)
                } else {
                    outcome = try await orb.ask("send", ["tab": "", "text": text], as: Outcome.self)
                }
                nav.apply(outcome, orb: orb)
            } catch {
                if nav.drafts["", default: ""].trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    nav.drafts[""] = text
                }
            }
        }
    }
}

/// What Home says besides the list: the embedded Linux booting, an Orb launching, no model yet,
/// no paired device.
struct HomeNotices: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let target: String
    @State private var dismissed = false

    private var noModel: Bool {
        guard !dismissed, orb.state.up, let t = orb.defaults[target] else { return false }
        return t.models.isEmpty && !orb.state.tabs.contains { !$0.models.isEmpty }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !orb.linuxStatus.isEmpty {
                let failed = orb.linuxStatus.localizedCaseInsensitiveContains("failed") || orb.linuxStatus.localizedCaseInsensitiveContains("unavailable")
                Text(orb.linuxStatus)
                    .font(.mono(12.5))
                    .foregroundStyle(failed ? Ink.failInk : Ink.faint)
                    .lineLimit(2)
            }
            if !orb.state.launching.isEmpty {
                let starting = orb.state.launching.hasPrefix("starting")
                Text(orb.state.launching)
                    .font(.sans(13))
                    .foregroundStyle(starting ? Ink.faint : Ink.failInk)
                    .lineLimit(2)
            }
            if noModel {
                VStack(alignment: .leading, spacing: 10) {
                    HStack {
                        Text("No model is ready on \(target == orb.state.here ? device : (orb.machine(target)?.name ?? "this device")).")
                            .font(.sans(14))
                            .foregroundStyle(Ink.mute)
                        Spacer(minLength: 0)
                        Button { dismissed = true } label: {
                            CloseIcon(color: Ink.meta, size: 10).frame(width: 30, height: 30).contentShape(Rectangle())
                        }
                        .buttonStyle(.press)
                        .accessibilityLabel("Hide")
                    }
                    HStack(spacing: Metric.gap) {
                        OrbButton(label: "Connect a provider", inverted: true) {
                            nav.openSetting(.providers(peer: target))
                        }
                        OrbButton(label: "Pair a device") {
                            nav.openSetting(.mitosis)
                        }
                    }
                }
                .padding(12)
                .surface(Metric.bubble)
            } else if orb.state.up && orb.home.machines.count == 1 {
                Button { nav.openSetting(.mitosis) } label: {
                    HStack(spacing: 8) {
                        Text("No paired devices").font(.sans(13)).foregroundStyle(Ink.faint)
                        Text("Pair").font(.sans(13, .medium)).foregroundStyle(Ink.mute)
                        ChevronIcon(dir: .right, color: Ink.meta, size: 11)
                    }
                    .frame(minHeight: 32)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The route of a new conversation, read like a hardware panel: device, folder, model and reasoning
/// as stops on one hairline that hops from ring to ring. Every structural mark shares one ink
/// (`faint`) and one 1pt stroke, and each hop stops 3pt short of the rings it joins instead of running
/// under them. Only values carry colour: the device's hue dot and the reasoning needle. The ⇥ focus
/// (amber fill and a tilted orbit) appears only once a keyboard has used ⇥, so touch never sees an
/// arbitrary highlighted stop.
struct RouteBar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.accessibilityReduceMotion) private var still
    var compact: Bool
    @Binding var stop: Int
    /// Whether ⇥ has moved through the stops; until then no stop is drawn as focused.
    var focused = false
    @State private var forgetting: Machine? = nil

    static func stopCount(orb: Orb, peer: String) -> Int {
        let levels = orb.defaults[peer]?.levels ?? []
        return levels.isEmpty ? 3 : 4
    }

    private var target: (machine: String, cwd: String) {
        if let t = nav.target, !t.machine.isEmpty { return t }
        return (orb.state.here, nav.target?.cwd ?? "")
    }

    private var machine: Machine? { orb.machine(target.machine) }
    private var isHere: Bool { target.machine == orb.state.here || machine?.here == true }
    private var deviceName: String { isHere ? device : (machine?.name ?? "device") }
    private var defaults: Tab? { orb.defaults[target.machine] }
    private var folderValue: String { base(target.cwd).isEmpty ? "default" : base(target.cwd) }
    private var modelValue: String {
        if let m = defaults?.shortModel, !m.isEmpty { return m }
        return defaults != nil ? "connect" : "model"
    }
    private var reasoningValue: String { (defaults?.thinking ?? "").isEmpty ? "default" : defaults!.thinking }

    /// Each stop's natural width: its caption or its value, whichever is wider.
    private var naturalWidths: [CGFloat] {
        let valueFont = NativeFont.sans(compact ? 14 : 14.5), captionFont = NativeFont.mono(12)
        var stops = [(deviceName, "device"), (folderValue, "folder"), (modelValue, "model")]
        if count == 4 { stops.append((reasoningValue, "reasoning")) }
        return stops.map { value, caption in
            let v = (value as NSString).size(withAttributes: [.font: valueFont]).width
            let c = (caption as NSString).size(withAttributes: [.font: captionFont]).width
            return ceil(max(v, c, Self.ringSize))
        }
    }

    /// One ink and one weight for every structural mark: the line, and the rings it breaks for.
    private static let ink = Ink.faint
    private static let ringSize: CGFloat = 14
    private static let gap: CGFloat = 3
    private static let lane: CGFloat = 22
    private static let labelHeight: CGFloat = 16
    /// The amber orbit around the focused ring; the line steps back to clear it.
    private static let orbit = CGSize(width: 32, height: 13)

    private var count: Int { (defaults?.levels ?? []).isEmpty ? 3 : 4 }
    private var focus: Int? { focused ? min(stop, count - 1) : nil }

    /// How high a hop rises over the length it draws: 5%, kept between 4 and 8.
    static func hopHeight(_ span: CGFloat) -> CGFloat { min(8, max(4, span * 0.05)) }

    /// The hops between ring centres, each stopping `gap` short of the rings (and of the focus orbit).
    private static func track(_ xs: [CGFloat], focus: Int?) -> Path {
        func clear(_ i: Int) -> CGFloat { (i == focus ? orbit.width : ringSize) / 2 + gap }
        let y = lane / 2
        var p = Path()
        for i in 0..<max(0, xs.count - 1) {
            let x0 = xs[i] + clear(i), x1 = xs[i + 1] - clear(i + 1)
            guard x1 > x0 else { continue }
            // A quadratic curve peaks at half its control point's offset.
            p.move(to: CGPoint(x: x0, y: y))
            p.addQuadCurve(to: CGPoint(x: x1, y: y), control: CGPoint(x: (x0 + x1) / 2, y: y - 2 * hopHeight(x1 - x0)))
        }
        return p
    }

    var body: some View {
        let levels = defaults?.levels ?? []
        let natural = naturalWidths
        RouteLayout(natural: natural) {
            deviceStop
            folderStop
            modelStop
            if !levels.isEmpty {
                reasoningStop(levels: levels)
            }
        }
        .background(alignment: .top) {
            Canvas { ctx, size in
                // The same placement the layout uses, so every hop meets its rings exactly.
                let xs = RouteLayout.frames(natural, in: size.width).map(\.midX)
                ctx.stroke(Self.track(xs, focus: focus), with: .color(Self.ink), style: StrokeStyle(lineWidth: 1, lineCap: .round))
            }
            .frame(height: Self.lane)
            .padding(.top, Self.labelHeight + 6)
            .allowsHitTesting(false)
        }
        .animation(still ? nil : Motion.out(0.12), value: focus)
        .confirmationDialog(
            "Forget \(forgetting?.name ?? "this device")?",
            isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            presenting: forgetting
        ) { m in
            Button("Forget \(m.name)", role: .destructive) {
                orb.send("forget", ["machine": m.id])
                if nav.target?.machine == m.id { nav.target = nil }
                forgetting = nil
            }
            Button("Cancel", role: .cancel) { forgetting = nil }
        } message: { _ in
            Text("It loses access to \(device); pairing again requires a new code.")
        }
    }

    /// A stop: its lowercase caption in Term Curly above, the ring on the line, the value in Orb Sans.
    private func column<Mark: View>(_ index: Int, value: String, caption: String, @ViewBuilder mark: () -> Mark) -> some View {
        VStack(spacing: 6) {
            Text(caption)
                .font(.mono(12))
                .foregroundStyle(Ink.faint)
                .lineLimit(1)
                .frame(height: Self.labelHeight)
            mark()
                .frame(height: Self.lane)
            Text(value)
                .font(.sans(compact ? 14 : 14.5))
                .foregroundStyle(Ink.fg)
                .lineLimit(1)
        }
        .contentShape(Rectangle())
    }

    /// A stop's mark: a ring in the line's ink and weight, holding what the stop says. The focused
    /// one fills amber inside an amber orbit of the same weight.
    private func ring<Inner: View>(_ index: Int, @ViewBuilder _ inner: () -> Inner) -> some View {
        let on = focus == index
        return ZStack {
            Circle().fill(on ? Ink.amber : .clear)
            Circle().strokeBorder(on ? Ink.amber : Self.ink, lineWidth: 1)
            inner()
        }
        .frame(width: Self.ringSize, height: Self.ringSize)
        .background {
            if on {
                Ellipse()
                    .stroke(Ink.amber, lineWidth: 1)
                    .frame(width: Self.orbit.width, height: Self.orbit.height)
                    .rotationEffect(.degrees(-20))
                    .transition(.opacity.combined(with: .scale(scale: 0.8)))
            }
        }
    }

    private var deviceStop: some View {
        Menu {
            Button(device) {
                stop = 0
                nav.target = nil
                Task { await orb.readDefault(peer: orb.state.here) }
            }
            ForEach(orb.home.machines.filter { !$0.here && $0.launch }) { m in
                Button(m.name) {
                    stop = 0
                    nav.target = (m.id, "")
                    Task { await orb.readDefault(peer: m.id) }
                }
            }
            let running = orb.home.machines.flatMap { m in m.running.map { (m, $0) } }
            if !running.isEmpty {
                Section("Running") {
                    ForEach(running, id: \.1.instance) { _, r in
                        Button(r.label) { nav.openKey("i:" + r.instance, orb: orb) }
                    }
                }
            }
            Divider()
            Menu(deviceName) { manage }
            Button("Pair a device") { nav.openSetting(.mitosis) }
        } label: {
            column(0, value: deviceName, caption: "device") {
                ring(0) {
                    Circle()
                        .fill(focus == 0 ? Ink.onAmber : isHere ? Ink.fg : orb.hue(target.machine))
                        .frame(width: 4, height: 4)
                }
            }
        }
        .accessibilityLabel("Device, \(deviceName)")
    }

    @ViewBuilder private var manage: some View {
        let peer = target.machine
        if !isHere, machine?.launch == true {
            Button("Browse folders") { nav.openSetting(.device(peer: peer)) }
        }
        Button("Files") { nav.openRoute(.files(peer: peer, path: target.cwd)) }
        Button("Terminal") { nav.openRoute(.terminal(peer: peer, cwd: target.cwd, label: deviceName)) }
        Button("Providers & accounts") { nav.openSetting(.providers(peer: peer)) }
        Button("Plugins") { nav.openSetting(.plugins(peer: peer)) }
        Button("MCP") { nav.openSetting(.mcp(peer: peer)) }
        if let m = machine {
            Menu("Color") {
                Button("Auto") { orb.send("hue", ["machine": m.id, "hue": 0]) }
                Divider()
                ForEach(Array(Ink.hueNames.enumerated()), id: \.offset) { idx, cname in
                    Button(cname) { orb.send("hue", ["machine": m.id, "hue": idx + 1]) }
                }
            }
            if !m.here {
                Button("Rename…") {
                    nav.renaming = RenamePrompt(title: m.name) { newName in
                        orb.send("rename", ["machine": m.id, "name": newName])
                    }
                }
                Button("Forget device…", role: .destructive) { forgetting = m }
            }
        }
    }

    private var folderStop: some View {
        let folders = machine?.folders ?? []
        let name = folderValue
        return Menu {
            Button("default folder") {
                stop = 1
                if isHere { nav.target = nil } else { nav.target = (target.machine, "") }
            }
            ForEach(folders.prefix(12), id: \.cwd) { f in
                Button(base(f.cwd).isEmpty ? f.cwd : base(f.cwd)) {
                    stop = 1
                    nav.target = (target.machine, f.cwd)
                }
            }
            if !isHere, machine?.launch == true {
                Button("Browse folders…") { nav.openSetting(.device(peer: target.machine)) }
            }
        } label: {
            column(1, value: name, caption: "folder") { ring(1) { EmptyView() } }
        }
        .accessibilityLabel("Folder, \(name)")
    }

    private var modelStop: some View {
        let t = defaults
        let name = modelValue
        return Button {
            stop = 2
            if let t, !t.models.isEmpty {
                nav.openModel(t, from: .route)
            } else {
                nav.openSetting(.providers(peer: target.machine))
            }
        } label: {
            column(2, value: name, caption: "model") { ring(2) { EmptyView() } }
        }
        .buttonStyle(.press)
        .modelPopover(.route)
        .accessibilityLabel("Model, \(name)")
    }

    private func reasoningStop(levels: [String]) -> some View {
        let t = defaults
        let current = t?.thinking ?? ""
        return Menu {
            ForEach(levels, id: \.self) { level in
                Button {
                    stop = 3
                    guard let t, !t.model.isEmpty else { return }
                    Task { try? await orb.makeDefault(peer: target.machine, model: t.model, level: level) }
                } label: {
                    Label(level, systemImage: level == current ? "checkmark" : "")
                }
            }
        } label: {
            column(3, value: reasoningValue, caption: "reasoning") {
                ring(3) {
                    if let i = levels.firstIndex(of: current) {
                        Needle(fraction: levels.count > 1 ? CGFloat(i) / CGFloat(levels.count - 1) : 1)
                            .stroke(focus == 3 ? Ink.onAmber : Ink.fg, style: StrokeStyle(lineWidth: 1.25, lineCap: .round))
                            .animation(still ? nil : Motion.out(0.2), value: i)
                    }
                }
            }
        }
        .accessibilityLabel("Reasoning, \(current)")
    }

    /// The reasoning ring reads like a small encoder: a needle swept over 270 degrees, from 7:30 at
    /// the lowest level to 4:30 at the highest.
    private struct Needle: Shape {
        var fraction: CGFloat
        var animatableData: CGFloat {
            get { fraction }
            set { fraction = newValue }
        }

        func path(in rect: CGRect) -> Path {
            let c = CGPoint(x: rect.midX, y: rect.midY)
            let a = Angle.degrees(135 + 270 * Double(fraction)).radians
            let len = rect.width / 2 - 2.5
            var p = Path()
            p.move(to: c)
            p.addLine(to: CGPoint(x: c.x + cos(a) * len, y: c.y + sin(a) * len))
            return p
        }
    }
}

/// Lays the route's stops on an equal pitch while every stop fits its share of the width. Otherwise
/// each stop takes its natural width and the gaps share what is left, at least 12; when even that
/// overflows, the model gives way first (cut at its end), then the folder, then the device. The
/// line draws from the same frames, so it always meets the rings.
private struct RouteLayout: Layout {
    let natural: [CGFloat]
    static let minGap: CGFloat = 12
    static let minWidth: CGFloat = 56

    /// Each stop's slot across `width`: its left edge and width; the ring sits at its middle.
    static func frames(_ natural: [CGFloat], in width: CGFloat) -> [(minX: CGFloat, width: CGFloat, midX: CGFloat)] {
        let n = natural.count
        guard n > 0, width > 0 else { return [] }
        let pitch = width / CGFloat(n)
        if natural.allSatisfy({ $0 <= pitch }) {
            return (0..<n).map { i in (pitch * CGFloat(i), pitch, pitch * (CGFloat(i) + 0.5)) }
        }
        var w = natural
        var over = w.reduce(0, +) + minGap * CGFloat(n - 1) - width
        for i in [2, 1, 0, 3] where i < n && over > 0 {
            let give = min(over, max(0, w[i] - minWidth))
            w[i] -= give
            over -= give
        }
        let gap = n > 1 ? max(minGap, (width - w.reduce(0, +)) / CGFloat(n - 1)) : 0
        var x: CGFloat = 0
        return w.map { wi in
            defer { x += wi + gap }
            return (x, wi, x + wi / 2)
        }
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? natural.reduce(0, +) + Self.minGap * CGFloat(max(0, natural.count - 1))
        let slots = Self.frames(natural, in: width)
        let height = zip(subviews, slots).map { s, f in s.sizeThatFits(ProposedViewSize(width: f.width, height: nil)).height }.max() ?? 0
        return CGSize(width: width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (s, f) in zip(subviews, Self.frames(natural, in: bounds.width)) {
            s.place(at: CGPoint(x: bounds.minX + f.midX, y: bounds.minY), anchor: .top, proposal: ProposedViewSize(width: f.width, height: nil))
        }
    }
}
