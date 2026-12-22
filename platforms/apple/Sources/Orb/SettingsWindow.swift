import OrbKit
import SwiftUI

/// A section of Settings (設定), in the order its nav lists them.
enum SettingsSection: CaseIterable, Hashable {
    case general, providers, usage, mitosis, plugins, mcp, shortcuts

    var kanji: String {
        switch self {
        case .general: return "一般"
        case .providers: return "接続"
        case .usage: return "活動限界"
        case .plugins: return "拡張"
        case .mcp: return "連携"
        case .mitosis: return "同期"
        case .shortcuts: return "鍵盤"
        }
    }

    var name: String {
        switch self {
        case .general: return "General"
        case .providers: return "Providers"
        case .usage: return "Usage"
        case .plugins: return "Plugins"
        case .mcp: return "MCP"
        case .mitosis: return "Mitosis"
        case .shortcuts: return "Shortcuts"
        }
    }

    /// The section's own page; the per-device ones open on `peer`.
    func page(peer: String) -> Setting {
        switch self {
        case .general: return .general
        case .providers: return .providers(peer: peer)
        case .usage: return .usage
        case .plugins: return .plugins(peer: peer)
        case .mcp: return .mcp(peer: peer)
        case .mitosis: return .mitosis
        case .shortcuts: return .shortcuts
        }
    }
}

/// A page of the settings window: a section's own page, or one opened from it.
enum Setting: Hashable {
    case general, usage, mitosis, shortcuts
    case providers(peer: String)
    case vendor(id: String, peer: String)
    case plugins(peer: String)
    case mcp(peer: String)
    case device(peer: String)
    case folder(peer: String, cwd: String)

    var section: SettingsSection {
        switch self {
        case .general: return .general
        case .usage: return .usage
        case .mitosis, .device, .folder: return .mitosis
        case .shortcuts: return .shortcuts
        case .providers, .vendor: return .providers
        case .plugins: return .plugins
        case .mcp: return .mcp
        }
    }
}

/// How a page sits in the settings sheet: its section's kanji, whether it was pushed (back), and
/// whether the sheet is the folded phone's, which draws the title smaller.
struct SettingsChrome: Equatable {
    var kanji: String
    var back: Bool
    var compact: Bool
}

private struct SettingsChromeKey: EnvironmentKey {
    static let defaultValue: SettingsChrome? = nil
}

extension EnvironmentValues {
    /// Set inside the settings sheet; screen headers draw the settings page header there.
    var settingsChrome: SettingsChrome? {
        get { self[SettingsChromeKey.self] }
        set { self[SettingsChromeKey.self] = newValue }
    }
}

