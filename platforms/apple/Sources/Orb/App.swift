import OrbKit
import SwiftUI
import UserNotifications

/// Secondary routes pushed onto the main stage (on Duo unfolded, displayed in the right 2/3 stage;
/// on compact folded iPhone, displayed full screen).
enum Route: Equatable, Hashable {
    case mitosis
    case providers(peer: String)
    case vendor(id: String, peer: String)
    case plugins(peer: String)
    case mcp(peer: String)
    case device(peer: String)
    case folder(peer: String, cwd: String)
    case files(peer: String, path: String)
    case file(peer: String, path: String)
    case terminal(peer: String, cwd: String, label: String)
}

struct RenamePrompt: Identifiable {
    let id = UUID()
    let title: String
    let apply: (String) -> Void
}

struct ClosedUndo: Identifiable {
    let id = UUID()
    let title: String
    let undo: () -> Void
}

enum AppTheme: String, CaseIterable, Equatable {
    case auto
    case light
    case dark

    var label: String {
        switch self {
        case .auto: return "System"
        case .light: return "Light"
        case .dark: return "Dark"
        }
    }

    var colorScheme: ColorScheme? {
        switch self {
        case .auto: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }

    var interfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .auto: return .unspecified
        case .light: return .light
        case .dark: return .dark
        }
    }
}

/// App navigation & ephemeral UI state shared across every iPhone Duo posture so folding/unfolding
/// mid-conversation preserves exact tab, route stack, drafts, and attachments seamlessly.
@MainActor @Observable final class Nav {
    var tab: String? = UserDefaults.standard.string(forKey: "tab") {
        didSet { UserDefaults.standard.set(tab, forKey: "tab") }
    }
    var theme: AppTheme = AppTheme(rawValue: UserDefaults.standard.string(forKey: "theme") ?? "auto") ?? .auto {
        didSet {
            UserDefaults.standard.set(theme.rawValue, forKey: "theme")
            applyWindowTheme(theme)
        }
    }
    var routes: [Route] = []
    var overview = false
    var sidebarCollapsed = false
    var drafts: [String: String] = [:]
    var cites: [String: [String]] = [:]
    var target: (machine: String, cwd: String)? = nil
    var focusTargetKey: String? = nil
    var focusGen = 0
    var modelDeck: Tab? = nil
    var menuSheet = false
    var renaming: RenamePrompt? = nil
    var gallery: ImageGalleryState? = nil
    var closedUndo: ClosedUndo? = nil
    var pendingCode = ""
    var answeredClaim = ""
    @ObservationIgnored private var openGen = 0

    var route: Route? { routes.last }

    func showHome() {
        openGen += 1
        focusTargetKey = nil
        routes.removeAll()
        overview = false
        tab = nil
    }

    func selectTab(_ id: String) {
        openGen += 1
        focusTargetKey = nil
        routes.removeAll()
        overview = false
        tab = id
    }

    /// Explicitly focuses the prompt box for the given tab key (`""` for Home) once.
    func requestFocus(for key: String? = nil) {
        focusTargetKey = key ?? (tab ?? "")
        focusGen += 1
    }

    func setTheme(_ next: AppTheme, orb: Orb) {
        theme = next
        orb.send("prefs.set", ["prefs": ["theme": next.rawValue]])
    }

    func applyWindowTheme(_ style: AppTheme) {
        for scene in UIApplication.shared.connectedScenes {
            guard let ws = scene as? UIWindowScene else { continue }
            for window in ws.windows {
                window.overrideUserInterfaceStyle = style.interfaceStyle
            }
        }
    }

    /// Race-free conversation opener: switches instantly if the entry is already open in a tab,
    /// otherwise requests `open` guarded by a monotonic generation so rapid taps never clobber.
    func openEntry(_ e: Entry, orb: Orb) {
        if !e.tab.isEmpty, orb.tab(e.tab) != nil {
            selectTab(e.tab)
            return
        }
        openKey(e.key, orb: orb)
    }

    func openKey(_ key: String, orb: Orb) {
        openGen += 1
        let gen = openGen
        Task { @MainActor [weak self] in
            if let out = try? await orb.ask("open", ["key": key], as: Outcome.self),
               !out.tab.isEmpty,
               let self,
               self.openGen == gen {
                self.selectTab(out.tab)
            }
        }
    }

    func openRoute(_ r: Route) {
        overview = false
        if routes.last != r { routes.append(r) }
    }

    func popRoute() {
        if !routes.isEmpty { routes.removeLast() }
    }

