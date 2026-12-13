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
        let isWide = duo.mode.showsSidebar
        let hPad: CGFloat = isWide ? Metric.duoMargin : Metric.margin
        let topPad: CGFloat = duo.safeAreaInsets.top > 20 ? 10 : 18

        VStack(spacing: 0) {
            HStack(spacing: 12) {
                if isWide && nav.sidebarCollapsed {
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

                Button {
                    haptic(.light)
                    back()
                } label: {
                    BackIcon(color: Ink.fg, size: 18)
                        .frame(width: 42, height: 42)
                        .glassSurface(in: Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Back")

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 7) {
                        if let hue { WherePip(hue: hue, fallback: Ink.fg, size: 8) }
                        Text(title).font(.mono(19, .bold)).foregroundStyle(Ink.fg).lineLimit(1)
                    }
                    if !sub.isEmpty {
                        Text(sub).font(.mono(Size.label)).foregroundStyle(Ink.meta).lineLimit(1).truncationMode(.middle)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                trailing()
            }
            .padding(.leading, max(hPad, duo.topLeadingOcclusionInset + 8))
            .padding(.trailing, max(hPad, duo.topTrailingOcclusionInset + 8))
            .padding(.top, topPad)
            .padding(.bottom, 12)
            Rule(color: Ink.rule.opacity(0.5))
                .padding(.horizontal, hPad)
        }
        .background(Ink.bg)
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
    @State private var creating = false
    @State private var creatingBusy = false
    @State private var newName = ""
    @State private var createError = ""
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
                                    nav.openRoute(.folder(peer: resolvedPeer, cwd: shownPath))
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
                        .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(Ink.rule, lineWidth: 1))
                        .contentShape(Rectangle())
                    }
                    .accessibilityLabel("Switch computer")

                    OrbButton(label: creating ? "done" : "+ new", inverted: creating) {
                        creating.toggle()
                        createError = ""
                    }
                }
            }

            // Search bar + inline loading indicator
            HStack(spacing: 8) {
                SearchIcon(color: Ink.meta, size: 14)
                TextField("find files…", text: $query)
                    .font(.mono(Size.small + 1))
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
            .overlay(RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous).stroke(Ink.rule.opacity(0.6), lineWidth: 1))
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
                        .foregroundStyle(Ink.rupture)
                        .lineLimit(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("retry") { refreshTick += 1 }
                        .font(.mono(Size.label, .semibold))
                        .foregroundStyle(Ink.fg)
                        .buttonStyle(.plain)
                }
                .padding(.horizontal, hPad)
                .padding(.vertical, 6)
            }

            // Create new file form
            if creating {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 8) {
                        TextField("notes/note.md", text: $newName)
                            .font(.mono(Size.body))
                            .textFieldStyle(.plain)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .padding(.horizontal, 10).padding(.vertical, 8)
                            .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(Ink.rule, lineWidth: 1))
                        OrbButton(label: "create", inverted: true) { createFile() }
                    }
                    if !createError.isEmpty {
                        Text(createError).font(.mono(Size.label)).foregroundStyle(Ink.rupture)
                    }
                }
                .padding(.horizontal, hPad)
                .padding(.bottom, 8)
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
                    Text(error).font(.mono(Size.small)).foregroundStyle(Ink.rupture).multilineTextAlignment(.center)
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
        .task(id: "\(activePeer)|\(resolvedPeer)|\(currentPath)|\(refreshTick)") {
            await loadDirectory()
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
                                        .font(.mono(10.5, .semibold))
                                        .foregroundStyle(Ink.meta)
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .overlay(RoundedRectangle(cornerRadius: 4).stroke(Ink.rule, lineWidth: 1))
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
                        Text("searching…").font(.mono(Size.small)).foregroundStyle(Ink.meta)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 32)
                } else if !searchError.isEmpty && matches.isEmpty {
                    Text(searchError).font(.mono(Size.small)).foregroundStyle(Ink.rupture).padding(Metric.margin)
                } else if matches.isEmpty {
                    Text("no matches").font(.mono(Size.small)).foregroundStyle(Ink.meta).frame(maxWidth: .infinity).padding(.vertical, 32)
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

    private func createFile() {
        let clean = newName.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !creatingBusy, !clean.isEmpty else { return }
        let target = joinFsPath(shownPath, clean)
        // Guard against clobbering an existing file in the current directory listing.
        if !clean.contains("/"), listing?.entries.contains(where: { $0.name == clean }) == true {
            createError = "\(clean) already exists."
            return
        }
        creatingBusy = true
        createError = ""
        Task {
            defer { creatingBusy = false }
            do {
                _ = try await orb.ask("fs.write", [
                    "machine": isShared ? "mitosis" : resolvedPeer,
                    "path": target,
                    "content": "",
                ], as: FsWriteReply.self)
                creating = false
                newName = ""
                refreshTick += 1
                nav.openRoute(.file(peer: isShared ? "mitosis" : resolvedPeer, path: target))
            } catch {
                createError = error.localizedDescription
            }
        }
    }
}