/// Settings (設定): one sheet for every setting Orb has, presented as iOS presents its own (a form
/// sheet on wide screens, the full sheet on a folded phone). The sections list first and each
/// section pushes over it; a swipe from the left edge or back returns, a swipe down, ✕ or `esc`
/// closes.
struct SettingsWindow: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    @Environment(\.accessibilityReduceMotion) private var still

    @State private var fetched: [SettingsSection: Count] = [:]

    struct Count: Equatable {
        var text: String
        /// Something there needs you: drawn red.
        var alert = false
    }

    /// The device the per-device pages open on: the open conversation's, else the chosen target.
    private var peer: String {
        if let t = orb.tab(nav.tab), !t.peer.isEmpty { return t.peer }
        if let m = nav.target?.machine, !m.isEmpty { return m }
        return orb.state.here
    }

    private var pages: [Setting] { nav.settings ?? [] }

    var body: some View {
        ZStack {
            sectionList
                .accessibilityHidden(!pages.isEmpty)
            ForEach(Array(pages.enumerated()), id: \.offset) { i, p in
                pageView(p)
                    .environment(\.settingsChrome, SettingsChrome(kanji: p.section.kanji, back: true, compact: duo.mode.isCompact))
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Ink.settingsPage)
                    .edgeBack { nav.popSetting() }
                    .accessibilityHidden(i != pages.count - 1)
                    .transition(still ? .identity : .move(edge: .trailing))
                    .zIndex(Double(i + 1))
            }
        }
        .animation(still ? nil : Motion.drawer(0.28), value: pages.count)
        .background(Ink.settingsPage)
        .background {
            Button("") { nav.settings = nil }
                .keyboardShortcut(.cancelAction)
                .opacity(0)
                .accessibilityHidden(true)
        }
        // On wide screens a sheet as tall as its list, not the screen; a folded phone's is the full sheet.
        .frame(idealWidth: 600, idealHeight: 540)
        .presentationSizing(.fitted)
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
        .presentationBackground(Ink.settingsPage)
        .modelPanel(active: true)
        .task(id: "\(peer)|\(pages)") { await load() }
    }

    private var sectionList: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(alignment: .center) {
                    TitleCard(kanji: "設定", word: "Settings", size: duo.mode.isCompact ? 28 : 32, wordSize: 16, wordWeight: .medium)
                    Spacer(minLength: 8)
                    Button { nav.settings = nil } label: {
                        CloseIcon(color: Ink.mute, size: 12)
                            .frame(width: 34, height: 34)
                            .background(Ink.settingsKey, in: Circle())
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel("Close settings")
                }
                .padding(.top, 18)
                .padding(.bottom, 16)
                VStack(spacing: Metric.gap) {
                    ForEach(SettingsSection.allCases, id: \.self) { navRow($0) }
                }
                .clipShape(RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
                version.padding(.top, 16).padding(.leading, 4)
            }
            .padding(.horizontal, Metric.margin + 4)
            .padding(.bottom, 24)
        }
        .scrollBounceBehavior(.basedOnSize)
    }

    // MARK: Parts

    /// A section in the list: its mark, its name, its count or state, a chevron.
    private func navRow(_ s: SettingsSection) -> some View {
        let c = count(s)
        return Button {
            selectionHaptic()
            nav.settings = [s.page(peer: peer)]
        } label: {
            HStack(spacing: 12) {
                SettingsGlyph(section: s, color: Ink.fg, size: 16)
                Text(s.name)
                    .font(.sans(15))
                    .foregroundStyle(Ink.fg)
                    .lineLimit(1)
                Spacer(minLength: 6)
                if let c {
                    Text(c.text)
                        .font(.mono(13))
                        .foregroundStyle(c.alert ? Ink.ruptureInk : Ink.meta)
                        .lineLimit(1)
                }
                ChevronIcon(dir: .right, color: Ink.faint, size: 11)
            }
            .padding(.horizontal, 16)
            .frame(height: 50)
            .background(Ink.settingsRow)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .accessibilityLabel(c.map { "\(s.name), \($0.text)" } ?? s.name)
    }

    private var version: some View {
        let v = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "dev"
        let latest = orb.state.latest
        let line = latest.isEmpty ? "Orb \(v)" : (orb.state.behind(v) ? "Orb \(v), \(latest) is out" : "Orb \(v), up to date")
        return Text(line).font(.mono(12)).foregroundStyle(Ink.faint).lineLimit(1)
    }

    @ViewBuilder private func pageView(_ p: Setting) -> some View {
        switch p {
        case .general: GeneralPage(peer: peer)
        case .usage: UsagePage()
        case .mitosis: MitosisScreenView()
        case .shortcuts: ShortcutsPage()
        case .providers(let peer): ProvidersScreenView(peer: peer)
        case .vendor(let id, let peer): VendorScreenView(id: id, peer: peer)
        case .plugins(let peer): PluginsScreenView(peer: peer)
        case .mcp(let peer): MCPScreenView(initialPeer: peer)
        case .device(let peer): DeviceScreenView(peer: peer)
        case .folder(let peer, let cwd): FolderScreenView(peer: peer, cwd: cwd)
        }
    }

    /// The count or state beside a section: ready providers, the plan window used, devices, plugins
    /// on, MCP servers (red while some wait for sign-in), Mitosis when it is down.
    private func count(_ s: SettingsSection) -> Count? {
        switch s {
        case .usage:
            guard let meter = orb.meter(orb.usageTab(nav.tab, on: peer)) else { return nil }
            guard let o = Orbit.windows(meter.plan).first else { return Count(text: dollars(meter.spent)) }
            return Count(text: "\(Int((o.used * 100).rounded()))%")
        case .mitosis:
            // The devices, red while one is behind; `off` while Mitosis is down.
            guard orb.state.up else { return Count(text: "off", alert: true) }
            let ms = orb.home.machines
            guard !ms.isEmpty else { return nil }
            return Count(text: "\(ms.count)", alert: ms.contains { $0.connected && orb.state.behind($0.version) })
        default:
            return fetched[s]
        }
    }

    private func load() async {
        let p = peer
        async let providers = try? orb.ask("providers", ["machine": p], as: [Provider].self)
        async let plugins = try? orb.ask("plugins", ["machine": p], as: [Plugin].self)
        async let mcp = try? orb.ask("mcp", ["machine": p], as: MCPListReply.self)
        if let list = await providers {
            let ready = list.filter(\.ready).count
            fetched[.providers] = Count(text: "\(ready)", alert: ready == 0)
        }
        if let list = await plugins {
            fetched[.plugins] = Count(text: "\(list.filter(\.on).count)")
        }
        if let reply = await mcp {
            let waiting = reply.servers.filter { $0.enabled && $0.oauth && !$0.signed_in }.count
            fetched[.mcp] = waiting > 0
                ? Count(text: "\(waiting)", alert: true)
                : (reply.servers.isEmpty ? nil : Count(text: "\(reply.servers.count)"))
        }
    }
}

