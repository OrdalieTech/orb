import OrbKit
import SwiftUI

private let imageExts: Set<String> = ["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "heic"]
private let codeExts: Set<String> = [
    "swift", "go", "kt", "kts", "ts", "tsx", "js", "jsx", "py", "rs", "c", "h", "cpp", "hpp",
    "java", "rb", "php", "sh", "bash", "zsh", "json", "yaml", "yml", "toml", "xml", "html",
    "css", "scss", "sql", "proto", "md",
]

private func formatByteCount(_ bytes: Int64) -> String {
    if bytes < 1024 { return "\(bytes) B" }
    if bytes < 1024 * 1024 { return String(format: "%.1f KB", Double(bytes) / 1024.0) }
    return String(format: "%.1f MB", Double(bytes) / (1024.0 * 1024.0))
}

private func joinFsPath(_ base: String, _ name: String) -> String {
    if base.isEmpty || base == "." { return name }
    if base.hasSuffix("/") { return base + name }
    return base + "/" + name
}

/// Shared Mail-grade Teenage Engineering screen header for secondary views (Files, Terminal, Settings, etc.).
struct ScreenHeader<Trailing: View>: View {
    @Environment(\.duo) private var duo
    @Environment(\.settingsChrome) private var chrome
    @Environment(Nav.self) private var nav
    let title: String
    var sub: String = ""
    var hue: Int? = nil
    let back: () -> Void
    @ViewBuilder var trailing: () -> Trailing

    init(title: String, sub: String = "", hue: Int? = nil, back: @escaping () -> Void, @ViewBuilder trailing: @escaping () -> Trailing = { EmptyView() }) {
        self.title = title
        self.sub = sub
        self.hue = hue
        self.back = back
        self.trailing = trailing
    }

    var body: some View {
        if let chrome { settingsHeader(chrome) } else { stageHeader }
    }

    /// In the settings sheet: back, the section's kanji card with the page's word, the line under it.
    private func settingsHeader(_ chrome: SettingsChrome) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .center, spacing: 6) {
                if chrome.back {
                    Button {
                        haptic(.light)
                        back()
                    } label: {
                        BackIcon(color: Ink.fg, size: 18)
                            .frame(width: 32, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel("Back")
                    .padding(.leading, -8)
                }
                TitleCard(kanji: chrome.kanji, word: title, size: chrome.compact ? 28 : 34, wordSize: 16, wordWeight: .medium)
                    .layoutPriority(1)
                Spacer(minLength: 8)
                trailing()
            }
            if !sub.isEmpty {
                HStack(spacing: 7) {
                    if let hue { WherePip(hue: hue, fallback: Ink.fg, size: 8) }
                    Text(sub).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1).truncationMode(.middle)
                }
            }
        }
        .padding(.horizontal, Metric.margin)
        .padding(.top, chrome.compact ? 16 : 22)
        .padding(.bottom, 12)
    }

    private var stageHeader: some View {
        let isWide = duo.mode.showsSidebar
        let hPad: CGFloat = isWide ? Metric.duoMargin : Metric.margin
        let topPad: CGFloat = duo.safeAreaInsets.top > 20 ? 10 : 18

        return VStack(spacing: 0) {
            HStack(spacing: 12) {
                if isWide && nav.sidebarCollapsed {
                    Button {
                        haptic(.light)
                        nav.sidebarCollapsed = false
                    } label: {
                        SidebarIcon(active: false, color: Ink.meta, size: 16)
                            .frame(width: 36, height: 40)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel("Show sidebar")
                }

                Button {
                    haptic(.light)
                    back()
                } label: {
                    BackIcon(color: Ink.fg, size: 18)
                        .frame(width: 36, height: 40)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Back")

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 7) {
                        if let hue { WherePip(hue: hue, fallback: Ink.fg, size: 8) }
                        Text(title).font(.sans(17, .semibold)).foregroundStyle(Ink.fg).lineLimit(1)
                    }
                    if !sub.isEmpty {
                        Text(sub).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1).truncationMode(.middle)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                trailing()
            }
            .padding(.leading, max(hPad, duo.topLeadingOcclusionInset + 8))
            .padding(.trailing, max(hPad, duo.topTrailingOcclusionInset + 8))
            .padding(.top, topPad)
            .padding(.bottom, 10)
        }
        .background(Ink.panel)
    }
}

