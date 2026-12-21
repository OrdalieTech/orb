import OrbKit
import SwiftUI
import UserNotifications

/// Secondary routes pushed onto the main stage (on Duo unfolded, displayed in the right 2/3 stage;
/// on compact folded iPhone, displayed full screen). Settings pages open in their own window.
enum Route: Equatable, Hashable {
    case files(peer: String, path: String)
    case file(peer: String, path: String)
    /// A new file not yet written, in `dir`.
    case draft(peer: String, dir: String)
    case terminal(peer: String, cwd: String, label: String)
}

struct RenamePrompt: Identifiable {
    let id = UUID()
    let title: String
    let apply: (String) -> Void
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
    /// Usage: the main pane on wide layouts, a sheet on phones.
    var usage = false
    /// Questions put off with `esc later`; the dock offers them again.
    var deferred: Set<String> = []
    /// Search has focus: the roster's single-letter keys stand down so they type there.
    var sideSearching = false
    /// Search (`ConversationSearch`) is open: a page over Home on phones, a sheet on wide layouts.
    var searching = false
    /// The roster's rows rise in on the first opening of a session only.
    @ObservationIgnored var overviewShown = false
    var sidebarCollapsed = false
    var drafts: [String: String] = [:]
    var cites: [String: [String]] = [:]
    var target: (machine: String, cwd: String)? = nil
    var focusTargetKey: String? = nil
    var focusGen = 0
    var modelDeck: Tab? = nil
    /// The open conversations' order for Overview and the tabletop strip: the view's, held still
    /// while either is held (`HeldOrder`). MainView keeps it.
    @ObservationIgnored let tabOrder = OrderHold()
    var holdOverview = false
    var holdStrip = false
    /// The control the model selector opened from as a popover; nil opens it as a sheet.
    var modelAnchor: ModelAnchor? = nil
    /// The settings window: nil while closed, else its pages, the last on show. Empty is the
    /// section list, which a folded phone shows first; wide layouts show General there.
    var settings: [Setting]? = nil
    var renaming: RenamePrompt? = nil
    var gallery: ImageGalleryState? = nil
    /// Bumped after the editor writes a file, so a Files list on screen reads its folder again.
    var filesRevision = 0
    /// The folder each Files screen last showed, so coming back from a file lands where you were.
    var browsed: [String: String] = [:]
    var pendingCode = ""
    var answeredClaim = ""
    @ObservationIgnored private var openGen = 0

    var route: Route? { routes.last }

    func showHome() {
        openGen += 1
        focusTargetKey = nil
        settings = nil
        routes.removeAll()
        overview = false
        usage = false
        tab = nil
    }

    func selectTab(_ id: String) {
        openGen += 1
        focusTargetKey = nil
        settings = nil
        routes.removeAll()
        overview = false
        usage = false
        tab = id
    }

    func showOverview() {
        settings = nil
        routes.removeAll()
        usage = false
        overview = true
    }

    func showUsage() {
        settings = nil
        routes.removeAll()
        overview = false
        usage = true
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
        settings = nil
        overview = false
        usage = false
        if routes.last != r { routes.append(r) }
    }

    func popRoute() {
        if !routes.isEmpty { routes.removeLast() }
    }

    /// Opens a settings page: pushed over the one on show, or the window opens on it.
    func openSetting(_ page: Setting) {
        if settings == nil { settings = [page] } else if settings?.last != page { settings?.append(page) }
    }

    func popSetting() {
        if settings?.isEmpty == false { settings?.removeLast() }
    }

    /// Opens the model selector for `t`: a popover from `anchor`, else a sheet.
    func openModel(_ t: Tab, from anchor: ModelAnchor? = nil) {
        modelAnchor = anchor
        modelDeck = t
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
                openModel(active)
            } else {
                openSetting(.providers(peer: currentPeer))
            }
        case "providers": openSetting(.providers(peer: currentPeer))
        case "plugins": openSetting(.plugins(peer: currentPeer))
        case "mcp": openSetting(.mcp(peer: currentPeer))
        case "pair": openSetting(.mitosis)
        default: break
        }
    }
}

@main struct OrbApp: App {
    @State private var orb = Orb()
    @State private var nav = Nav()
    @UIApplicationDelegateAdaptor private var delegate: Delegate