/// Direct text/Markdown file editor and binary image viewer matching Android's FileScreen.kt.
struct FileEditorView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String
    let path: String

    @State private var file: FsFile? = nil
    @State private var decodedImage: UIImage? = nil
    @State private var text = ""
    @State private var original = ""
    @State private var loading = true
    @State private var saving = false
    @State private var error = ""
    @State private var savedNote = ""
    @State private var confirmDelete = false
    @State private var confirmDiscard = false

    private var isShared: Bool { peer == "mitosis" }
    private var resolvedPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var dirty: Bool { file != nil && !(file!.binary) && text != original }

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(
                title: file?.name.isEmpty == false ? file!.name : base(path),
                sub: dotted(isShared ? "shared" : (resolvedPeer == orb.state.here ? "this iPhone" : (orb.machine(resolvedPeer)?.name ?? "")), tidyPath(path)),
                hue: isShared ? nil : orb.hueIndex(resolvedPeer),
                back: {
                    if dirty { confirmDiscard = true } else { nav.popRoute() }
                }
            ) {
                HStack(spacing: 8) {
                    if !savedNote.isEmpty {
                        Text(savedNote).font(.mono(Size.label, .medium)).foregroundStyle(Ink.active)
                    }
                    if dirty {
                        OrbButton(label: saving ? "saving…" : "save", inverted: true) { save() }
                            .keyboardShortcut("s", modifiers: .command)
                    }
                    if isShared && !saving {
                        OrbButton(label: "delete", color: Ink.rupture) { confirmDelete = true }
                    }
                }
            }

            if !error.isEmpty {
                Text(error)
                    .font(.mono(Size.small))
                    .foregroundStyle(Ink.rupture)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Metric.margin)
                    .padding(.vertical, 8)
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
                            .font(.mono(Size.body))
                            .foregroundStyle(Ink.mute)
                        if !f.mime.isEmpty {
                            Text(f.mime).font(.mono(Size.label)).foregroundStyle(Ink.meta)
                        }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            } else if file != nil {
                // Direct editable monospace text editor
                TextEditor(text: $text)
                    .font(.mono(Size.body - 1))
                    .foregroundStyle(Ink.fg)
                    .scrollContentBackground(.hidden)
                    .background(Ink.bg)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .padding(.horizontal, 18)
                    .padding(.vertical, 10)
            }
        }
        .background(Ink.bg)
        .task(id: "\(resolvedPeer)|\(path)") { await load() }
        .confirmationDialog("Delete \(base(path))?", isPresented: $confirmDelete) {
            Button("Delete file", role: .destructive) { deleteFile() }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog("Unsaved changes in \(base(path))", isPresented: $confirmDiscard) {
            Button("Save and close") { save(andPop: true) }
            Button("Discard changes", role: .destructive) { nav.popRoute() }
            Button("Keep editing", role: .cancel) {}
        }
    }

    private func load() async {
        loading = true
        error = ""
        decodedImage = nil
        do {
            let f = try await orb.ask("fs.read", [
                "machine": isShared ? "mitosis" : resolvedPeer,
                "path": path,
            ], as: FsFile.self)
            guard !Task.isCancelled else { return }
            file = f
            text = f.content
            original = f.content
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

    private func save(andPop: Bool = false) {
        guard !saving else { return }
        let submitted = text
        saving = true
        error = ""
        Task {
            do {
                var args: [String: Any] = [
                    "machine": isShared ? "mitosis" : resolvedPeer,
                    "path": file?.path.isEmpty == false ? file!.path : path,
                    "content": submitted,
                ]
                if let mt = file?.mod_time, mt > 0 { args["mod_time"] = mt }
                let reply = try await orb.ask("fs.write", args, as: FsWriteReply.self)
                original = submitted
                if reply.mod_time > 0 { file?.mod_time = reply.mod_time }
                if reply.size > 0 { file?.size = reply.size }
                saving = false
                haptic(.light)
                if andPop && text == submitted {
                    nav.popRoute()
                    return
                }
                if text == submitted {
                    savedNote = "saved"
                    try? await Task.sleep(for: .seconds(1.5))
                    if savedNote == "saved" { savedNote = "" }
                }
            } catch {
                saving = false
                self.error = error.localizedDescription
            }
        }
    }

    private func deleteFile() {
        Task {
            do {
                _ = try await orb.ask("fs.delete", ["machine": "mitosis", "path": path])
                nav.popRoute()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