// MARK: - Pages

/// General (一般): the theme, and the model and reasoning new conversations start with.
private struct GeneralPage: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String
    @State private var note = ""

    var body: some View {
        let def = orb.defaults[peer]
        let whereName = peer == orb.state.here ? device : (orb.machine(peer)?.name ?? "this device")
        VStack(spacing: 0) {
            ScreenHeader(title: "General", back: { nav.popSetting() })
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    SettingsGroup("appearance") {
                        SettingsRow("Theme") {
                            SegmentedKeys(options: AppTheme.allCases.map(\.rawValue), selected: nav.theme.rawValue) { raw in
                                if let theme = AppTheme(rawValue: raw) { nav.setTheme(theme, orb: orb) }
                            }
                        }
                    }
                    SettingsGroup("new conversations on \(whereName)") {
                        SettingsRow("Model") {
                            Button {
                                if let def, !def.models.isEmpty { nav.openModel(def, from: .general) } else { nav.openSetting(.providers(peer: peer)) }
                            } label: {
                                DropdownKey(value: def?.modelName.isEmpty == false ? def!.modelName : "none")
                            }
                            .buttonStyle(.press)
                            .modelPopover(.general)
                        }
                        if let def, !def.levels.isEmpty {
                            SettingsRow("Reasoning") {
                                SegmentedKeys(options: def.levels, selected: def.thinking) { level in
                                    Task {
                                        do {
                                            try await orb.makeDefault(peer: peer, model: def.model, level: level)
                                            note = ""
                                        } catch { note = error.localizedDescription }
                                    }
                                }
                            }
                        }
                    }
                    if !note.isEmpty {
                        Text(note).font(.mono(12)).foregroundStyle(Ink.failInk)
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .task(id: peer) { await orb.readDefault(peer: peer) }
    }
}

/// Usage (活動限界), the same orbits and numerals as the Usage pane.
private struct UsagePage: View {
    @Environment(Nav.self) private var nav

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(title: "Usage", back: { nav.popSetting() })
            UsageView(sheet: true)
        }
    }
}