/// File browser for any machine (including this iPhone's `/workspace`) or Mitosis Shared Files (`peer == "mitosis"`).
struct FilesBrowserView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let peer: String
    let initialPath: String

    @State private var activePeer: String
    @State private var currentPath: String
    @State private var history: [String] = []
    @State private var listing: FsList? = nil
    @State private var loading = true
    @State private var error = ""
    @State private var query = ""
    @State private var searching = false
    @State private var matches: [FsMatch] = []
    @State private var searchError = ""
    @State private var refreshTick = 0
    @State private var loadGen = 0

    init(peer: String, initialPath: String) {
        self.peer = peer
        self.initialPath = initialPath
        _activePeer = State(initialValue: peer)
        _currentPath = State(initialValue: initialPath)
    }

    private var isShared: Bool { activePeer == "mitosis" }
    private var resolvedPeer: String { activePeer.isEmpty ? orb.state.here : activePeer }
    private var shownPath: String {
        let p = listing?.path ?? ""
        return p.isEmpty ? currentPath : p
    }
    private var titleText: String {
        if isShared { return "Shared files" }
        if resolvedPeer == orb.state.here { return device }
        return orb.machine(resolvedPeer)?.name ?? "Files"
    }

    private var browseKey: String { "\(peer)|\(initialPath)" }

    private func navigate(to nextPath: String) {
        if nextPath != currentPath {
            history.append(shownPath)
        }
        error = ""
        currentPath = nextPath
    }

    private func switchMachine(to machineID: String) {
        guard machineID != activePeer else { return }
        selectionHaptic()
        activePeer = machineID
        currentPath = ""
        history = []
        listing = nil
        error = ""
        query = ""
        matches = []
    }

    var body: some View {
        let hPad: CGFloat = duo.mode.showsSidebar ? Metric.duoMargin : Metric.margin
        VStack(spacing: 0) {
            ScreenHeader(
                title: titleText,
                sub: tidyPath(shownPath).isEmpty ? (isShared ? "mitosis pack" : "~") : tidyPath(shownPath),
                hue: isShared ? nil : orb.hueIndex(resolvedPeer),
                back: {
                    if let prev = history.popLast() {
                        currentPath = prev
                    } else {
                        nav.popRoute()
                    }
                }
            ) {
                HStack(spacing: 6) {
                    // Quick machine / shared-pack switcher right inside Files!
                    Menu {
                        ForEach(orb.home.machines.sorted { a, b in a.here && !b.here }) { m in
                            Button {
                                switchMachine(to: m.id)
                            } label: {
                                Label(
                                    m.here ? device : m.name,
                                    systemImage: (!isShared && resolvedPeer == m.id) ? "checkmark" : (m.connected || m.here ? "desktopcomputer" : "wifi.slash")
                                )
                            }
                        }
                        Divider()
                        Button {
                            switchMachine(to: "mitosis")
                        } label: {
                            Label("Shared files", systemImage: isShared ? "checkmark" : "folder.badge.person.crop")
                        }
                        if !isShared && !shownPath.isEmpty {
                            Divider()
                            Button {
                                nav.openRoute(.terminal(peer: resolvedPeer, cwd: shownPath, label: titleText))
                            } label: {
                                Label("Open terminal here", systemImage: "terminal")
                            }
                            if resolvedPeer != orb.state.here {
                                Button {
                                    nav.openSetting(.folder(peer: resolvedPeer, cwd: shownPath))
                                } label: {
                                    Label("Threads in this folder", systemImage: "bubble.left.and.bubble.right")
                                }
                            }
                        }
                    } label: {
                        HStack(spacing: 5) {
                            if isShared {
                                SharedIcon(color: Ink.fg, size: 14)
                            } else {
                                WherePip(hue: orb.hueIndex(resolvedPeer), fallback: Ink.fg, size: 7)
                            }
                            ChevronIcon(dir: .down, color: Ink.meta, size: 10)
                        }
                        .padding(.horizontal, 10)
                        .frame(height: 36)
                        .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                        .contentShape(Rectangle())
                    }
                    .accessibilityLabel("Switch computer")

                    OrbButton(label: "+ new") {
                        nav.openRoute(.draft(peer: isShared ? "mitosis" : resolvedPeer, dir: shownPath))
                    }
                    .keyboardShortcut("n", modifiers: .command)
                }
            }

            // Search bar + inline loading indicator
            HStack(spacing: 8) {
                SearchIcon(color: Ink.meta, size: 14)
                TextField("find files…", text: $query)
                    .font(.sans(Size.small + 1))
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                if loading && listing != nil {
                    TelemetryLoader(color: Ink.meta, width: 14, height: 10)
                }
                if !query.isEmpty {
                    Button { query = "" } label: { CloseIcon(color: Ink.meta, size: 11).frame(width: 28, height: 28) }
                        .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 10)
            .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
            .padding(.horizontal, hPad)
            .padding(.top, 10)
            .padding(.bottom, 6)

            // Tappable breadcrumb bar so jumping back to any ancestor directory is 1 tap
            if !shownPath.isEmpty {
                breadcrumbBar(hPad: hPad)
            }

            // Inline error banner (always visible even when keeping the previous listing on screen!)
            if !error.isEmpty && listing != nil {
                HStack(spacing: 8) {
                    Text(error)
                        .font(.mono(Size.label))
                        .foregroundStyle(Ink.failInk)
                        .lineLimit(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("retry") { refreshTick += 1 }
                        .font(.sans(Size.label, .semibold))
                        .foregroundStyle(Ink.fg)
                        .buttonStyle(.plain)
                }
                .padding(.horizontal, hPad)
                .padding(.vertical, 6)
            }

            // Content
            if !query.trimmingCharacters(in: .whitespaces).isEmpty {
                searchList
            } else if loading && listing == nil {
                VStack(spacing: 10) {
                    TelemetryLoader(color: Ink.mute, width: 16, height: 12)
                    Caps("loading…")
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if !error.isEmpty && listing == nil {
                VStack(spacing: 10) {
                    Text(error).font(.mono(Size.small)).foregroundStyle(Ink.failInk).multilineTextAlignment(.center)
                    OrbButton(label: "retry") { refreshTick += 1 }
                }
                .padding(Metric.margin)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                directoryList
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Ink.bg)
        .task(id: "\(activePeer)|\(resolvedPeer)|\(currentPath)|\(refreshTick)|\(nav.filesRevision)") {
            await loadDirectory()
        }
        .onAppear {
            if activePeer == peer, let last = nav.browsed[browseKey], last != currentPath { currentPath = last }
        }
        .onChange(of: shownPath) { _, p in
            if activePeer == peer { nav.browsed[browseKey] = p }
        }
        .task(id: "\(activePeer)|\(resolvedPeer)|\(shownPath)|\(query)") {
            await runSearch()
        }
    }

    private func breadcrumbSegments(for path: String) -> [(label: String, path: String)] {
        if isShared {
            let parts = path.split(separator: "/").map(String.init)
            var out: [(String, String)] = [("shared", "")]
            var acc = ""
            for p in parts {
                acc = acc.isEmpty ? p : "\(acc)/\(p)"
                out.append((p, acc))
            }
            return out
        }
        let clean = path.hasPrefix("/") ? path : "/" + path
        let parts = clean.split(separator: "/").map(String.init)
        var out: [(String, String)] = [("/", "/")]
        var acc = ""
        for p in parts {
            acc += "/" + p
            out.append((p, acc))
        }
        return out
    }

    private func breadcrumbBar(hPad: CGFloat) -> some View {
        let crumbs = breadcrumbSegments(for: shownPath)
        return ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 4) {
                ForEach(Array(crumbs.enumerated()), id: \.offset) { idx, crumb in
                    let isLast = idx == crumbs.count - 1
                    if idx > 0 {
                        Text("›").font(.mono(Size.label)).foregroundStyle(Ink.meta.opacity(0.6))
                    }
                    Button {
                        if !isLast {
                            selectionHaptic()
                            navigate(to: crumb.path)
                        }
                    } label: {
                        Text(crumb.label)
                            .font(.mono(Size.label, isLast ? .semibold : .regular))
                            .foregroundStyle(isLast ? Ink.fg : Ink.meta)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 4)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isLast)
                }
            }
            .padding(.horizontal, hPad)
            .padding(.bottom, 6)
        }
    }

    private var directoryList: some View {
        let entries = listing?.entries ?? []
        let parent = listing?.parent ?? ""
        let canGoUp = (!parent.isEmpty && parent != shownPath) || (isShared && !shownPath.isEmpty)
        let hPad: CGFloat = duo.mode.showsSidebar ? Metric.duoMargin : Metric.margin
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if canGoUp {
                    Button {
                        selectionHaptic()
                        navigate(to: isShared && parent.isEmpty ? "" : parent)
                    } label: {
                        HStack(spacing: 12) {
                            FolderIcon(color: Ink.meta, size: 17)
                            Text("..").font(.mono(Size.body, .medium)).foregroundStyle(Ink.mute)
                            Spacer()
                        }
                        .padding(.horizontal, hPad)
                        .padding(.vertical, 13)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Rule(color: Ink.rule.opacity(0.45)).padding(.horizontal, hPad)
                }

                if entries.isEmpty {
                    Text(isShared ? "No shared files yet. Tap + new to create one." : "Empty folder")
                        .font(.mono(Size.small))
                        .foregroundStyle(Ink.meta)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 36)
                } else {
                    ForEach(entries) { e in
                        Button {
                            selectionHaptic()
                            let next = joinFsPath(shownPath, e.name)
                            if e.dir {
                                navigate(to: next)
                            } else {
                                nav.openRoute(.file(peer: isShared ? "mitosis" : resolvedPeer, path: next))
                            }
                        } label: {
                            HStack(spacing: 12) {
                                entryIcon(name: e.name, dir: e.dir)
                                Text(e.dir ? "\(e.name)/" : e.name)
                                    .font(.mono(Size.body, e.dir ? .semibold : .regular))
                                    .foregroundStyle(Ink.fg)
                                    .lineLimit(1)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                if e.git {
                                    Text("git")
                                        .font(.mono(12, .semibold))
                                        .foregroundStyle(Ink.meta)
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                                }
                                if e.dir {
                                    ChevronIcon(dir: .right, color: Ink.meta, size: 13)
                                } else {
                                    Text(formatByteCount(e.size)).font(.mono(Size.label)).foregroundStyle(Ink.meta)
                                }
                            }
                            .padding(.horizontal, hPad)
                            .padding(.vertical, 13)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        Rule(color: Ink.rule.opacity(0.45)).padding(.horizontal, hPad)
                    }
                }
                Spacer(minLength: 28)
            }
        }
    }

    private var searchList: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if searching && matches.isEmpty {
                    HStack(spacing: 8) {
                        TelemetryLoader(color: Ink.mute, width: 14, height: 11)
                        Text("searching…").font(.sans(Size.small)).foregroundStyle(Ink.meta)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 32)
                } else if !searchError.isEmpty && matches.isEmpty {
                    Text(searchError).font(.mono(Size.small)).foregroundStyle(Ink.failInk).padding(Metric.margin)
                } else if matches.isEmpty {
                    Text("no matches").font(.sans(Size.small)).foregroundStyle(Ink.meta).frame(maxWidth: .infinity).padding(.vertical, 32)
                } else {
                    ForEach(matches) { m in
                        Button {
                            selectionHaptic()
                            if m.dir {
                                query = ""
                                navigate(to: m.path)
                            } else {
                                nav.openRoute(.file(peer: isShared ? "mitosis" : resolvedPeer, path: m.path))
                            }
                        } label: {
                            HStack(spacing: 10) {
                                entryIcon(name: m.name, dir: m.dir)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(m.dir ? "\(m.name)/" : m.name)
                                        .font(.mono(Size.body, m.dir ? .medium : .regular))
                                        .foregroundStyle(Ink.fg)
                                        .lineLimit(1)
                                    let rel = m.rel.isEmpty ? m.path : m.rel
                                    if rel != m.name {
                                        Text(rel).font(.mono(Size.label)).foregroundStyle(Ink.meta).lineLimit(1)
                                    }
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                if m.dir {
                                    ChevronIcon(dir: .right, color: Ink.meta, size: 12)
                                } else {
                                    Text(formatByteCount(m.size)).font(.mono(Size.label)).foregroundStyle(Ink.meta)
                                }
                            }
                            .padding(.horizontal, Metric.margin)
                            .padding(.vertical, 10)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        Rule(color: Ink.rule.opacity(0.45)).padding(.horizontal, Metric.margin)
                    }
                }
            }
        }
    }

    @ViewBuilder private func entryIcon(name: String, dir: Bool) -> some View {
        if dir {
            FolderIcon(color: Ink.fg, size: 15)
        } else {
            let ext = (name as NSString).pathExtension.lowercased()
            if imageExts.contains(ext) { ImageIcon(color: Ink.meta, size: 15) }
            else if codeExts.contains(ext) { CodeIcon(color: Ink.meta, size: 15) }
            else { FileIcon(color: Ink.meta, size: 15) }
        }
    }

    private func loadDirectory() async {
        loadGen += 1
        let gen = loadGen
        loading = true
        error = ""
        do {
            let res = try await orb.ask("fs.list", ["machine": isShared ? "mitosis" : resolvedPeer, "path": currentPath], as: FsList.self)
            guard !Task.isCancelled, loadGen == gen else { return }
            listing = res
        } catch is CancellationError {
            return
        } catch {
            guard loadGen == gen else { return }
            self.error = error.localizedDescription
        }
        if loadGen == gen { loading = false }
    }

    private func runSearch() async {
        let q = query.trimmingCharacters(in: .whitespaces)
        if q.isEmpty {
            searching = false
            matches = []
            searchError = ""
            return
        }
        searching = true
        do {
            try await Task.sleep(for: .milliseconds(160))
            try Task.checkCancellation()
        } catch {
            return
        }
        do {
            let r = try await orb.ask("fs.find", [
                "machine": isShared ? "mitosis" : resolvedPeer,
                "path": shownPath,
                "query": q,
                "limit": 40,
            ], as: FsFindReply.self)
            guard !Task.isCancelled, query.trimmingCharacters(in: .whitespaces) == q else { return }
            matches = r.matches
            searchError = ""
        } catch is CancellationError {
            return
        } catch {
            guard query.trimmingCharacters(in: .whitespaces) == q else { return }
            searchError = error.localizedDescription
        }
        searching = false
    }
}