    func closeTab(_ t: Tab, orb: Orb) {
        let tabs = orb.state.tabs
        guard let at = tabs.firstIndex(where: { $0.id == t.id }) else { return }
        let rest = tabs.filter { $0.id != t.id }
        if tab == t.id {
            tab = rest.isEmpty ? nil : rest[min(at, rest.count - 1)].id
        }
        let savedDraft = drafts[t.id]
        let savedCites = cites[t.id]
        drafts[t.id] = nil
        cites[t.id] = nil
        orb.send("close", ["tab": t.id])

        // Undo toast (5 seconds) reopening the conversation in place and restoring unsent draft/cites.
        if let entry = orb.home.entries.first(where: { $0.tab == t.id }) {
            let entryKey = entry.key
            let toast = ClosedUndo(title: t.displayName) { [weak self] in
                Task { @MainActor in
                    if let out = try? await orb.ask("open", ["key": entryKey], as: Outcome.self), !out.tab.isEmpty {
                        orb.send("move", ["tab": out.tab, "to": min(at, orb.state.tabs.count)])
                        if let savedDraft, !savedDraft.isEmpty { self?.drafts[out.tab] = savedDraft }
                        if let savedCites, !savedCites.isEmpty { self?.cites[out.tab] = savedCites }
                        self?.selectTab(out.tab)
                    }
                }
            }
            closedUndo = toast
            let toastID = toast.id
            Task { @MainActor in
                try? await Task.sleep(for: .seconds(5))
                if closedUndo?.id == toastID { closedUndo = nil }
            }
        }
    }

    /// Applies an intent's `Outcome` (tab switch, clipboard copy, or screen navigation).
    func apply(_ outcome: Outcome, orb: Orb) {
        if !outcome.tab.isEmpty { selectTab(outcome.tab) }
        if !outcome.copy.isEmpty { copy(outcome.copy) }
        let currentPeer = orb.tab(tab)?.peer ?? orb.state.here
        switch outcome.nav {
        case "home": showHome()
        case "model":
            if let active = orb.tab(tab) ?? orb.defaults[currentPeer], !active.models.isEmpty {
                modelDeck = active
            } else {
                openRoute(.providers(peer: currentPeer))
            }
        case "providers": openRoute(.providers(peer: currentPeer))
        case "plugins": openRoute(.plugins(peer: currentPeer))
        case "mcp": openRoute(.mcp(peer: currentPeer))
        case "pair": openRoute(.mitosis)
        default: break
        }
    }
}

@main struct OrbApp: App {
    @State private var orb = Orb()
    @State private var nav = Nav()
    @UIApplicationDelegateAdaptor private var delegate: Delegate

    var body: some Scene {
        WindowGroup {
            MainView()
                .environment(orb)
                .environment(nav)
                .onAppear {
                    orb.alert = delegate.notify
                    delegate.open = { nav.selectTab($0) }
                    if let scene = Orb.demoScene {
                        applyDemoScene(scene)
                    }
                }
        }
    }

    private func applyDemoScene(_ scene: DemoScene) {
        let bundle = DemoBundle.make()
        nav.routes = []
        nav.overview = false
        nav.modelDeck = nil
        switch scene {
        case .home:
            nav.tab = nil
        case .chat:
            nav.tab = bundle.defaultTabID
        case .overview:
            nav.tab = bundle.defaultTabID
            nav.overview = true
        case .files:
            nav.tab = bundle.defaultTabID
            nav.routes = [.files(peer: bundle.macPeerID, path: bundle.projectCWD)]
        case .terminal:
            nav.tab = bundle.defaultTabID
            nav.routes = [.terminal(peer: bundle.macPeerID, cwd: bundle.projectCWD, label: "MacBook Pro")]
        case .model:
            nav.tab = bundle.defaultTabID
            nav.modelDeck = orb.tab(bundle.defaultTabID)
        }
    }
}

struct MainView: View {
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav

    @State private var pinchScale: CGFloat = 1
    @State private var trailingRailWidth: CGFloat = 0
    @State private var trailingRailCompact: Bool = false
    @State private var showsActionRail: Bool = false
    @State private var showsKeyboardDismissRail: Bool = false

    var body: some View {
        presentedStage
    }

    private var styledStage: some View {
        duoStage
            .font(.mono())
            .foregroundStyle(Ink.fg)
            .tint(Ink.fg)
            .background(Ink.bg.ignoresSafeArea())
            .preferredColorScheme(nav.theme.colorScheme)
            .onAppear { nav.applyWindowTheme(nav.theme) }
    }