/// Every device in the group, first in Mitosis (同期): its sessions and version, an update key when
/// it is behind; a paired computer opens its folders, and its menu holds the rest.
struct DevicesGroup: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @State private var updating: [String: String] = [:]
    @State private var forgetting: Machine? = nil

    var body: some View {
        SettingsGroup("devices") {
            ForEach(orb.home.machines) { row($0) }
        }
        .confirmationDialog(
            "Forget \(forgetting?.name ?? "this device")?",
            isPresented: Binding(get: { forgetting != nil }, set: { if !$0 { forgetting = nil } }),
            presenting: forgetting
        ) { m in
            Button("Forget \(m.name)", role: .destructive) {
                orb.send("forget", ["machine": m.id])
                forgetting = nil
            }
            Button("Cancel", role: .cancel) { forgetting = nil }
        } message: { _ in
            Text("It loses access to \(device); pairing again requires a new code.")
        }
    }

    private func row(_ m: Machine) -> some View {
        let opens = m.launch && !m.here
        let shortID = String(m.id.split(separator: ":").last?.prefix(6) ?? "")
        let sub = m.here
            ? dotted("this device", m.version.isEmpty ? "" : "orb " + m.version)
            : dotted(
                m.connected ? "\(m.running.count) session\(m.running.count == 1 ? "" : "s")" : "disconnected",
                shortID,
                m.version.isEmpty ? "" : "orb " + m.version
            )
        return HStack(spacing: 12) {
            WherePip(hue: m.hue, fallback: m.connected || m.here ? Ink.fg : Ink.faint, size: 8)
            VStack(alignment: .leading, spacing: 2) {
                Text(m.here ? device : m.name)
                    .font(.sans(14))
                    .foregroundStyle(m.connected || m.here ? Ink.fg : Ink.meta)
                    .lineLimit(1)
                Text(sub).font(.mono(12)).foregroundStyle(Ink.meta).lineLimit(1)
                if let note = updating[m.id], !note.isEmpty {
                    Text(note).font(.mono(12)).foregroundStyle(Ink.mute).lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            if m.connected && orb.state.behind(m.version) && updating[m.id] == nil {
                Button {
                    updating[m.id] = "updating to \(orb.state.latest)…"
                    Task {
                        do { updating[m.id] = try await orb.ask("update", ["machine": m.id], as: String.self) }
                        catch { updating[m.id] = error.localizedDescription }
                    }
                } label: {
                    DropdownKey(value: "update", chevron: false, ink: Ink.ruptureInk)
                }
                .buttonStyle(.press)
            }
            if opens {
                ChevronIcon(dir: .right, color: Ink.faint, size: 11)
            }
            Menu {
                if opens { Button("Browse folders") { nav.openSetting(.device(peer: m.id)) } }
                Button("Files") { nav.openRoute(.files(peer: m.id, path: "")) }
                Button("Terminal") { nav.openRoute(.terminal(peer: m.id, cwd: "", label: m.here ? device : m.name)) }
                Button("Providers") { nav.openSetting(.providers(peer: m.id)) }
                Button("Plugins") { nav.openSetting(.plugins(peer: m.id)) }
                Button("MCP") { nav.openSetting(.mcp(peer: m.id)) }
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
                    Divider()
                    Button("Forget device…", role: .destructive) { forgetting = m }
                }
            } label: {
                MoreIcon(color: Ink.meta, size: 16).frame(width: 32, height: 40).contentShape(Rectangle())
            }
            .accessibilityLabel("\(m.here ? device : m.name) menu")
        }
        .settingsRow()
        .contentShape(Rectangle())
        .onTapGesture {
            if opens {
                selectionHaptic()
                nav.openSetting(.device(peer: m.id))
            }
        }
    }
}

/// Shortcuts (鍵盤): every key Orb answers to with a hardware keyboard, by where it works.
private struct ShortcutsPage: View {
    @Environment(Nav.self) private var nav