/// An open file, or a new one as a draft (docs/DESIGN.md, "Files and the editor"). A draft has no
/// form: its name is a quiet line above the text, suggested from the first line, and it is written
/// when you leave it; an empty draft leaves nothing. A file saves itself 800 ms after the last key
/// and when you leave, guarded by its modification time; the header says `saved`, `saving`, or in
/// red ink why it could not. Images show as images.
struct FileEditorView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.scenePhase) private var phase
    let peer: String
    /// The file, or empty for a draft.
    let path: String
    /// Where a draft goes.
    var dir: String = ""

    @State private var file: FsFile? = nil
    @State private var decodedImage: UIImage? = nil
    @State private var text = Orb.demoScene == .note ? DemoBundle.note : ""
    /// What the file holds as far as this editor knows.
    @State private var written = ""
    @State private var modTime: Int64 = 0
    @State private var loading = true
    @State private var error = ""
    @State private var status: SaveState = .idle
    @State private var confirmDelete = false
    /// The path a draft was written to; from then on it is a file.
    @State private var drafted = ""
    @State private var name = ""
    @State private var named = false
    /// Names already in the draft's folder, for `-2`.
    @State private var taken: Set<String> = []

    enum SaveState: Equatable { case idle, saving, saved, failed(String), conflict }

    private var isShared: Bool { peer == "mitosis" }
    private var resolvedPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var machine: String { isShared ? "mitosis" : resolvedPeer }
    private var isDraft: Bool { path.isEmpty && drafted.isEmpty }
    private var filePath: String { path.isEmpty ? drafted : path }
    private var whereName: String {
        isShared ? "shared" : (resolvedPeer == orb.state.here ? device : (orb.machine(resolvedPeer)?.name ?? "the other device"))
    }

    /// The draft's name as the first line suggests it: `# Rate limiter notes` gives
    /// `rate-limiter-notes.md`, nothing gives `untitled.md`, a taken name gets `-2`.
    private var suggested: String {
        var head = text.split(separator: "\n", omittingEmptySubsequences: true).first.map(String.init) ?? ""
        head = String(head.drop { $0 == "#" || $0 == " " || $0 == "\t" })
        var slug = ""
        for ch in head.lowercased() {
            if ch.isLetter || ch.isNumber { slug.append(ch) } else if !slug.hasSuffix("-") { slug.append("-") }
            if slug.count >= 48 { break }
        }
        slug = slug.trimmingCharacters(in: CharacterSet(charactersIn: "-"))
        return unique((slug.isEmpty ? "untitled" : slug) + ".md")
    }

    private func unique(_ n: String) -> String {
        guard taken.contains(n) else { return n }
        let stem = (n as NSString).deletingPathExtension, ext = (n as NSString).pathExtension
        var i = 2
        while taken.contains(ext.isEmpty ? "\(stem)-\(i)" : "\(stem)-\(i).\(ext)") { i += 1 }
        return ext.isEmpty ? "\(stem)-\(i)" : "\(stem)-\(i).\(ext)"
    }

    private var draftName: String { named ? name : suggested }

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(
                title: isDraft ? draftName : (file?.name.isEmpty == false ? file!.name : base(filePath)),
                sub: dotted(whereName, tidyPath(isDraft ? dir : filePath)),
                hue: isShared ? nil : orb.hueIndex(resolvedPeer),
                back: { nav.popRoute() }
            ) {
                HStack(spacing: 8) {
                    statusView
                    if isShared && !isDraft && status != .saving {
                        OrbButton(label: "delete", color: Ink.rupture) { confirmDelete = true }
                    }
                }
            }

            if !error.isEmpty {
                Text(error)
                    .font(.mono(Size.small))
                    .foregroundStyle(Ink.failInk)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 8)
            }

            if isDraft {
                TextField("", text: Binding(get: { draftName }, set: { name = $0; named = true }), prompt: Text("untitled.md").foregroundStyle(Ink.faint))
                    .font(.mono(13))
                    .foregroundStyle(Ink.meta)
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .padding(.horizontal, 20)
                    .padding(.top, 10)
                    .accessibilityLabel("File name")
            }

            if loading {
                VStack(spacing: 10) {
                    TelemetryLoader(color: Ink.mute, width: 16, height: 12)
                    Caps("reading file…")
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let f = file, f.binary {
                if let ui = decodedImage {
                    ScrollView([.horizontal, .vertical]) {
                        Image(uiImage: ui)
                            .resizable()
                            .scaledToFit()
                            .padding(16)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    VStack(spacing: 8) {
                        FileIcon(color: Ink.meta, size: 28)
                        Text("Binary file · \(formatByteCount(f.size))")
                            .font(.sans(Size.body))
                            .foregroundStyle(Ink.mute)
                        if !f.mime.isEmpty {
                            Text(f.mime).font(.mono(Size.label)).foregroundStyle(Ink.meta)
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            } else if isDraft || file != nil {
                TextFileEditor(
                    text: $text,
                    kind: EditKind(path: isDraft ? draftName : filePath),
                    cursorKey: isDraft ? "" : "cursor|\(machine)|\(filePath)",
                    focus: isDraft,
                    onSave: { Task { await flush() } }
                )
            }
        }
        .background(Ink.bg)
        .task(id: "\(resolvedPeer)|\(path)") { await load() }
        // Autosave: 800 ms after the last change to an open file.
        .task(id: text) {
            guard !isDraft, !loading, file?.binary == false, text != written else { return }
            do { try await Task.sleep(for: .milliseconds(800)) } catch { return }
            await save()
        }
        .onDisappear { Task { await flush() } }
        .onChange(of: phase) { _, p in
            if p != .active { Task { await flush() } }
        }
        .confirmationDialog("Delete \(base(filePath))?", isPresented: $confirmDelete) {
            Button("Delete file", role: .destructive) { deleteFile() }
            Button("Cancel", role: .cancel) {}
        }
    }

    @ViewBuilder private var statusView: some View {
        switch status {
        case .saving:
            Text("saving").font(.mono(Size.label)).foregroundStyle(Ink.faint)
        case .saved:
            Text("saved").font(.mono(Size.label)).foregroundStyle(Ink.faint)
        case .failed(let why):
            Text(why).font(.mono(Size.label)).foregroundStyle(Ink.failInk).lineLimit(1).truncationMode(.tail)
        case .conflict:
            HStack(spacing: 6) {
                Text("changed on \(whereName):").font(.mono(Size.label)).foregroundStyle(Ink.failInk).lineLimit(1)
                Button("reload") { Task { await load() } }
                    .font(.mono(Size.label, .semibold)).foregroundStyle(Ink.failInk).buttonStyle(.plain)
                Text("or").font(.mono(Size.label)).foregroundStyle(Ink.failInk)
                Button("keep mine") { Task { await save(force: true) } }
                    .font(.mono(Size.label, .semibold)).foregroundStyle(Ink.failInk).buttonStyle(.plain)
            }
        case .idle:
            EmptyView()
        }
    }

    private func load() async {
        error = ""
        decodedImage = nil
        if isDraft {
            loading = false
            if let list = try? await orb.ask("fs.list", ["machine": machine, "path": dir], as: FsList.self) {
                taken = Set(list.entries.map(\.name))
            }
            return
        }
        loading = file == nil
        do {
            let f = try await orb.ask("fs.read", ["machine": machine, "path": filePath], as: FsFile.self)
            guard !Task.isCancelled else { return }
            file = f
            text = f.content
            written = f.content
            modTime = f.mod_time
            status = .idle
            if f.binary && !f.content.isEmpty {
                let raw = f.content
                decodedImage = await Task.detached(priority: .userInitiated) {
                    guard let data = Data(base64Encoded: raw), let img = UIImage(data: data) else { return nil }
                    return await img.byPreparingForDisplay() ?? img
                }.value
            }
        } catch is CancellationError {
            return
        } catch {
            self.error = error.localizedDescription
        }
        loading = false
    }

    /// Writes what is pending now: the draft on leaving, or the file's last changes.
    private func flush() async {
        if isDraft { await writeDraft() } else if text != written { await save() }
    }

    private func writeDraft() async {
        guard isDraft, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        let n = draftName.trimmingCharacters(in: .whitespaces).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !n.isEmpty else { return }
        let target = joinFsPath(dir, n)
        drafted = target
        await save(force: true)
    }

    private func save(force: Bool = false) async {
        guard !filePath.isEmpty, status != .saving, file?.binary != true else { return }
        let content = text
        guard force || content != written else { return }
        status = .saving
        var args: [String: Any] = ["machine": machine, "path": filePath, "content": content]
        if modTime > 0 && !force { args["mod_time"] = modTime }
        do {
            let reply = try await orb.ask("fs.write", args, as: FsWriteReply.self)
            written = content
            if reply.mod_time > 0 { modTime = reply.mod_time }
            status = .saved
            nav.filesRevision += 1
        } catch {
            let why = error.localizedDescription
            status = why.localizedCaseInsensitiveContains("conflict") ? .conflict : .failed(why)
        }
    }

    private func deleteFile() {
        Task {
            do {
                _ = try await orb.ask("fs.delete", ["machine": "mitosis", "path": filePath])
                nav.popRoute()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