    init() {
        Fonts.register()
    }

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
        let bundle = DemoBundle.make(selfName: device)
        nav.routes = []
        nav.overview = false
        nav.usage = false
        nav.modelDeck = nil
        switch scene {
        case .home:
            nav.tab = nil
            nav.target = (bundle.macPeerID, bundle.projectCWD)
            nav.drafts[""] = "Profile the gateway under 64 tenants"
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
            if let t = orb.tab(bundle.defaultTabID) { nav.openModel(t, from: .composer) }
        case .ask:
            nav.tab = bundle.askingTabID
        case .usage:
            nav.tab = bundle.defaultTabID
            nav.usage = true
        case .failed:
            nav.tab = bundle.failedTabID
        case .table:
            nav.tab = bundle.defaultTabID
        case .editor:
            nav.tab = bundle.defaultTabID
            nav.routes = [.files(peer: bundle.macPeerID, path: bundle.projectCWD), .file(peer: bundle.macPeerID, path: bundle.projectCWD + "/internal/ratelimit/bucket.go")]
        case .long:
            nav.tab = "demo-tab-5"
        case .running:
            nav.tab = "demo-tab-2"
        case .started:
            nav.tab = "demo-tab-6"
        case .note:
            nav.tab = bundle.defaultTabID
            nav.routes = [.files(peer: bundle.macPeerID, path: bundle.projectCWD), .draft(peer: bundle.macPeerID, dir: bundle.projectCWD)]
        case .search:
            nav.tab = nil
            nav.searching = true
        case .settings:
            nav.tab = bundle.defaultTabID
            let args = ProcessInfo.processInfo.arguments
            let name = args.firstIndex(of: "--setting").flatMap { $0 + 1 < args.count ? args[$0 + 1].lowercased() : nil }
            nav.settings = SettingsSection.allCases.first { $0.name.lowercased() == name }.map { [$0.page(peer: bundle.macPeerID)] } ?? []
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
    /// The posture, for the question takeover, which floats above the Duo container.
    @State private var duoSnapshot = DuoGeometry()

    var body: some View {
        presentedStage
    }

    private var styledStage: some View {
        duoStage
            .font(.sans())
            .foregroundStyle(Ink.fg)
            .tint(Ink.fg)
            .background(Ink.panel.ignoresSafeArea())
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
            .onChange(of: orb.state.tabs.map(\.id), initial: true) { _, ids in
                nav.tabOrder.update(ids, holding: nav.holdOverview || nav.holdStrip)
            }
            .onChange(of: nav.holdOverview || nav.holdStrip) { _, on in
                nav.tabOrder.update(orb.state.tabs.map(\.id), holding: on)
            }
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
        let settingsShown = Binding<Bool>(
            get: { nav.settings != nil },
            set: { if !$0 { nav.settings = nil } }
        )
        // Search: pushed over everything on a folded phone, a sheet on wide layouts.
        let wideSearch = Binding<Bool>(
            get: { !duoSnapshot.mode.isCompact && nav.searching },
            set: { if !$0 { nav.searching = false } }
        )
        return lifecycleStage
            .onOpenURL { url in
                guard url.scheme == "orb-mitosis" else { return }
                nav.pendingCode = url.absoluteString
                nav.openSetting(.mitosis)
            }
            .modelPanel(active: nav.settings == nil)
            .overlay { interruptOverlay.environment(\.duo, duoSnapshot) }
            .sheet(isPresented: settingsShown) {
                SettingsWindow().environment(\.duo, duoSnapshot)
            }
            .sheet(isPresented: wideSearch) {
                ConversationSearch(sheet: true)
                    .environment(\.duo, duoSnapshot)
                    .frame(idealWidth: 640, idealHeight: 560)
                    .presentationSizing(.fitted)
                    .presentationDragIndicator(.visible)
                    .presentationBackground(Ink.panel)
            }
            .sheet(item: $nav.renaming) { prompt in
                RenameSheetView(prompt: prompt) { nav.renaming = nil }
            }
            .fullScreenCover(isPresented: galleryPresented) {
                if let g = nav.gallery {
                    ImageGalleryViewer(gallery: g) { nav.gallery = nil }
                        .environment(\.duo, duoSnapshot)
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
            .animation(still ? nil : Motion.inOut(0.22), value: duo.mode.kind)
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
            .onChange(of: duo, initial: true) { _, g in
                if duoSnapshot != g { duoSnapshot = g }
            }
    }

    private var onTerminal: Bool {
        if case .terminal = nav.route { return true }
        return false
    }

    /// The `panel` veil over the hardware rail. The terminal runs its own light header and dark
    /// canvas out to the edge, so it takes no veil: one would band both.
    @ViewBuilder private var trailingVeilOverlay: some View {
        if trailingRailWidth >= 52 && !onTerminal {
            LinearGradient(
                stops: [
                    .init(color: Ink.panel.opacity(0.00), location: 0.00),
                    .init(color: Ink.panel.opacity(0.18), location: 0.22),
                    .init(color: Ink.panel.opacity(0.55), location: 0.52),
                    .init(color: Ink.panel.opacity(0.86), location: 0.80),
                    .init(color: Ink.panel.opacity(0.97), location: 1.00),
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
                .accessibilityHidden(!showsActionRail)
                .animation(still ? nil : Motion.out(0.18), value: showsActionRail)
        }
    }

    @ViewBuilder private var trailingKeyboardRailOverlay: some View {
        if trailingRailWidth >= 52 {
            DuoKeyboardDismissRail(railWidth: trailingRailWidth)
                .ignoresSafeArea(.container, edges: [.trailing])
                .opacity(showsKeyboardDismissRail ? 1 : 0)
                .allowsHitTesting(showsKeyboardDismissRail)
                .accessibilityHidden(!showsKeyboardDismissRail)
                .animation(still ? nil : Motion.out(0.18), value: showsKeyboardDismissRail)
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
            orb.show([active])
        } else {
            orb.show([])
        }
    }

    // MARK: - Adaptive layout for every posture

    @ViewBuilder private func rootSurface(duo: DuoGeometry) -> some View {
        switch duo.mode {
        case .expandedSplit(let sidebarWidth):
            // Two columns, no seam: the sidebar (`side`) and the main pane (`panel`).
            HStack(spacing: 0) {
                if !nav.sidebarCollapsed {
                    DuoSidebar()
                        .frame(width: sidebarWidth)
                        .transition(.move(edge: .leading))
                }
                mainStage
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .ignoresSafeArea(.container, edges: .bottom)
            }
            .background(Ink.panel)

        case .bookSplit(let leadingWidth, let hingeGap):
            // Partially folded vertical hinge: sidebar left of the crease, the pane right of it.
            HStack(spacing: 0) {
                DuoSidebar()
                    .frame(width: leadingWidth)
                Ink.panel.frame(width: hingeGap)
                mainStage
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .background(Ink.panel)

        case .tabletopSplit:
            // Partially folded horizontal hinge: each screen splits itself at the hinge.
            tabletopStage
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Ink.panel)

        case .compactPortrait, .compactLandscape:
            compactShell(duo: duo)
        }
    }

    /// The wide main pane: a pushed screen, Usage, Overview, a conversation, or New conversation.
    /// Switching between them is instant.
    @ViewBuilder private var mainStage: some View {
        if let route = nav.route {
            routeView(route)
        } else if nav.usage {
            UsageView()
        } else if nav.overview {
            OverviewView()
        } else if let t = orb.tab(nav.tab) {
            Conversation(t: t).id(t.id)
        } else {
            HomeView()
        }
    }

    /// Tabletop: a pushed screen, else the open conversation or Home. They read Overview and Usage on
    /// their upper page, so the composer stays on the lower page under the thumbs.
    @ViewBuilder private var tabletopStage: some View {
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
        case .files(let peer, let path): FilesBrowserView(peer: peer, initialPath: path)
        case .file(let peer, let path): FileEditorView(peer: peer, path: path)
        case .draft(let peer, let dir): FileEditorView(peer: peer, path: "", dir: dir)
        case .terminal(let peer, let cwd, let label): TerminalScreenView(peer: peer, cwd: cwd, label: label)
        }
    }

    /// Phones: one column. Home and the open conversations are pages of one swipeable deck, each
    /// with its own header; Overview is the roster; Usage is a sheet. Pinch the deck to the roster.
    private func compactShell(duo: DuoGeometry) -> some View {
        compactScreens(duo: duo)
            .overlay {
                if nav.searching {
                    ConversationSearch(sheet: false)
                        .edgeBack { nav.searching = false }
                        .transition(still ? .identity : .move(edge: .trailing))
                }
            }
            .animation(still ? nil : Motion.drawer(0.28), value: nav.searching)
    }

    @ViewBuilder private func compactScreens(duo: DuoGeometry) -> some View {
        @Bindable var nav = nav
        if let route = nav.route {
            // A pushed screen goes back the same way a conversation does.
            routeView(route).edgeBack { nav.popRoute() }
        } else {
            Group {
                if nav.overview {
                    OverviewView()
                } else {
                    compactDeck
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
                        if !nav.overview && val.magnification < 0.78 && !orb.state.tabs.isEmpty {
                            haptic(.medium)
                            nav.showOverview()
                        } else if nav.overview && val.magnification > 1.22 {
                            haptic(.medium)
                            nav.overview = false
                        }
                        withAnimation(still ? nil : Motion.out(0.18)) { pinchScale = 1 }
                    }
            )
            .background(Ink.panel)
            .ignoresSafeArea(.container, edges: .bottom)
            .sheet(isPresented: $nav.usage) {
                UsageView(sheet: true)
                    .presentationDetents([.medium, .large])
                    .presentationDragIndicator(.visible)
                    .presentationBackground(Ink.panel)
            }
        }
    }

    /// Native horizontal pager across Home and the open conversations. Choosing a page by tapping
    /// jumps there at once; only a swipe moves through the deck.
    /// Home, or the open conversation over it, the way any screen opens on a phone. There is no
    /// sideways deck of conversations: a swipe from the left edge, or the back chevron, returns to
    /// Home, and the list is where you pick the next one.
    private var compactDeck: some View {
        ZStack {
            // Home stays underneath so going back is instant, out of VoiceOver's reach.
            HomeView()
                .accessibilityHidden(orb.tab(nav.tab) != nil)
            if let t = orb.tab(nav.tab) {
                Conversation(t: t)
                    .id(t.id)
                    .background(Ink.panel)
                    .edgeBack { nav.showHome() }
                    .transition(still ? .identity : .move(edge: .trailing))
                    .zIndex(1)
            }
        }
        .animation(still ? nil : Motion.drawer(0.28), value: nav.tab == nil)
    }

    // MARK: - Overlays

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
            Interrupt(ask: ask, source: device, answer: { value, _ in
                nav.answeredClaim = claim.id
                orb.send(value == "Allow" ? "approve" : "deny")
            })
        } else if nav.route == nil, !nav.overview, !nav.usage, let t = orb.tab(nav.tab), let ask = t.ask, !nav.deferred.contains(ask.id) {
            let entry = orb.entry(tab: t.id)
            let whereName = entry?.where.isEmpty == false ? entry!.where : (t.remote ? t.where : device)
            Interrupt(
                ask: ask,
                source: dotted(whereName, t.displayName),
                hue: entry?.hue ?? orb.hueIndex(t.peer),
                later: { _ = nav.deferred.insert(ask.id) }
            ) { value, ticked in
                var args: [String: Any] = ["tab": t.id, "value": value as Any? ?? NSNull()]
                if !ticked.isEmpty { args["ticked"] = ticked }
                orb.send("answer", args)
            }
            .id(ask)
        }
    }

    private var keyboardShortcuts: some View {
        Group {
            Button("") { nav.showHome(); nav.requestFocus(for: "") }.keyboardShortcut("n", modifiers: .command)
            Button("") { nav.showHome(); nav.requestFocus(for: "") }.keyboardShortcut("t", modifiers: .command)
            Button("") {
                if nav.overview { nav.overview = false } else { nav.showOverview() }
            }.keyboardShortcut("o", modifiers: .command)
            Button("") { if nav.route != nil { nav.popRoute() } }.keyboardShortcut("w", modifiers: .command)
            Button("") { nav.requestFocus() }.keyboardShortcut("l", modifiers: .command)
            Button("") { nav.searching.toggle() }.keyboardShortcut("k", modifiers: .command)
            Button("") {
                let peer = orb.tab(nav.tab)?.peer ?? orb.state.here
                if let active = orb.tab(nav.tab) ?? orb.defaults[peer], !active.models.isEmpty {
                    // Beside the control it belongs to: the composer's chip, or Home's model stop.
                    nav.openModel(active, from: orb.tab(nav.tab) != nil ? .composer : .route)
                }
                else { nav.openSetting(.providers(peer: peer)) }
            }.keyboardShortcut("m", modifiers: .command)
            Button("") {
                if case .terminal = nav.route { nav.popRoute() }
                else {
                    let t = orb.tab(nav.tab)
                    let peer = t?.peer ?? orb.state.here
                    nav.openRoute(.terminal(peer: peer, cwd: t?.cwd ?? "", label: t?.where ?? device))
                }
            }.keyboardShortcut("j", modifiers: .command)
            Button("") { nav.settings = nav.settings == nil ? [] : nil }.keyboardShortcut(",", modifiers: .command)
            Button("") {
                if let t = orb.tab(nav.tab), t.busy || t.acting { orb.send("abort", ["tab": t.id]) }
            }.keyboardShortcut(".", modifiers: .command)
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }
}

/// iPhone Duo's vertical action rail on the trailing hardware edge, under the system clock:
/// overview, files, terminal and settings, then New conversation below it.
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
        if case .files = nav.route { return true }
        return false
    }
    private var isTerminal: Bool {
        if case .terminal = nav.route { return true }
        return false
    }

    var body: some View {
        let activeTab = orb.tab(nav.tab)
        let whereName = activeTab?.where ?? (activePeer == orb.state.here ? device : (orb.machine(activePeer)?.name ?? device))

        VStack(spacing: 12) {
            VStack(spacing: 4) {
                railButton("Overview", active: nav.overview) {
                    if nav.overview { nav.overview = false } else { nav.showOverview() }
                } icon: {
                    GridIcon(color: nav.overview ? Ink.fg : Ink.mute, size: 17)
                }

                railButton("Files", active: isFiles) {
                    nav.openRoute(.files(peer: activePeer, path: activeCWD))
                } icon: { FolderIcon(color: isFiles ? Ink.fg : Ink.mute, size: 18) }

                railButton("Terminal", active: isTerminal) {
                    nav.openRoute(.terminal(peer: activePeer, cwd: activeCWD, label: whereName))
                } icon: { TerminalIcon(color: isTerminal ? Ink.fg : Ink.mute, size: 18) }

                railButton("Settings", active: nav.settings != nil) {
                    nav.settings = nav.settings == nil ? [] : nil
                } icon: { SettingsGlyph(section: .general, color: nav.settings != nil ? Ink.fg : Ink.mute, size: 18) }
            }
            .padding(.vertical, 6)
            .padding(.horizontal, 4)
            .glassSurface(in: Capsule())
            .shadow(color: .black.opacity(0.06), radius: 8, y: 2)

            Button {
                haptic(.light)
                nav.showHome()
                nav.requestFocus(for: "")
            } label: {
                PlusIcon(color: Ink.fg, size: 18)
                    .frame(width: 48, height: 48)
                    .glassSurface(in: Circle())
                    .shadow(color: .black.opacity(0.06), radius: 8, y: 2)
            }
            .buttonStyle(.press)
            .accessibilityLabel("New conversation")
        }
        .frame(width: max(railWidth, 64))
        .padding(.trailing, compact ? 3 : 6)
        .padding(.bottom, compact ? 18 : 22)
    }

    private func railButton<Icon: View>(_ label: String, active: Bool, action: @escaping () -> Void, @ViewBuilder icon: () -> Icon) -> some View {
        Button {
            haptic(.light)
            action()
        } label: {
            icon()
                .frame(width: 40, height: 40)
                .background(active ? Ink.sunk : .clear, in: Circle())
                .contentShape(Circle())
        }
        .buttonStyle(.press)
        .accessibilityLabel(label)
    }
}

/// iPhone Duo's keyboard-dismiss circle in the trailing hardware rail while the keyboard is up.
private struct DuoKeyboardDismissRail: View {
    let railWidth: CGFloat