    private static let groups: [(String, [(String, [String])])] = [
        ("anywhere", [
            ("New conversation", ["⌘N"]),
            ("Overview", ["⌘O"]),
            ("Message box", ["⌘L"]),
            ("Model", ["⌘M"]),
            ("Terminal", ["⌘J"]),
            ("Back", ["⌘W"]),
            ("Settings", ["⌘,"]),
            ("Stop the turn", ["⌘."]),
            ("Search conversations", ["⌘K"]),
        ]),
        ("new conversation", [
            ("Next stop on the route", ["⇥"]),
        ]),
        ("overview", [
            ("Move", ["↑", "↓"]),
            ("Open", ["⏎"]),
            ("Open the one that asks", ["a"]),
            ("Filter", ["/"]),
            ("Close", ["esc"]),
        ]),
        ("questions", [
            ("Pick an answer", ["1–9"]),
            ("Type a reply", ["⇥"]),
            ("Answer later", ["esc"]),
        ]),
        ("files", [
            ("New file", ["⌘N"]),
            ("Save", ["⌘S"]),
            ("Indent, outdent", ["⇥", "⇧⇥"]),
        ]),
    ]

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(title: "Shortcuts", sub: "With a hardware keyboard", back: { nav.popSetting() })
            ScrollView {
                VStack(alignment: .leading, spacing: 22) {
                    ForEach(Self.groups, id: \.0) { caption, rows in
                        SettingsGroup(caption) {
                            ForEach(rows, id: \.0) { label, keys in
                                SettingsRow(label) {
                                    HStack(spacing: 4) {
                                        ForEach(keys, id: \.self) { KeyCap(glyph: $0, fill: Ink.settingsKey, ink: Ink.mute) }
                                    }
                                }
                            }
                        }
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
    }
}

// MARK: - Controls

/// Settings rows under a lowercase caption: each row on the row fill, 2 apart, the group rounded
/// as iOS rounds its grouped lists.
struct SettingsGroup<Content: View>: View {
    var caption = ""
    @ViewBuilder var content: () -> Content

    init(_ caption: String = "", @ViewBuilder content: @escaping () -> Content) {
        self.caption = caption
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !caption.isEmpty {
                Caps(caption, color: Ink.faint).padding(.leading, 2)
            }
            VStack(spacing: Metric.gap) { content() }
                .clipShape(RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One settings row: the label in Orb Sans 14, an optional line under it, the control at the end.
struct SettingsRow<Control: View>: View {
    let label: String
    var note = ""
    @ViewBuilder var control: () -> Control

    init(_ label: String, note: String = "", @ViewBuilder control: @escaping () -> Control = { EmptyView() }) {
        self.label = label
        self.note = note
        self.control = control
    }

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(label).font(.sans(14)).foregroundStyle(Ink.fg).lineLimit(1)
                if !note.isEmpty {
                    Text(note).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(3)
                }
            }
            .layoutPriority(1)
            Spacer(minLength: 8)
            control()
        }
        .settingsRow()
    }
}

extension View {
    /// A row in a settings group: on the row fill, 48 tall at least, 14 in from each side.
    func settingsRow() -> some View {
        padding(.horizontal, 14)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
            .background(Ink.settingsRow)
    }
}

/// A few choices as keys in Term Curly: the chosen one filled `fg`. `bare` drops the well under
/// them; when they outgrow the row they scroll sideways.
struct SegmentedKeys: View {
    let options: [String]
    let selected: String
    var bare = false
    let pick: (String) -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            keys
            ScrollViewReader { proxy in
                ScrollView(.horizontal, showsIndicators: false) { keys }
                    .onAppear { proxy.scrollTo(selected, anchor: .center) }
                    .onChange(of: selected) { withAnimation(.snappy) { proxy.scrollTo(selected, anchor: .center) } }
            }
        }
    }