    private var lifecycleStage: some View {
        styledStage
            .onChange(of: orb.state.prefs.theme) { _, raw in
                if UserDefaults.standard.string(forKey: "theme") == nil,
                   let parsed = AppTheme(rawValue: raw), parsed != nav.theme {
                    nav.theme = parsed
                }
            }
            .onChange(of: nav.tab, initial: true) { syncSubscriptions() }
            .onChange(of: nav.overview) { syncSubscriptions() }
            .onChange(of: nav.route) { syncSubscriptions() }
            .onChange(of: orb.state.tabs.map(\.id)) { syncSubscriptions() }
            .onChange(of: phase, initial: true) { _, p in orb.visible(p == .active) }
            .onChange(of: waitingBadgeCount, initial: true) { _, n in
                UNUserNotificationCenter.current().setBadgeCount(n)
            }
            .onChange(of: orb.home.machines.count > 1, initial: true) { _, paired in
                if paired && Orb.demoScene == nil {
                    UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in }
                }
            }
            .onChange(of: orb.home.machines.map(\.id)) { _, _ in
                Task { await orb.readDefault(peer: nav.target?.machine ?? orb.state.here) }
            }
    }

    private var presentedStage: some View {
        @Bindable var nav = nav
        let galleryPresented = Binding<Bool>(
            get: { nav.gallery != nil },
            set: { if !$0 { nav.gallery = nil } }
        )
        return lifecycleStage
            .onOpenURL { url in
                guard url.scheme == "orb-mitosis" else { return }
                nav.pendingCode = url.absoluteString
                nav.openRoute(.mitosis)
            }
            .overlay(alignment: .top) { undoToast }
            .overlay {
                interruptOverlay
                    .animation(still ? nil : .easeOut(duration: 0.22), value: orb.state.claim?.id ?? orb.tab(nav.tab)?.ask?.id)
            }
            .sheet(isPresented: $nav.menuSheet) { MenuSheetView() }
            .sheet(item: $nav.modelDeck) { deckTab in
                ModelDeckSheet(session: deckTab) { nav.modelDeck = nil }
            }
            .sheet(item: $nav.renaming) { prompt in
                RenameSheetView(prompt: prompt) { nav.renaming = nil }
            }
            .fullScreenCover(isPresented: galleryPresented) {
                if let g = nav.gallery {
                    ImageGalleryViewer(gallery: g) { nav.gallery = nil }
                }
            }
            .background(keyboardShortcuts)
    }

    private var duoStage: some View {
        DuoContainer { duo in
            duoTrackedRoot(duo: duo)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .overlay(alignment: .trailing) { trailingVeilOverlay }
        .overlay(alignment: .bottomTrailing) { trailingActionRailOverlay }
        .overlay(alignment: .bottomTrailing) { trailingKeyboardRailOverlay }
    }

    private func duoTrackedRoot(duo: DuoGeometry) -> some View {
        let railW: CGFloat = duo.hasTrailingHardwareRail ? duo.safeAreaInsets.trailing : 0
        let showKbRail: Bool = duo.hasTrailingHardwareRail && duo.keyboardVisible
        return rootSurface(duo: duo)
            .animation(still ? nil : .easeInOut(duration: 0.22), value: duo.mode.kind)
            .onChange(of: duo.mode) { _, newMode in
                if !newMode.isCompact && nav.overview {
                    nav.overview = false
                }
            }
            .onChange(of: railW, initial: true) { _, w in
                if abs(trailingRailWidth - w) > 0.5 { trailingRailWidth = w }
            }
            .onChange(of: duo.mode.isCompact, initial: true) { _, c in
                trailingRailCompact = c
            }
            .onChange(of: duo.showsActionRail, initial: true) { _, show in
                showsActionRail = show
            }
            .onChange(of: showKbRail, initial: true) { _, showKb in
                showsKeyboardDismissRail = showKb
            }
    }

    @ViewBuilder private var trailingVeilOverlay: some View {
        if trailingRailWidth >= 52 {
            LinearGradient(
                stops: [
                    .init(color: Ink.bg.opacity(0.00), location: 0.00),
                    .init(color: Ink.bg.opacity(0.18), location: 0.22),
                    .init(color: Ink.bg.opacity(0.55), location: 0.52),
                    .init(color: Ink.bg.opacity(0.86), location: 0.80),
                    .init(color: Ink.bg.opacity(0.97), location: 1.00),
                ],
                startPoint: .leading,
                endPoint: .trailing
            )
            .frame(width: trailingRailWidth)
            .ignoresSafeArea(.all)
            .offset(x: trailingRailWidth)
            .allowsHitTesting(false)
        }
    }

    @ViewBuilder private var trailingActionRailOverlay: some View {
        if trailingRailWidth >= 52 {
            DuoTrailingRail(railWidth: trailingRailWidth, compact: trailingRailCompact)
                .ignoresSafeArea(.keyboard)
                .ignoresSafeArea(.container, edges: [.trailing, .bottom])
                .opacity(showsActionRail ? 1 : 0)
                .allowsHitTesting(showsActionRail)
                .animation(still ? nil : .easeOut(duration: 0.18), value: showsActionRail)
        }
    }

    @ViewBuilder private var trailingKeyboardRailOverlay: some View {
        if trailingRailWidth >= 52 {
            DuoKeyboardDismissRail(railWidth: trailingRailWidth)
                .ignoresSafeArea(.container, edges: [.trailing])
                .opacity(showsKeyboardDismissRail ? 1 : 0)
                .allowsHitTesting(showsKeyboardDismissRail)
                .animation(still ? nil : .easeOut(duration: 0.18), value: showsKeyboardDismissRail)
        }
    }

    private var waitingBadgeCount: Int {
        orb.state.tabs.reduce(0) { $0 + $1.unread + ($1.ask == nil ? 0 : 1) }
    }

    private func syncSubscriptions() {
        if nav.route != nil {
            orb.show([])
        } else if nav.overview {
            // Subscribe Overview as previews only so opening Overview never clears unread counts
            // or automatically wakes sleeping remote Orbs.
            orb.show([], preview: orb.state.tabs.map(\.id))
        } else if let active = nav.tab, !active.isEmpty {
            let ids = orb.state.tabs.map(\.id)
            var preview: [String] = []
            if let idx = ids.firstIndex(of: active) {
                if idx > 0 { preview.append(ids[idx - 1]) }
                if idx + 1 < ids.count { preview.append(ids[idx + 1]) }
            }
            orb.show([active], preview: preview)
        } else {
            orb.show([])
        }
    }

    // MARK: - Adaptive Layout for Every iPhone Duo Posture

    @ViewBuilder private func rootSurface(duo: DuoGeometry) -> some View {
        switch duo.mode {
        case .expandedSplit(let sidebarWidth):
            // Unfolded iPhone Duo (flat): NO top tabs — direct left windows list + right stage!
            HStack(spacing: 0) {
                if !nav.sidebarCollapsed {
                    DuoSidebar()
                        .frame(width: sidebarWidth)
                        .transition(.move(edge: .leading))
                    VerticalRule()
                        .ignoresSafeArea(.container, edges: [.top, .bottom])
                }
                mainStage(compact: false)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .ignoresSafeArea(.container, edges: .bottom)
            }
            .background(Ink.bg)

        case .bookSplit(let leadingWidth, let hingeGap):
            // Partially folded vertical hinge (Book posture): sidebar strictly left of crease, chat strictly right!
            HStack(spacing: 0) {
                DuoSidebar()
                    .frame(width: leadingWidth)
                // Clean physical fold clearance (subtle center hairline inside hinge area)
                ZStack {
                    Ink.bg
                    VerticalRule(color: Ink.rule.opacity(0.45))
                }
                .frame(width: hingeGap)
                mainStage(compact: false)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .background(Ink.bg)

        case .tabletopSplit:
            // Partially folded horizontal hinge (Laptop / Tabletop posture): full-width split handled inside stage!
            mainStage(compact: false)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Ink.bg)

        case .compactPortrait, .compactLandscape:
            // Outer display / standard phone: Android-parity TopBar + swipeable Deck + Overview Grid!
            compactShell(duo: duo)
        }
    }

    @ViewBuilder private func mainStage(compact: Bool) -> some View {
        if let route = nav.route {
            routeView(route)
        } else if let t = orb.tab(nav.tab) {
            Conversation(t: t).id(t.id)
        } else {
            HomeView()
        }
    }

    @ViewBuilder private func routeView(_ route: Route) -> some View {
        switch route {
        case .mitosis: MitosisScreenView()
        case .providers(let peer): ProvidersScreenView(peer: peer)
        case .vendor(let id, let peer): VendorScreenView(id: id, peer: peer)
        case .plugins(let peer): PluginsScreenView(peer: peer)
        case .mcp(let peer): MCPScreenView(initialPeer: peer)
        case .device(let peer): DeviceScreenView(peer: peer)
        case .folder(let peer, let cwd): FolderScreenView(peer: peer, cwd: cwd)
        case .files(let peer, let path): FilesBrowserView(peer: peer, initialPath: path)
        case .file(let peer, let path): FileEditorView(peer: peer, path: path)
        case .terminal(let peer, let cwd, let label): TerminalScreenView(peer: peer, cwd: cwd, label: label)
        }
    }

    /// Folded / compact phone experience matching Android's TopBar + swipeable Deck + Overview Grid.
    @ViewBuilder private func compactShell(duo: DuoGeometry) -> some View {
        if let route = nav.route {
            routeView(route)
        } else {
            VStack(spacing: 0) {
                CompactTopBar(duo: duo)
                Rule()
                Group {
                    if nav.overview {
                        OverviewGridView {
                            withAnimation(.easeInOut(duration: 0.2)) { nav.overview = false }
                        }
                        .transition(.opacity.combined(with: .scale(scale: 0.96)))
                    } else {
                        compactDeck
                            .transition(.opacity)
                    }
                }
                .scaleEffect(pinchScale)
                .simultaneousGesture(
                    MagnifyGesture()
                        .onChanged { val in
                            guard !duo.keyboardVisible, !orb.state.tabs.isEmpty else { return }
                            if !nav.overview {
                                pinchScale = val.magnification < 1 ? max(0.86, val.magnification) : 1
                            } else {
                                pinchScale = val.magnification > 1 ? min(1.08, val.magnification) : 1
                            }
                        }
                        .onEnded { val in
                            withAnimation(.spring(response: 0.28, dampingFraction: 0.85)) {
                                if !nav.overview && val.magnification < 0.78 && !orb.state.tabs.isEmpty {
                                    haptic(.medium)
                                    nav.overview = true
                                } else if nav.overview && val.magnification > 1.22 {
                                    haptic(.medium)
                                    nav.overview = false
                                }
                                pinchScale = 1
                            }
                        }
                )
            }
            .background(Ink.bg)
            .ignoresSafeArea(.container, edges: .bottom)
        }
    }

    /// Native iOS 18 pure-SwiftUI horizontal pager across Home and open conversations.
    /// GeometryReader locks every page to the exact remaining height below CompactTopBar so the
    /// deck never expands past the bottom edge or double-snaps safe area when keyboard hides.
    private var compactDeck: some View {
        let selection = Binding<String?>(
            get: { nav.tab.flatMap { orb.tab($0)?.id } ?? "__home__" },
            set: { next in
                guard let next else { return }
                nav.tab = (next == "__home__") ? nil : next
            }
        )
        return GeometryReader { geo in
            if geo.size.width > 0 && geo.size.height > 0 {
                ScrollViewReader { proxy in
                    ScrollView(.horizontal) {
                        LazyHStack(spacing: 0) {
                            HomeView()
                                .frame(width: geo.size.width, height: geo.size.height)
                                .id("__home__")
                            ForEach(orb.state.tabs) { t in
                                Conversation(t: t)
                                    .frame(width: geo.size.width, height: geo.size.height)
                                    .id(t.id)
                            }
                        }
                        .scrollTargetLayout()
                    }
                    .scrollIndicators(.hidden)
                    .scrollTargetBehavior(.viewAligned)
                    .scrollPosition(id: selection)
                    .scrollClipDisabled(true)
                    .onAppear {
                        let target = nav.tab.flatMap { orb.tab($0)?.id } ?? "__home__"
                        if target != "__home__" {
                            proxy.scrollTo(target, anchor: .leading)
                            DispatchQueue.main.async {
                                proxy.scrollTo(target, anchor: .leading)
                            }
                        }
                    }
                    .onChange(of: nav.tab) { _, next in
                        let target = next.flatMap { orb.tab($0)?.id } ?? "__home__"
                        withAnimation(.easeOut(duration: 0.22)) {
                            proxy.scrollTo(target, anchor: .leading)
                        }
                    }
                }
            }
        }
    }

    // MARK: - Overlays

    @ViewBuilder private var undoToast: some View {
        if let u = nav.closedUndo {
            HStack(spacing: 10) {
                Text("closed · \(u.title)")
                    .font(.mono(Size.small))
                    .foregroundStyle(Ink.bg)
                    .lineLimit(1)
                Button("undo") {
                    haptic(.light)
                    nav.closedUndo = nil
                    u.undo()
                }
                .font(.mono(Size.small, .bold))
                .foregroundStyle(Ink.bg)
                .buttonStyle(.plain)
                Button { nav.closedUndo = nil } label: {
                    CloseIcon(color: Ink.bg.opacity(0.75), size: 10).frame(width: 24, height: 24)
                }
                .buttonStyle(.plain)
            }
            .padding(.leading, 14)
            .padding(.trailing, 6)
            .padding(.vertical, 8)
            .background(Ink.fg, in: RoundedRectangle(cornerRadius: Metric.softRadius))
            .padding(.top, 54)
            .transition(.move(edge: .top).combined(with: .opacity))
        }
    }

    @ViewBuilder private var interruptOverlay: some View {
        if let claim = orb.state.claim, claim.id != nav.answeredClaim {
            let ask = Ask(
                id: claim.id,
                owner: "mitosis",
                title: "Pair a device?",
                message: "Check the other device shows this fingerprint:\n\(claim.claimant)\n\nAllowing lets it read and drive \(device)'s conversations, run tools, and start Orb here.",
                choices: ["Allow", "Deny"],
                free: false,
                multi: false
            )
            Interrupt(ask: ask) { value, _ in
                nav.answeredClaim = claim.id
                orb.send(value == "Allow" ? "approve" : "deny")
            }
        } else if nav.route == nil, let t = orb.tab(nav.tab), let ask = t.ask {
            Interrupt(ask: ask) { value, ticked in
                var args: [String: Any] = ["tab": t.id, "value": value as Any? ?? NSNull()]
                if !ticked.isEmpty { args["ticked"] = ticked }
                orb.send("answer", args)
            }
            .id(ask)
        }
    }

    private var keyboardShortcuts: some View {
        Group {
            Button("") { nav.showHome(); nav.requestFocus(for: "") }.keyboardShortcut("t", modifiers: .command)
            Button("") {
                if nav.route != nil { nav.popRoute() }
                else if let t = orb.tab(nav.tab) { nav.closeTab(t, orb: orb) }
            }.keyboardShortcut("w", modifiers: .command)
            Button("") { nav.requestFocus() }.keyboardShortcut("l", modifiers: .command)
            Button("") {
                let peer = orb.tab(nav.tab)?.peer ?? orb.state.here
                if let active = orb.tab(nav.tab) ?? orb.defaults[peer], !active.models.isEmpty { nav.modelDeck = active }
                else { nav.openRoute(.providers(peer: peer)) }
            }.keyboardShortcut("m", modifiers: .command)
            Button("") {
                if case .terminal = nav.route { nav.popRoute() }
                else {
                    let t = orb.tab(nav.tab)
                    let peer = t?.peer ?? orb.state.here
                    nav.openRoute(.terminal(peer: peer, cwd: t?.cwd ?? "", label: t?.where ?? device))
                }
            }.keyboardShortcut("j", modifiers: .command)
            Button("") { nav.menuSheet.toggle() }.keyboardShortcut(",", modifiers: .command)
            Button("") {
                if let t = orb.tab(nav.tab), t.busy || t.acting { orb.send("abort", ["tab": t.id]) }
            }.keyboardShortcut(".", modifiers: .command)
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }
}

/// Native iPhone Duo vertical floating Liquid Glass action rail sitting directly beneath the
/// system clock & status ring on the trailing hardware edge (matching Apple Mail's Duo right rail)
/// on BOTH the unfolded inner landscape display AND the closed outer portrait display.
private struct DuoTrailingRail: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let railWidth: CGFloat
    let compact: Bool

    private var activePeer: String {
        if let t = orb.tab(nav.tab), !t.peer.isEmpty { return t.peer }
        if let target = nav.target, !target.machine.isEmpty { return target.machine }
        return orb.state.here
    }

    private var activeCWD: String {
        if let t = orb.tab(nav.tab) { return t.cwd }
        if let target = nav.target { return target.cwd }
        return ""
    }

    private var isFiles: Bool {
        if case .files(let p, _) = nav.route { return p != "mitosis" }
        return false
    }
    private var isShared: Bool {
        if case .files(let p, _) = nav.route { return p == "mitosis" }
        return false
    }
    private var isTerminal: Bool {
        if case .terminal = nav.route { return true }
        return false
    }
    private var isMitosis: Bool {
        if case .mitosis = nav.route { return true }
        return false
    }

    var body: some View {
        let activeTab = orb.tab(nav.tab)
        let whereName = activeTab?.where ?? (activePeer == orb.state.here ? device : (orb.machine(activePeer)?.name ?? device))

        VStack(spacing: 12) {
            // Vertical floating Liquid Glass action capsule
            VStack(spacing: 6) {
                if compact {
                    railButton("Overview", active: nav.overview) {
                        withAnimation(.easeInOut(duration: 0.2)) { nav.overview.toggle() }
                    } icon: {
                        GridIcon(active: nav.overview, color: nav.overview ? Ink.fg : Ink.mute, size: 17)
                    }
                }

                railButton("Files", active: isFiles) {
                    nav.openRoute(.files(peer: activePeer, path: activeCWD))
                } icon: { FolderIcon(color: isFiles ? Ink.fg : Ink.mute, size: 19) }

                if !compact {
                    railButton("Shared files", active: isShared) {
                        nav.openRoute(.files(peer: "mitosis", path: ""))
                    } icon: { SharedIcon(color: isShared ? Ink.fg : Ink.mute, size: 19) }
                }

                railButton("Terminal", active: isTerminal) {
                    nav.openRoute(.terminal(peer: activePeer, cwd: activeCWD, label: whereName))
                } icon: { TerminalIcon(color: isTerminal ? Ink.fg : Ink.mute, size: 19) }

                if compact {
                    railButton("Menu", active: nav.menuSheet) {
                        nav.menuSheet = true
                    } icon: { MenuIcon(color: Ink.fg, size: 18) }
                } else {
                    railButton("Mitosis", active: isMitosis) {
                        nav.openRoute(.mitosis)
                    } icon: {
                        ZStack(alignment: .topTrailing) {
                            OrdalieMark(size: 19, color: isMitosis ? Ink.fg : Ink.mute)
                            Dot(color: orb.state.up ? Ink.active : Ink.rupture, size: 6)
                                .offset(x: 3, y: -2)
                        }
                    }
                }
            }
            .padding(.vertical, 8)
            .padding(.horizontal, 4)
            .glassSurface(in: Capsule())

            // Separate primary floating Liquid Glass circle below it (New Conversation, like Mail's Compose button!)
            Button {
                haptic(.light)
                nav.showHome()
                nav.requestFocus(for: "")
            } label: {
                PlusIcon(color: Ink.fg, size: 19)
                    .frame(width: 50, height: 50)
                    .glassSurface(in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("New conversation")
        }
        .frame(width: max(railWidth, 64))
        .padding(.bottom, 14)
    }

    private func railButton<Icon: View>(_ label: String, active: Bool, action: @escaping () -> Void, @ViewBuilder icon: () -> Icon) -> some View {
        Button {
            haptic(.light)
            action()
        } label: {
            icon()
                .frame(width: 44, height: 42)
                .background(active ? Ink.fg.opacity(0.12) : .clear, in: Circle())
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// Floating Liquid Glass keyboard-dismiss circle rendered in iPhone Duo's trailing hardware rail
/// whenever the software keyboard is raised, giving effortless one-thumb dismissal.
private struct DuoKeyboardDismissRail: View {
    let railWidth: CGFloat

    var body: some View {
        VStack(spacing: 0) {
            Button {
                selectionHaptic()
                UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
            } label: {
                Image(systemName: "keyboard.chevron.compact.down")
                    .font(.system(size: 18, weight: .medium))
                    .foregroundStyle(Ink.fg)
                    .frame(width: 50, height: 50)
                    .glassSurface(in: Circle())
                    .contentShape(Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Dismiss keyboard")
        }
        .frame(width: max(railWidth, 64))
        .padding(.bottom, 14)
    }
}

/// Compact phone top bar (outer display portrait & landscape), matching Android TopBar.
private struct CompactTopBar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let duo: DuoGeometry

    var body: some View {
        let onHome = nav.tab == nil && !nav.overview
        let barH: CGFloat = duo.mode == .compactLandscape ? 42 : 52
        let topPad: CGFloat = duo.safeAreaInsets.top > 20 ? 2 : 10

        HStack(spacing: 0) {
            Button {
                haptic(.light)
                nav.showHome()
            } label: {
                Text("Orb")
                    .font(.mono(18, .bold))
                    .foregroundStyle(onHome ? Ink.fg : Ink.meta)
                    .padding(.leading, max(16, duo.topLeadingOcclusionInset + 8))
                    .padding(.trailing, 10)
                    .frame(maxHeight: .infinity)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            ScrollViewReader { scroll in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(Array(orb.state.tabs.enumerated()), id: \.element.id) { idx, t in
                            tabChip(t, index: idx).id(t.id)
                        }
                    }
                    .padding(.horizontal, 6)
                }
                .onChange(of: nav.tab) { _, id in
                    if let id { withAnimation { scroll.scrollTo(id, anchor: .center) } }
                }
                .clipped()
                .mask(
                    HStack(spacing: 0) {
                        Color.black
                        LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing)
                            .frame(width: 18)
                    }
                )
            }
            .padding(.trailing, duo.hasTrailingHardwareRail ? 6 : 0)

            // When Duo's trailing hardware rail isn't present (standard iPhone / outer landscape), keep Grid + Menu here.
            if !duo.hasTrailingHardwareRail {
                Button {
                    haptic(.light)
                    withAnimation(.easeInOut(duration: 0.2)) { nav.overview.toggle() }
                } label: {
                    HStack(spacing: 5) {
                        GridIcon(active: nav.overview, color: Ink.fg, size: 14)
                        if !orb.state.tabs.isEmpty {
                            Text("\(orb.state.tabs.count)")
                                .font(.mono(Size.label, nav.overview ? .bold : .medium))
                                .foregroundStyle(nav.overview ? Ink.fg : Ink.meta)
                        }
                    }
                    .padding(.horizontal, 8)
                    .frame(minWidth: 40, maxHeight: .infinity)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Overview")

                Button {
                    haptic(.light)
                    nav.menuSheet = true
                } label: {
                    MenuIcon(color: Ink.fg, size: 18)
                        .frame(width: 42, height: barH)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.trailing, max(6, duo.topTrailingOcclusionInset))
                .accessibilityLabel("Menu")
            }
        }
        .frame(height: barH)
        .padding(.top, topPad)
        .background(Ink.bg)
    }

    private func tabChip(_ t: Tab, index: Int) -> some View {
        let on = !nav.overview && nav.tab == t.id
        let hue = orb.hueIndex(t.peer)
        return HStack(spacing: 6) {
            Button {
                haptic(.light)
                nav.selectTab(t.id)
            } label: {
                HStack(spacing: 6) {
                    WherePip(hue: on ? 0 : hue, live: t.busy, asks: t.ask != nil, fallback: on ? Ink.bg : Ink.mute, size: 7)
                    Text(t.displayName)
                        .font(.mono(Size.small + 0.5, on || t.unread > 0 ? .semibold : .regular))
                        .foregroundStyle(on ? Ink.bg : (t.online ? Ink.mute : Ink.meta))
                        .lineLimit(1)
                        .frame(maxWidth: 140)
                    if t.unread > 0 {
                        Text("\(t.unread)").font(.mono(Size.label, .semibold)).foregroundStyle(on ? Ink.bg : Ink.fg)
                    }
                }
                .frame(maxHeight: .infinity)
            }
            .buttonStyle(.plain)

            if on {
                Button {
                    haptic(.light)
                    nav.closeTab(t, orb: orb)
                } label: {
                    CloseIcon(color: Ink.bg, size: 11)
                        .frame(width: 24, height: 34)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.leading, 9)
        .padding(.trailing, on ? 3 : 9)
        .background(on ? Ink.fg : .clear, in: RoundedRectangle(cornerRadius: Metric.softRadius))
        .padding(.vertical, 5)
        .contextMenu {
            Button("Rename…") {
                nav.renaming = RenamePrompt(title: t.title) { newName in
                    orb.send("rename", ["tab": t.id, "name": newName])
                }
            }
            if index > 0 {
                Button("Move left") { orb.send("move", ["tab": t.id, "to": index - 1]) }
            }
            if index < orb.state.tabs.count - 1 {
                Button("Move right") { orb.send("move", ["tab": t.id, "to": index + 1]) }
            }
            Divider()
            Button("Close conversation", role: .destructive) { nav.closeTab(t, orb: orb) }
        }
    }
}

/// Android-parity Menu Sheet: active conversation actions, machine settings (Files, Providers,
/// Plugins, MCP, Terminal), Mitosis (Shared files, Devices), and version footer.
private struct MenuSheetView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let activeTab = orb.tab(nav.tab)
        let peer = activeTab?.peer.isEmpty == false ? activeTab!.peer : orb.state.here
        let machineLabel = peer == orb.state.here ? device : (orb.machine(peer)?.name ?? "its machine")
        let version = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "dev"

        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if let t = activeTab {
                    HStack(spacing: 10) {
                        WherePip(hue: orb.hueIndex(t.peer), live: t.busy, asks: t.ask != nil, size: 8)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(t.displayName).font(.mono(17, .semibold)).lineLimit(1)
                            Text(dotted(t.shortModel, t.remote ? t.where : device))
                                .font(.mono(Size.small)).foregroundStyle(Ink.meta).lineLimit(1)
                        }
                    }
                    .padding(.horizontal, Metric.margin)
                    .padding(.top, 18)
                    .padding(.bottom, 8)

                    menuItem("Rename") {
                        nav.renaming = RenamePrompt(title: t.title) { newName in
                            orb.send("rename", ["tab": t.id, "name": newName])
                        }
                    }
                    menuItem("Terminal", meta: tidyPath(t.cwd)) {
                        nav.openRoute(.terminal(peer: peer, cwd: t.cwd, label: machineLabel))
                    }
                    menuItem("Close conversation") { nav.closeTab(t, orb: orb) }
                    Rule().padding(.top, 6)
                }

                Caps(machineLabel)
                    .padding(.horizontal, Metric.margin)
                    .padding(.top, 16).padding(.bottom, 4)
                menuItem("Files") { nav.openRoute(.files(peer: peer, path: activeTab?.cwd ?? "")) }
                menuItem("Providers") { nav.openRoute(.providers(peer: peer)) }
                menuItem("Plugins") { nav.openRoute(.plugins(peer: peer)) }
                menuItem("MCP") { nav.openRoute(.mcp(peer: peer)) }
                if activeTab == nil {
                    menuItem("Terminal", meta: "Alpine Linux") {
                        nav.openRoute(.terminal(peer: orb.state.here, cwd: "", label: device))
                    }
                }

                Rule().padding(.top, 6)
                Caps("Mitosis")
                    .padding(.horizontal, Metric.margin)
                    .padding(.top, 16).padding(.bottom, 4)
                menuItem("Shared files") { nav.openRoute(.files(peer: "mitosis", path: "")) }
                menuItem("Devices", meta: orb.state.summary) { nav.openRoute(.mitosis) }

                Rule().padding(.top, 6)
                Caps("Appearance")
                    .padding(.horizontal, Metric.margin)
                    .padding(.top, 16).padding(.bottom, 8)
                HStack(spacing: 8) {
                    ForEach(AppTheme.allCases, id: \.self) { option in
                        let selected = nav.theme == option
                        Button {
                            selectionHaptic()
                            nav.setTheme(option, orb: orb)
                        } label: {
                            Text(option.label)
                                .font(.mono(Size.small, selected ? .semibold : .medium))
                                .foregroundStyle(selected ? Ink.bg : Ink.fg)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 9)
                                .background(selected ? Ink.fg : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.softRadius, style: .continuous))
                                .overlay(
                                    RoundedRectangle(cornerRadius: Metric.softRadius, style: .continuous)
                                        .stroke(selected ? Ink.fg : Ink.rule, lineWidth: 1)
                                )
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, Metric.margin)

                HStack(spacing: 8) {
                    OrdalieMark(size: 13, color: Ink.meta)
                    Text("orb \(version) · local iSH Linux").font(.mono(Size.label)).foregroundStyle(Ink.meta)
                }
                .padding(.horizontal, Metric.margin)
                .padding(.top, 18)
                .padding(.bottom, 16)
            }
        }
        .background(Ink.bg)
        .font(.mono())
        .foregroundStyle(Ink.fg)
        .presentationDetents([.medium, .large])
        .presentationSizing(.form)
        .presentationDragIndicator(.visible)
    }

    private func menuItem(_ title: String, meta: String = "", action: @escaping () -> Void) -> some View {
        Button {
            haptic(.light)
            dismiss()
            action()
        } label: {
            HStack {
                Text(title).font(.mono(16)).foregroundStyle(Ink.fg).lineLimit(1)
                Spacer(minLength: 12)
                if !meta.isEmpty {
                    Text(meta).font(.mono(Size.small)).foregroundStyle(Ink.meta).lineLimit(1).truncationMode(.middle)
                }
            }
            .padding(.horizontal, Metric.margin)
            .padding(.vertical, 11)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// Clean bottom sheet for renaming a conversation or device.
private struct RenameSheetView: View {
    let prompt: RenamePrompt
    let dismiss: () -> Void
    @State private var text: String
    @FocusState private var focused: Bool

    init(prompt: RenamePrompt, dismiss: @escaping () -> Void) {
        self.prompt = prompt
        self.dismiss = dismiss
        _text = State(initialValue: prompt.title)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Caps("rename")
            HStack(spacing: 10) {
                TextField("Name", text: $text)
                    .font(.mono(17, .medium))
                    .textFieldStyle(.plain)
                    .focused($focused)
                    .onSubmit { save() }
                OrbButton(label: "save", inverted: true) { save() }
            }
            Spacer()
        }
        .padding(Metric.margin)
        .background(Ink.bg)
        .font(.mono())
        .foregroundStyle(Ink.fg)
        .presentationDetents([.height(140)])
        .presentationDragIndicator(.visible)
        .onAppear { focused = true }
    }

    private func save() {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty && trimmed != prompt.title {
            prompt.apply(trimmed)
        }
        dismiss()
    }
}

/// Notifications delegate: tapping a notification opens its conversation directly.
@MainActor final class Delegate: NSObject, UNUserNotificationCenterDelegate, UIApplicationDelegate {
    var open: (String) -> Void = { _ in }
    private var center: UNUserNotificationCenter? { Bundle.main.bundleIdentifier == nil ? nil : .current() }

    func application(_ application: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        center?.delegate = self
        return true
    }

    func notify(tab: String, title: String, text: String) {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = text
        content.userInfo = ["tab": tab]
        center?.add(UNNotificationRequest(identifier: tab, content: content, trigger: nil))
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        let tab = response.notification.request.content.userInfo["tab"] as? String ?? ""
        await MainActor.run { open(tab) }
    }
}