    var body: some View {
        VStack(spacing: 0) {
            Button {
                selectionHaptic()
                UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
            } label: {
                Image(systemName: "keyboard.chevron.compact.down")
                    .font(.system(size: 17, weight: .medium))
                    .foregroundStyle(Ink.fg)
                    .frame(width: 48, height: 48)
                    .glassSurface(in: Circle())
                    .shadow(color: .black.opacity(0.06), radius: 8, y: 2)
                    .contentShape(Circle())
            }
            .buttonStyle(.press)
            .accessibilityLabel("Dismiss keyboard")
        }
        .frame(width: max(railWidth, 64))
        .padding(.trailing, 3)
        .padding(.bottom, 14)
    }
}

/// A swipe to the right, begun anywhere on the screen, pulls it along; past a third of the width,
/// or flicked, it lets go and `back` runs. It starts only when the finger moves clearly sideways and
/// never where something scrolls sideways itself (code, tables, pictures, chips), so vertical
/// scrolling, taps and those scrollers keep their gestures.
private struct EdgeBack: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var still
    let back: () -> Void
    @State private var drag: CGFloat = 0
    @State private var width: CGFloat = 0

    func body(content: Content) -> some View {
        content
            .offset(x: drag)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
            .gesture(BackPan(changed: { drag = $0 }, ended: release))
    }