    private var keys: some View {
        HStack(spacing: 0) {
            ForEach(options, id: \.self) { option in
                let on = option == selected
                Button {
                    selectionHaptic()
                    if !on { pick(option) }
                } label: {
                    Text(option)
                        .font(.mono(12.5))
                        .foregroundStyle(on ? Ink.panel : Ink.meta)
                        .lineLimit(1)
                        .fixedSize()
                        .padding(.horizontal, bare ? 8 : 9)
                        .frame(minHeight: 26)
                        .background(on ? Ink.fg : .clear, in: RoundedRectangle(cornerRadius: Metric.choice))
                        .frame(minHeight: 36)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(.horizontal, bare ? 0 : 2)
        .background(bare ? .clear : Ink.settingsKey, in: RoundedRectangle(cornerRadius: Metric.row))
        .frame(minHeight: 30)
    }
}

/// A key that opens a choice: its value in Term Curly on the key fill, a chevron after it.
struct DropdownKey: View {
    let value: String
    var chevron = true
    var ink: Color = Ink.fg

    var body: some View {
        HStack(spacing: 8) {
            Text(value)
                .font(.mono(12.5))
                .foregroundStyle(ink)
                .lineLimit(1)
                .truncationMode(.middle)
            if chevron {
                ChevronIcon(dir: .down, color: Ink.meta, size: 10)
            }
        }
        .padding(.horizontal, 10)
        .frame(minHeight: 30)
        .background(Ink.settingsKey, in: RoundedRectangle(cornerRadius: Metric.row))
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }
}

/// The system switch, tinted `fg`.
struct SettingSwitch: View {
    let on: Bool
    var label = ""
    let flip: () -> Void

    var body: some View {
        Toggle(label, isOn: Binding(get: { on }, set: { if $0 != on { flip() } }))
            .labelsHidden()
            .tint(Ink.fg)
    }
}

/// The 16px monoline mark of each settings section.
struct SettingsGlyph: View {
    let section: SettingsSection
    var color: Color = Ink.meta
    var size: CGFloat = 16

    var body: some View {
        Canvas { ctx, sz in
            let u = sz.width / 16
            func p(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: x * u, y: y * u) }
            func r(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat) -> CGRect { CGRect(x: x * u, y: y * u, width: w * u, height: h * u) }
            let corner = CGSize(width: 1.2 * u, height: 1.2 * u)
            let style = StrokeStyle(lineWidth: max(1.15, 1.25 * u), lineCap: .round, lineJoin: .round)
            var path = Path()
            var solid = Path()
            switch section {
            case .general:
                path.addEllipse(in: r(5.25, 5.25, 5.5, 5.5))
                for i in 0..<8 {
                    let a = Double(i) * .pi / 4
                    path.move(to: p(8 + 4.9 * cos(a), 8 + 4.9 * sin(a)))
                    path.addLine(to: p(8 + 6.7 * cos(a), 8 + 6.7 * sin(a)))
                }
            case .providers:
                path.addRoundedRect(in: r(1.75, 2.25, 12.5, 4.75), cornerSize: corner)
                path.addRoundedRect(in: r(1.75, 9, 12.5, 4.75), cornerSize: corner)
                path.move(to: p(4.5, 4.6)); path.addLine(to: p(5.5, 4.6))
                path.move(to: p(4.5, 11.4)); path.addLine(to: p(5.5, 11.4))
            case .usage:
                path.addEllipse(in: r(1.25, 4.75, 13.5, 6.5))
                solid.addEllipse(in: r(10.6, 3.6, 3, 3))
            case .plugins:
                path.addRoundedRect(in: r(1.75, 1.75, 5.25, 5.25), cornerSize: corner)
                path.addRoundedRect(in: r(9, 1.75, 5.25, 5.25), cornerSize: corner)
                path.addRoundedRect(in: r(1.75, 9, 5.25, 5.25), cornerSize: corner)
                solid.addRoundedRect(in: r(9, 9, 5.25, 5.25), cornerSize: corner)
            case .mcp:
                for c in [CGPoint(x: 5.9, y: 10.1), CGPoint(x: 10.1, y: 5.9)] {
                    path.addPath(
                        Path(roundedRect: CGRect(x: -3.9 * u, y: -2 * u, width: 7.8 * u, height: 4 * u), cornerRadius: 2 * u)
                            .applying(CGAffineTransform(rotationAngle: -.pi / 4).concatenating(CGAffineTransform(translationX: c.x * u, y: c.y * u)))
                    )
                }
            case .mitosis:
                path.addEllipse(in: r(1.25, 4.25, 7.5, 7.5))
                path.addEllipse(in: r(7.25, 4.25, 7.5, 7.5))
            case .shortcuts:
                path.addRoundedRect(in: r(1.25, 3.5, 13.5, 9), cornerSize: corner)
                for x in [4.0, 6.67, 9.33, 12.0] {
                    path.move(to: p(x - 0.3, 6.6)); path.addLine(to: p(x + 0.3, 6.6))
                }
                path.move(to: p(5, 9.6)); path.addLine(to: p(11, 9.6))
            }
            ctx.stroke(path, with: .color(color), style: style)
            ctx.fill(solid, with: .color(color))
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}
