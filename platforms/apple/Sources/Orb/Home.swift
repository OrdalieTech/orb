import OrbKit
import SwiftUI

/// Home screen matching Android's Home.kt:
/// - Linux setup notice (while Alpine boots)
/// - MAGI machine card grid (`this iPhone` first + paired peers + `+ pair`)
/// - Folder filter chips for selected machine
/// - Welcome onboarding card when no model is ready
/// - Unified threads list across all machines (questions & unread first, live indicator)
/// - PromptBox targeting this iPhone or any paired machine/folder
struct HomeView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    @State private var selectedMachine = ""
    @State private var selectedFolder = ""
    @State private var onboardDismissed = false
    @State private var showHidden = false
    @State private var hiddenPeers: Set<String> = Set(UserDefaults.standard.stringArray(forKey: "hidden_peers") ?? [])
    @State private var deletingEntry: Entry? = nil
    @State private var forgettingPeer: Machine? = nil

    private var filteredMachine: Machine? {
        guard !selectedMachine.isEmpty else { return nil }
        return orb.machine(selectedMachine)
    }

    private var targetPeerID: String {
        if !selectedMachine.isEmpty { return selectedMachine }
        if let t = nav.target, !t.machine.isEmpty { return t.machine }
        return orb.state.here
    }

    private var shownEntries: [Entry] {
        if selectedMachine.isEmpty && selectedFolder.isEmpty { return orb.home.entries }
        return orb.home.entries.filter { e in
            (selectedMachine.isEmpty || e.machine == selectedMachine)
                && (selectedFolder.isEmpty || e.cwd == selectedFolder)
        }
    }

    private var showOnboarding: Bool {
        if onboardDismissed || !orb.state.up { return false }
        let targetModels = orb.defaults[targetPeerID]
        guard let targetModels else { return false }
        let hasAny = !targetModels.models.isEmpty || orb.state.tabs.contains { !$0.models.isEmpty }
        return !hasAny
    }

    var body: some View {
        let isTabletop = duo.mode.isTabletop
        if case .tabletopSplit(let topH, let gap) = duo.mode {
            VStack(spacing: 0) {
                homeScroll
                    .frame(height: max(120, topH))
                Color.clear.frame(height: gap)
                VStack(spacing: 0) {
                    if !orb.state.tabs.isEmpty {
                        TabletopWindowStrip()
                        Rule()
                    }
                    Spacer(minLength: 0)
                    PromptBox(tab: nil, placeholder: "Message…", compact: true) { sendFromHome($0) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Ink.bg)
            }
        } else {
            VStack(spacing: 0) {
                homeScroll
                if !isTabletop {
                    PromptBox(tab: nil, placeholder: "Message…", compact: duo.mode == .compactLandscape) { sendFromHome($0) }
                }
            }
            .background(Ink.bg)
        }
    }

    private var homeScroll: some View {
        let hPad: CGFloat = duo.mode.showsSidebar ? Metric.duoMargin : Metric.margin
        let topPad: CGFloat = duo.mode.showsSidebar ? (duo.safeAreaInsets.top > 20 ? 10 : 18) : 6
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if duo.mode.showsSidebar {
                    HStack(spacing: 12) {
                        if nav.sidebarCollapsed {
                            Button {
                                haptic(.light)
                                withAnimation(.easeInOut(duration: 0.2)) { nav.sidebarCollapsed = false }
                            } label: {
                                SidebarIcon(active: false, color: Ink.fg, size: 17)
                                    .frame(width: 42, height: 42)
                                    .glassSurface(in: Circle())
                            }
                            .buttonStyle(.plain)
                        }
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Home")
                                .font(.mono(19, .bold))
                                .foregroundStyle(Ink.fg)
                            Text(orb.state.up ? orb.state.summary : "starting Mitosis…")
                                .font(.mono(Size.label))
                                .foregroundStyle(Ink.meta)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, hPad)
                    .padding(.top, topPad)
                    .padding(.bottom, 10)
                    Rule(color: Ink.rule.opacity(0.45))
                        .padding(.horizontal, hPad)
                }

                // Linux setup notice
                if !orb.linuxStatus.isEmpty {
                    let failed = orb.linuxStatus.localizedCaseInsensitiveContains("failed") || orb.linuxStatus.localizedCaseInsensitiveContains("unavailable")
                    HStack(spacing: 10) {
                        Dot(color: failed ? Ink.rupture : Ink.mute, size: 7, pulse: !failed)
                        Text(orb.linuxStatus)
                            .font(.mono(Size.small, .medium))
                            .foregroundStyle(failed ? Ink.rupture : Ink.mute)
                            .lineLimit(2)
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, Metric.margin)
                    .padding(.top, 10)
                    .padding(.bottom, 2)
                }

                // MAGI machine cards grid
                magiGrid

                // Folder chips when a machine is selected
                if let m = filteredMachine, !m.folders.isEmpty || (!m.here && m.launch) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 6) {
                            folderChip("all", selected: selectedFolder.isEmpty) {
                                selectedFolder = ""
                                aim(m)
                            }
                            ForEach(m.folders.prefix(10), id: \.cwd) { f in
                                let label = base(f.cwd).isEmpty ? "/" : base(f.cwd)
                                folderChip(label, selected: selectedFolder == f.cwd) {
                                    selectedFolder = selectedFolder == f.cwd ? "" : f.cwd
                                    aim(m, cwd: selectedFolder)
                                }
                            }
                            if !m.here && m.launch {
                                folderChip("browse ›", selected: false) {
                                    nav.openRoute(.device(peer: m.id))
                                }
                            }
                        }
                        .padding(.horizontal, Metric.margin)
                        .padding(.vertical, 6)
                    }
                }

                // Attention summary if needed
                if orb.state.summary.hasPrefix("needs") {
                    HStack(spacing: 6) {
                        Dot(color: Ink.amber, size: 6, pulse: true)
                        Text(orb.state.summary)
                            .font(.mono(Size.small, .medium))
                            .foregroundStyle(Ink.amber)
                            .lineLimit(1)
                    }
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 4)
                }

                // Launching status
                if !orb.state.launching.isEmpty {
                    let starting = orb.state.launching.hasPrefix("starting")
                    HStack(spacing: 8) {
                        Dot(color: starting ? Ink.mute : Ink.rupture, size: 7, pulse: starting)
                        Text(orb.state.launching)
                            .font(.mono(Size.small))
                            .foregroundStyle(starting ? Ink.mute : Ink.rupture)
                            .lineLimit(2)
                    }
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 6)
                }

                // Onboarding card when no models configured
                if showOnboarding {
                    onboardingCard
                        .padding(.horizontal, Metric.margin)
                        .padding(.vertical, 10)
                }

                // Browsable remote folders row
                if let m = filteredMachine, !m.here && m.launch {
                    Button { nav.openRoute(.device(peer: m.id)) } label: {
                        HStack(spacing: 8) {
                            FolderIcon(color: Ink.mute, size: 15)
                            Text("Folders on \(m.name)").font(.mono(Size.body, .medium)).foregroundStyle(Ink.fg)
                            Spacer(minLength: 0)
                            ChevronIcon(dir: .right, color: Ink.mute, size: 14)
                        }
                        .padding(.horizontal, Metric.margin)
                        .padding(.vertical, 12)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }

                // Thread list
                if orb.home.machines.isEmpty {
                    HStack(spacing: 10) {
                        TelemetryLoader(color: Ink.mute, width: 14, height: 11)
                        Text("reading conversations…").font(.mono(Size.body)).foregroundStyle(Ink.mute)
                    }
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 22)
                } else {
                    ForEach(shownEntries) { e in
                        threadRow(e)
                    }
                    if orb.home.machines.count < 2 {
                        Button { nav.openRoute(.mitosis) } label: {
                            HStack {
                                Text("No paired devices").font(.mono(Size.body)).foregroundStyle(Ink.mute)
                                Spacer()
                                HStack(spacing: 4) {
                                    Text("Pair").font(.mono(Size.body, .medium)).foregroundStyle(Ink.fg)
                                    ChevronIcon(dir: .right, color: Ink.fg, size: 13)
                                }
                            }
                            .padding(.horizontal, Metric.margin)
                            .padding(.vertical, 18)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                Spacer(minLength: 14)
            }
            .frame(maxWidth: 820)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .task(id: "\(orb.state.up)|\(targetPeerID)") {
            if orb.state.up { await orb.readDefault(peer: targetPeerID) }
        }
        .confirmationDialog(
            "Delete \(namedTitle(deletingEntry?.title ?? ""))?",
            isPresented: Binding(get: { deletingEntry != nil }, set: { if !$0 { deletingEntry = nil } }),
            presenting: deletingEntry
        ) { entry in
            Button("Delete forever", role: .destructive) {
                orb.send("delete", ["key": entry.key])
                deletingEntry = nil
            }
            Button("Keep it", role: .cancel) { deletingEntry = nil }
        } message: { _ in
            Text("This conversation cannot be recovered.")
        }
        .confirmationDialog(
            "Forget \(forgettingPeer?.name ?? "this device")?",
            isPresented: Binding(get: { forgettingPeer != nil }, set: { if !$0 { forgettingPeer = nil } }),
            presenting: forgettingPeer
        ) { m in
            Button("Forget \(m.name)", role: .destructive) {
                orb.send("forget", ["machine": m.id])
                forgettingPeer = nil
            }
            Button("Cancel", role: .cancel) { forgettingPeer = nil }
        } message: { _ in
            Text("It loses access to \(device); pairing again requires a new code.")
        }
    }

    private var magiGrid: some View {
        let allMachines: [Machine] = {
            let sorted = orb.home.machines.sorted { a, b in a.here && !b.here }
            if sorted.isEmpty {
                var placeholder = Machine.blank
                placeholder.id = orb.state.here
                placeholder.name = device
                placeholder.`self` = true
                return [placeholder]
            }
            return sorted
        }()
        let hiddenCount = allMachines.filter { hiddenPeers.contains($0.id) }.count
        let visible: [Machine] = {
            if showHidden { return allMachines }
            let f = allMachines.filter { !hiddenPeers.contains($0.id) }
            return f.isEmpty ? allMachines : f
        }()
        let hPad: CGFloat = duo.mode.showsSidebar ? Metric.duoMargin : Metric.margin
        let columns = [GridItem(.adaptive(minimum: 155), spacing: 8)]

        return VStack(alignment: .leading, spacing: 8) {
            LazyVGrid(columns: columns, spacing: 8) {
                ForEach(visible) { m in
                    machineCard(m)
                }
                // "+ pair" card
                Button {
                    haptic(.light)
                    nav.openRoute(.mitosis)
                } label: {
                    HStack(spacing: 7) {
                        PlusIcon(color: Ink.mute, size: 13)
                        Text("Pair").font(.mono(Size.small, .medium)).foregroundStyle(Ink.mute).lineLimit(1)
                        Spacer(minLength: 0)
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 12)
                    .background(Ink.fg.opacity(0.02), in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous).stroke(Ink.rule, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            if hiddenCount > 0 {
                HStack {
                    Spacer()
                    Button(showHidden ? "\(hiddenCount) hidden · hide" : "\(hiddenCount) hidden · show") {
                        showHidden.toggle()
                    }
                    .font(.mono(Size.label))
                    .foregroundStyle(Ink.meta)
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(.horizontal, hPad)
        .padding(.top, 14)
        .padding(.bottom, 6)
    }

    private func machineCard(_ m: Machine) -> some View {
        let up = m.here ? orb.state.up : m.connected
        let on = selectedMachine == m.id
        let working = m.running.filter(\.busy).count
        let isHidden = hiddenPeers.contains(m.id)
        let title = m.here ? device : m.name

        return Button {
            haptic(.light)
            if selectedMachine == m.id {
                selectedMachine = ""
                selectedFolder = ""
                nav.target = nil
            } else {
                selectedMachine = m.id
                if !m.folders.contains(where: { $0.cwd == selectedFolder }) { selectedFolder = "" }
                aim(m, cwd: selectedFolder)
            }
        } label: {
            HStack(spacing: 8) {
                WherePip(hue: m.hue, live: working > 0, fallback: Ink.fg, size: 7)
                Text(title)
                    .font(.mono(Size.small, .semibold))
                    .foregroundStyle(on ? Ink.fg : (isHidden ? Ink.meta : Ink.fg.opacity(0.9)))
                    .lineLimit(1)
                Spacer(minLength: 0)
                if !up {
                    Text(m.here ? "starting…" : "offline")
                        .font(.mono(11, .medium))
                        .foregroundStyle(Ink.rupture)
                        .lineLimit(1)
                } else if working > 0 {
                    Text("\(working) live")
                        .font(.mono(11, .medium))
                        .foregroundStyle(Ink.fg)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 12)
            .background(on ? Ink.recessed : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous).stroke(on ? Ink.fg.opacity(0.6) : Ink.rule, lineWidth: 1))
        }
        .buttonStyle(.plain)
        .contextMenu {
            if !m.here && m.launch {
                Button("Browse folders") { nav.openRoute(.device(peer: m.id)) }
            }
            Button("Files") { nav.openRoute(.files(peer: m.id, path: "")) }
            Button("Terminal") { nav.openRoute(.terminal(peer: m.id, cwd: "", label: title)) }
            Button("Providers & accounts") { nav.openRoute(.providers(peer: m.id)) }
            Button("Plugins") { nav.openRoute(.plugins(peer: m.id)) }
            Button("MCP") { nav.openRoute(.mcp(peer: m.id)) }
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
            }
            Button(isHidden ? "Unhide device" : "Hide device") {
                toggleHidden(m.id)
            }
            if !m.here {
                Button("Forget device…", role: .destructive) { forgettingPeer = m }
            }
        }
    }

    private func folderChip(_ label: String, selected: Bool, action: @escaping () -> Void) -> some View {
        Button {
            haptic(.light)
            action()
        } label: {
            Text(label)
                .font(.mono(Size.label, selected ? .semibold : .medium))
                .foregroundStyle(selected ? Ink.bg : Ink.mute)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(selected ? Ink.fg : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.paneRadius))
                .overlay(RoundedRectangle(cornerRadius: Metric.paneRadius).stroke(selected ? Color.clear : Ink.rule, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }

    private var onboardingCard: some View {
        let hasPaired = orb.home.machines.contains { !$0.here && $0.connected }
        return VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Dot(color: Ink.fg, size: 6)
                Text("Welcome to Orb").font(.mono(16, .semibold))
                Spacer()
                Button { onboardDismissed = true } label: {
                    CloseIcon(color: Ink.meta, size: 12).frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
            }
            Text(hasPaired
                ? "Choose a provider to send your first message on \(device)."
                : "Choose a provider to run Orb locally on \(device), or pair another computer.")
                .font(.mono(Size.small))
                .foregroundStyle(Ink.mute)
            HStack(spacing: 8) {
                OrbButton(label: "Connect a provider", inverted: true) {
                    nav.openRoute(.providers(peer: targetPeerID))
                }
                OrbButton(label: "Pair a device ›") {
                    nav.openRoute(.mitosis)
                }
            }
        }
        .padding(16)
        .surface(Metric.paneRadius)
    }

    private func threadRow(_ e: Entry) -> some View {
        let m = orb.machine(e.machine)
        let tabWord = orb.tab(e.tab).map { orb.word($0) } ?? ""
        let stateText = !tabWord.isEmpty ? tabWord : (e.live ? "working" : (e.unstored ? "open" : e.modified.ago))
        let metaName = selectedMachine.isEmpty ? (m?.here == true ? device : (m?.name ?? "")) : ""
        let hue = orb.hueIndex(e.machine)

        let hPad: CGFloat = duo.mode.showsSidebar ? Metric.duoMargin : Metric.margin
        return Button {
            haptic(.light)
            nav.openEntry(e, orb: orb)
        } label: {
            HStack(spacing: 11) {
                WherePip(hue: hue, live: e.live, asks: e.asks, fallback: Ink.mute, size: 8)
                Text(namedTitle(e.title))
                    .font(.mono(Size.body - 0.5, e.open || e.live ? .semibold : .regular))
                    .foregroundStyle(Ink.fg)
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if e.asks {
                    Text(dotted(metaName, "asks"))
                        .font(.mono(Size.label + 0.5))
                        .foregroundStyle(Ink.amber)
                        .lineLimit(1)
                } else if e.live {
                    Text(dotted(metaName, stateText))
                        .font(.mono(Size.label + 0.5, .medium))
                        .foregroundStyle(Ink.fg)
                        .lineLimit(1)
                } else {
                    Text(dotted(metaName, stateText))
                        .font(.mono(Size.label + 0.5))
                        .foregroundStyle(Ink.meta)
                        .lineLimit(1)
                }
            }
            .padding(.horizontal, hPad)
            .padding(.vertical, 12)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .contextMenu {
            Button("Rename…") {
                nav.renaming = RenamePrompt(title: e.title) { newName in
                    orb.send("rename", ["key": e.key, "name": newName])
                }
            }
            Button("Archive") {
                Task { _ = try? await orb.ask("archive", ["key": e.key, "archived": true]) }
            }
            if let openTab = orb.tab(e.tab) {
                Button("Close window") { nav.closeTab(openTab, orb: orb) }
            }
            if e.deletable {
                Button("Delete forever…", role: .destructive) { deletingEntry = e }
            }
        }
    }

    private func aim(_ m: Machine, cwd: String = "") {
        if m.here && cwd.isEmpty {
            nav.target = nil
        } else {
            nav.target = (m.id, cwd)
        }
    }

    private func toggleHidden(_ id: String) {
        if hiddenPeers.contains(id) { hiddenPeers.remove(id) } else { hiddenPeers.insert(id) }
        UserDefaults.standard.set(Array(hiddenPeers), forKey: "hidden_peers")
        if selectedMachine == id { selectedMachine = ""; selectedFolder = ""; nav.target = nil }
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