    private func release(_ moved: CGFloat, _ speed: CGFloat) {
        guard drag > 0 else { return }
        if moved > width / 3 || speed > 650 {
            selectionHaptic()
            withAnimation(still ? nil : Motion.drawer(0.22)) { drag = width }
            DispatchQueue.main.asyncAfter(deadline: .now() + (still ? 0 : 0.22)) {
                var quiet = Transaction()
                quiet.disablesAnimations = true
                withTransaction(quiet) {
                    back()
                    drag = 0
                }
            }
        } else {
            withAnimation(still ? nil : Motion.out(0.18)) { drag = 0 }
        }
    }
}

/// The pan behind `EdgeBack`: reports how far right the finger went and, when it lifts, how fast.
private struct BackPan: UIGestureRecognizerRepresentable {
    let changed: (CGFloat) -> Void
    let ended: (_ moved: CGFloat, _ speed: CGFloat) -> Void

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> UIPanGestureRecognizer {
        let g = UIPanGestureRecognizer()
        g.maximumNumberOfTouches = 1
        g.delegate = context.coordinator
        return g
    }

    func handleUIGestureRecognizerAction(_ g: UIPanGestureRecognizer, context: Context) {
        let moved = Swift.max(0, g.translation(in: g.view).x)
        switch g.state {
        case .began, .changed: changed(moved)
        case .ended: ended(moved, g.velocity(in: g.view).x)
        case .cancelled, .failed: ended(0, 0)
        default: break
        }
    }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard let pan = g as? UIPanGestureRecognizer, let root = pan.view else { return false }
            let v = pan.velocity(in: root)
            guard v.x > 0, v.x > abs(v.y) * 1.5 else { return false }
            var hit = root.hitTest(pan.location(in: root), with: nil)
            while let view = hit, view !== root {
                if let s = view as? UIScrollView, s.isScrollEnabled, s.contentSize.width > s.bounds.width + 1 { return false }
                hit = view.superview
            }
            return true
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }
}

extension View {
    func edgeBack(_ back: @escaping () -> Void) -> some View { modifier(EdgeBack(back: back)) }
}

/// Bottom sheet for renaming a conversation or device.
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
            Caps("Rename")
            HStack(spacing: 10) {
                TextField("Name", text: $text)
                    .font(.sans(17, .medium))
                    .textFieldStyle(.plain)
                    .focused($focused)
                    .onSubmit { save() }
                    .padding(.horizontal, 12)
                    .frame(minHeight: 40)
                    .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                OrbButton(label: "Save", inverted: true) { save() }
            }
            Spacer()
        }
        .padding(Metric.margin)
        .background(Ink.panel)
        .font(.sans())
        .foregroundStyle(Ink.fg)
        .presentationDetents([.height(150)])
        .presentationDragIndicator(.visible)
        .presentationBackground(Ink.panel)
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
