import OrbKit
import SwiftUI

/// iPhone Duo left-column sidebar (unfolded inner display & Book posture), crafted to match Apple
/// Mail's native iPhone Duo proportions, corner concentricity, Liquid Glass chrome, and typography:
/// - Spacious header (`Orb` 20pt bold + live counts, glass sidebar-collapse circle, glass `[+ ···]` pill)
/// - Direct open-windows vertical list with 16pt rounded selection cards, 16.5pt titles, 13.5pt subtitles
/// - Recent threads seamlessly below, filtered live by the floating bottom-left Liquid Glass search
///   and device-filter pill (concentric with the bottom-left curved display bezel)
struct DuoSidebar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    @State private var machineFilter = ""
    @State private var search = ""
    @State private var deletingEntry: Entry? = nil

    private var activePeer: String {
        if let t = orb.tab(nav.tab) { return t.peer.isEmpty ? orb.state.here : t.peer }
        if !machineFilter.isEmpty { return machineFilter }
        return orb.state.here
    }

    private var filteredTabs: [Tab] {
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines)
        return orb.state.tabs.filter { t in
            let matchesDevice = machineFilter.isEmpty || (t.peer.isEmpty ? orb.state.here : t.peer) == machineFilter
            let matchesQuery = q.isEmpty || t.displayName.localizedCaseInsensitiveContains(q) || t.where.localizedCaseInsensitiveContains(q)
            return matchesDevice && matchesQuery
        }
    }

    private var recentEntries: [Entry] {
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines)
        return orb.home.entries.filter { e in
            guard !e.open else { return false }
            let matchesDevice = machineFilter.isEmpty || e.machine == machineFilter
            let matchesQuery = q.isEmpty || e.title.localizedCaseInsensitiveContains(q)
            return matchesDevice && matchesQuery
        }
    }

    private var filteredDeviceName: String {
        guard !machineFilter.isEmpty else { return "" }
        if machineFilter == orb.state.here { return device }
        return orb.machine(machineFilter)?.name ?? ""
    }

    var body: some View {
        let leadingPad: CGFloat = max(18, duo.topLeadingOcclusionInset + 8)
        let topPad: CGFloat = duo.safeAreaInsets.top > 20 ? 10 : 18
        let tabs = filteredTabs
        let recent = recentEntries

        ZStack(alignment: .bottom) {
            VStack(spacing: 0) {
                // Mail-proportioned spacious header
                HStack(spacing: 12) {
                    if !duo.mode.isBook {
                        Button {
                            selectionHaptic()
                            withAnimation(.easeInOut(duration: 0.22)) { nav.sidebarCollapsed = true }
                        } label: {
                            SidebarIcon(active: true, color: Ink.fg, size: 17)
                                .frame(width: 44, height: 44)
                                .glassSurface(in: Circle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Hide sidebar")
                    }

                    Button {
                        nav.showHome()
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Orb")
                                .font(.mono(20, .bold))
                                .foregroundStyle(Ink.fg)
                                .lineLimit(1)
                            let openCount = orb.state.tabs.count
                            let peerCount = orb.home.machines.count
                            Text(filteredDeviceName.isEmpty
                                ? "\(openCount) window\(openCount == 1 ? "" : "s") · \(peerCount) device\(peerCount == 1 ? "" : "s")"
                                : filteredDeviceName)
                                .font(.mono(Size.label))
                                .foregroundStyle(filteredDeviceName.isEmpty ? Ink.meta : orb.hue(machineFilter))
                                .lineLimit(1)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)

                    // Floating glass action pill matching Mail's top-right `[filter ···]` pill
                    HStack(spacing: 2) {
                        if !duo.hasTrailingHardwareRail {
                            Button {
                                nav.showHome()
                                nav.requestFocus(for: "")
                            } label: {
                                PlusIcon(color: Ink.fg, size: 16)
                                    .frame(width: 42, height: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel("New conversation")
                        }
                        Button {
                            nav.menuSheet = true
                        } label: {
                            MoreIcon(color: Ink.fg, size: 18)
                                .frame(width: 42, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Menu")
                    }
                    .padding(.horizontal, 4)
                    .glassSurface(in: Capsule(), interactive: false)
                }
                .padding(.leading, leadingPad)
                .padding(.trailing, 14)
                .padding(.top, topPad)
                .padding(.bottom, 12)

                Rule(color: Ink.rule.opacity(0.55))
                    .padding(.horizontal, 16)

                // Direct open-windows list + recent threads
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 4) {
                        // Home shortcut row
                        homeItem
                            .padding(.top, 8)

                        // Open windows section
                        sectionHeader("Windows", count: tabs.count)
                            .padding(.top, 8)

                        if tabs.isEmpty {
                            Text(search.isEmpty ? "No open windows yet" : "No matching windows")
                                .font(.mono(Size.small))
                                .foregroundStyle(Ink.meta)
                                .padding(.horizontal, 20)
                                .padding(.vertical, 10)
                        } else {
                            ForEach(tabs) { t in
                                windowRow(t)
                            }
                        }

                        // Recent threads right below open windows
                        if !recent.isEmpty {
                            Rule(color: Ink.rule.opacity(0.45))
                                .padding(.horizontal, 18)
                                .padding(.top, 12)
                            sectionHeader("Recent", count: recent.count)
                                .padding(.top, 10)
                            ForEach(recent.prefix(60)) { e in
                                recentRow(e)
                            }
                        }

                        // Room so content scrolls comfortably above the floating bottom search pill
                        Spacer(minLength: 92)
                    }
                }
                .scrollDismissesKeyboard(.interactively)
            }

            // Bottom-left fade + floating Liquid Glass Search + Device Filter Pill (concentric with bezel)
            ZStack(alignment: .bottom) {
                LinearGradient(
                    colors: [Ink.bg.opacity(0), Ink.bg.opacity(0.92), Ink.bg],
                    startPoint: .top,
                    endPoint: .bottom
                )
                .frame(height: 82)
                .allowsHitTesting(false)

                floatingSearchPill
                    .padding(.leading, leadingPad)
                    .padding(.trailing, 14)
                    .padding(.bottom, 14)
            }
        }
        .ignoresSafeArea(.container, edges: .bottom)
        .background(Ink.bg)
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
        }
    }

    private var floatingSearchPill: some View {
        HStack(spacing: 10) {
            SearchIcon(color: Ink.mute, size: 16)
            TextField("Search", text: $search)
                .font(.mono(Size.body - 1))
                .foregroundStyle(Ink.fg)
                .textFieldStyle(.plain)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)

            if !search.isEmpty {
                Button { search = "" } label: {
                    CloseIcon(color: Ink.meta, size: 12)
                        .frame(width: 26, height: 26)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            // Device filter menu tucked cleanly inside the right of the glass search pill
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
                        WherePip(
                            hue: machineFilter.isEmpty ? 0 : orb.hueIndex(machineFilter),
                            fallback: machineFilter.isEmpty ? Ink.meta : Ink.fg,
                            size: 8
                        )
                        ChevronIcon(dir: .down, color: Ink.meta, size: 10)
                    }
                    .padding(.horizontal, 6)
                    .frame(height: 30)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel("Filter by device")
            }
        }
        .padding(.horizontal, 16)
        .frame(height: 48)
        .glassSurface(in: Capsule(), interactive: false)
    }

    private var homeItem: some View {
        let on = nav.route == nil && nav.tab == nil
        let linuxFailed = orb.linuxStatus.localizedCaseInsensitiveContains("failed")
            || orb.linuxStatus.localizedCaseInsensitiveContains("unavailable")
            || orb.linuxStatus.localizedCaseInsensitiveContains("timed out")
        return Button {
            nav.showHome()
        } label: {
            HStack(spacing: 12) {
                OrdalieMark(size: 16, color: on ? Ink.bg : Ink.mute)
                Text("Home")
                    .font(.mono(Size.body - 0.5, on ? .semibold : .medium))
                    .foregroundStyle(on ? Ink.bg : Ink.fg)
                Spacer(minLength: 0)
                if !orb.linuxStatus.isEmpty {
                    Dot(color: linuxFailed ? Ink.rupture : (on ? Ink.bg : Ink.amber), size: 7, pulse: !linuxFailed)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 11)
            .background(on ? Ink.fg : .clear, in: RoundedRectangle(cornerRadius: Metric.cardRadius, style: .continuous))
            .padding(.horizontal, 12)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func windowRow(_ t: Tab) -> some View {
        let on = nav.route == nil && nav.tab == t.id
        let hue = orb.hueIndex(t.peer)
        let word = orb.word(t)
        let whereText = t.remote ? t.where : device
        let sub = dotted(whereText, word.isEmpty ? t.shortModel : word)
        let realIndex = orb.state.tabs.firstIndex(where: { $0.id == t.id })

        return HStack(spacing: 0) {
            Button {
                selectionHaptic()
                nav.selectTab(t.id)
            } label: {
                HStack(alignment: .center, spacing: 11) {
                    WherePip(hue: on ? 0 : hue, live: t.busy, asks: t.ask != nil, fallback: on ? Ink.bg : Ink.mute, size: 8)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(t.displayName)
                            .font(.mono(15, on || t.unread > 0 ? .semibold : .medium))
                            .foregroundStyle(on ? Ink.bg : (t.online ? Ink.fg : Ink.meta))
                            .lineLimit(1)
                        if !sub.isEmpty {
                            Text(sub)
                                .font(.mono(12.5))
                                .foregroundStyle(on ? Ink.bg.opacity(0.78) : (t.ask != nil ? Ink.amber : Ink.meta))
                                .lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if t.unread > 0 {
                        Text("\(t.unread)")
                            .font(.mono(Size.label, .bold))
                            .foregroundStyle(on ? Ink.fg : Ink.bg)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 2)
                            .background(on ? Ink.bg : Ink.fg, in: Capsule())
                    }
                }
                .padding(.vertical, 10)
                .padding(.leading, 14)
                .padding(.trailing, on ? 2 : 14)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if on {
                Button {
                    selectionHaptic()
                    nav.closeTab(t, orb: orb)
                } label: {
                    CloseIcon(color: Ink.bg.opacity(0.85), size: 12)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Close \(t.displayName)")
            }
        }
        .background(
            on ? Ink.fg : (t.ask != nil ? Ink.amber.opacity(0.10) : .clear),
            in: RoundedRectangle(cornerRadius: Metric.cardRadius, style: .continuous)
        )
        .padding(.horizontal, 12)
        .contextMenu {
            Button("Rename…") {
                nav.renaming = RenamePrompt(title: t.title) { newName in
                    orb.send("rename", ["tab": t.id, "name": newName])
                }
            }
            Button("Terminal") {
                nav.openRoute(.terminal(peer: t.peer.isEmpty ? orb.state.here : t.peer, cwd: t.cwd, label: whereText))
            }
            Button("Files") {
                nav.openRoute(.files(peer: t.peer.isEmpty ? orb.state.here : t.peer, path: t.cwd))
            }
            if search.isEmpty, let idx = realIndex {
                if idx > 0 {
                    Button("Move up") { orb.send("move", ["tab": t.id, "to": idx - 1]) }
                }
                if idx < orb.state.tabs.count - 1 {
                    Button("Move down") { orb.send("move", ["tab": t.id, "to": idx + 1]) }
                }
            }
            Divider()
            Button("Close window", role: .destructive) { nav.closeTab(t, orb: orb) }
        }
    }

    private func recentRow(_ e: Entry) -> some View {
        let m = orb.machine(e.machine)
        let hue = orb.hueIndex(e.machine)
        let sub = dotted(m?.here == true ? device : (m?.name ?? ""), e.live ? "working" : e.modified.ago)
        return Button {
            haptic(.light)
            nav.openEntry(e, orb: orb)
        } label: {
            HStack(alignment: .center, spacing: 11) {
                WherePip(hue: hue, live: e.live, asks: e.asks, fallback: Ink.meta, size: 7)
                VStack(alignment: .leading, spacing: 2) {
                    Text(namedTitle(e.title))
                        .font(.mono(14.5, e.live ? .semibold : .regular))
                        .foregroundStyle(Ink.fg.opacity(0.9))
                        .lineLimit(1)
                    if !sub.isEmpty {
                        Text(sub)
                            .font(.mono(12))
                            .foregroundStyle(e.asks ? Ink.amber : Ink.meta)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 22)
            .padding(.vertical, 9)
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
            if e.deletable {
                Button("Delete forever…", role: .destructive) { deletingEntry = e }
            }
        }
    }

    private func sectionHeader(_ label: String, count: Int) -> some View {
        HStack(spacing: 6) {
            Caps(label)
            if count > 0 {
                Text("\(count)").font(.mono(Size.label)).foregroundStyle(Ink.meta)
            }
            Spacer()
        }
        .padding(.horizontal, 22)
        .padding(.bottom, 4)
    }
}

/// Compact horizontal window switcher shown at the top of the bottom deck in Tabletop posture.
struct TabletopWindowStrip: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                let onHome = nav.route == nil && nav.tab == nil
                Button {
                    haptic(.light)
                    nav.showHome()
                } label: {
                    Text("Home")
                        .font(.mono(Size.small, onHome ? .semibold : .medium))
                        .foregroundStyle(onHome ? Ink.bg : Ink.mute)
                        .padding(.horizontal, 12).padding(.vertical, 7)
                        .background(onHome ? Ink.fg : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                }
                .buttonStyle(.plain)

                ForEach(orb.state.tabs) { t in
                    let on = nav.route == nil && nav.tab == t.id
                    Button {
                        haptic(.light)
                        nav.selectTab(t.id)
                    } label: {
                        HStack(spacing: 6) {
                            WherePip(hue: on ? 0 : orb.hueIndex(t.peer), live: t.busy, asks: t.ask != nil, fallback: on ? Ink.bg : Ink.mute, size: 7)
                            Text(t.displayName)
                                .font(.mono(Size.small, on || t.unread > 0 ? .semibold : .regular))
                                .foregroundStyle(on ? Ink.bg : Ink.fg)
                                .lineLimit(1)
                                .frame(maxWidth: 160)
                            if t.unread > 0 {
                                Text("\(t.unread)").font(.mono(11, .bold)).foregroundStyle(on ? Ink.bg : Ink.fg)
                            }
                        }
                        .padding(.horizontal, 12).padding(.vertical, 7)
                        .background(on ? Ink.fg : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
        }
    }
}
