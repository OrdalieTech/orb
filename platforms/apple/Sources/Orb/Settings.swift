import CoreImage.CIFilterBuiltins
import SwiftUI
#if os(iOS) && !targetEnvironment(macCatalyst)
import VisionKit
#endif

/// Settings: the providers and accounts of each machine, Mitosis and its devices, and Orb's plugins.
struct Preferences: View {
    @Environment(Nav.self) private var nav
    var body: some View {
        @Bindable var nav = nav
        TabView(selection: $nav.pane) {
            Providers().page("Providers").tabItem { Label("Providers", systemImage: "key") }.tag("providers")
            Devices().page("Mitosis").tabItem { Label("Mitosis", systemImage: "point.3.connected.trianglepath.dotted") }.tag("pair")
            Plugins().page("Plugins").tabItem { Label("Plugins", systemImage: "puzzlepiece.extension") }.tag("plugins")
            MCPView().page("MCP").tabItem { Label("MCP", systemImage: "server.rack") }.tag("mcp")
        }
        .font(.mono())
    }
}

extension View {
    /// A pane of Settings: on the phone, a page of the sheet, titled, that Done closes.
    @ViewBuilder func page(_ title: String) -> some View {
        modifier(Page(title: title))
    }
}

private struct Page: ViewModifier {
    let title: String
    @Environment(\.dismiss) private var dismiss
    func body(content: Content) -> some View {
        NavigationStack {
            content.navigationTitle(title).navigationBarTitleDisplayMode(.inline).toolbar { Button("Done") { dismiss() } }
        }
    }
}

/// Every provider a machine offers and its accounts, as Internet Accounts shows them: the list at
/// left, ready ones first, and what the selected one holds and offers at right; with none
/// selected, every account's quota on one screen.
private struct Providers: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @State private var providers: [Provider] = []
    @State private var accounts: [Account] = []
    @State private var selected: String? = nil
    @State private var search = ""
    @State private var note = ""

    /// The machine shown: "" is this device.
    private var machine: String { nav.machine }
    private var here: String { machine.isEmpty ? orb.state.here : machine }

    var body: some View {
        split
            .task(id: machine) { await load() }
        .onChange(of: orb.state.login?.state) { if orb.state.login?.state == "done" { Task { await load() } } }
        .sheet(isPresented: .constant(orb.state.login != nil)) {
            if let l = orb.state.login { SignIn(l: l, remote: l.machine != orb.state.here) }
        }
    }

    /// The providers; what one holds is a page it opens.
    @ViewBuilder private var split: some View {
        list.navigationDestination(for: String.self) { form($0) }
    }

    private var list: some View {
        let shown = providers.filter { search.isEmpty || $0.name.localizedCaseInsensitiveContains(search) }
        return VStack(spacing: 8) {
            Picker("Machine", selection: Bindable(nav).machine) {
                ForEach(orb.home.machines.filter { $0.here || $0.launch }) { Text($0.name).tag($0.here ? "" : $0.id) }
            }
            .labelsHidden()
            TextField("Search providers", text: $search).textFieldStyle(.roundedBorder)
            List(selection: $selected) {
                group("Ready", shown.filter(\.ready))
                group("Your subscription", shown.filter { !$0.ready && $0.methods.contains(where: \.account) })
                group("API key", shown.filter { !$0.ready && !$0.methods.contains(where: \.account) })
            }
            .listStyle(.sidebar)
            .overlay { if providers.isEmpty { ProgressView() } }
        }
    }

    private func form(_ id: String?) -> some View {
        Form {
            if !note.isEmpty { Text(note).foregroundStyle(Ink.rupture) }
            if let p = providers.first(where: { $0.id == id }) { detail(p) } else { quotas }
        }
        .formStyle(.grouped)
    }

    @ViewBuilder private func group(_ name: String, _ rows: [Provider]) -> some View {
        if !rows.isEmpty {
            Section(name) {
                ForEach(rows) { p in
                    let label = Label(p.name, systemImage: p.ready ? "checkmark.circle.fill" : p.methods.contains(where: \.account) ? "person.crop.circle" : "key")
                        .badge(p.ready ? p.models : 0)
                    NavigationLink(value: p.id) { label }
                }
            }
        }
    }

    @ViewBuilder private func detail(_ p: Provider) -> some View {
        Section {
            LabeledContent("Status", value: p.ready ? "Ready · \(p.holds)" : "Not signed in")
            if p.ready { LabeledContent("Models", value: "\(p.models)") }
        } header: { Text(p.name).font(.mono(Size.body + 4, .semibold)) }
        Section("Sign in") {
            ForEach(p.methods, id: \.self) { m in
                LabeledContent {
                    Button(m.account ? (p.ready ? "Sign In Again" : "Sign In…") : (p.ready ? "Replace Key…" : "Add Key…")) {
                        note = ""
                        orb.send("login", ["machine": here, "provider": p.id, "auth": m.auth])
                    }
                } label: {
                    Text(m.label)
                    Text(m.about)
                }
            }
            // Only Orb's own store; a credential configured elsewhere is changed there.
            if p.ready {
                if p.status == "oauth" || p.source == "stored" {
                    Button(p.status == "oauth" ? "Sign Out" : "Remove Key", role: .destructive) { Task { note = await run("logout", ["machine": here, "provider": p.id]); await load() } }
                } else {
                    Text("Configured outside Orb (\(p.source)): change it there.").foregroundStyle(Ink.meta)
                }
            }
        }
        let mine = accounts.filter { $0.provider == p.id }
        if !mine.isEmpty { Section("Accounts") { ForEach(mine.indices, id: \.self) { account(mine[$0]) } } }
    }

    /// Every account's plan windows on one screen, as the TUI's Providers view shows them.
    @ViewBuilder private var quotas: some View {
        if accounts.isEmpty {
            ContentUnavailableView("Choose a provider", systemImage: "key", description: Text("Sign in with an account or add an API key; accounts and their quotas show here."))
        } else {
            // An account's id is its provider's: two providers may each have a "default".
            Section("Accounts · quota left") { ForEach(accounts.indices, id: \.self) { account(accounts[$0]) } }
        }
    }

    private func account(_ a: Account) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label(a.name, systemImage: a.active ? "person.crop.circle.badge.checkmark" : "person.crop.circle")
                    .fontWeight(a.active ? .semibold : .regular)
                Text(dotted(a.provider_name, a.plan.capitalized)).foregroundStyle(Ink.meta)
                Spacer()
                if a.active { Text("in use").foregroundStyle(Ink.meta) } else {
                    Button("Use") { Task { note = await run("account", ["machine": here, "provider": a.provider, "account": a.id]); await load() } }
                }
            }
            ForEach(a.windows, id: \.self) { Quota(w: $0) }
        }
        .padding(.vertical, 2)
    }

    private func load() async {
        let here = here
        async let p = try? orb.ask("providers", ["machine": here], as: [Provider].self)
        async let a = try? orb.ask("accounts", ["machine": here], as: [Account].self)
        providers = await p ?? providers
        accounts = await a ?? accounts
    }

    private func run(_ intent: String, _ args: [String: Any]) async -> String {
        do { _ = try await orb.ask(intent, args); return "" } catch { return error.localizedDescription }
    }
}

/// One plan window: what is left as a gauge, in the rupture red once it runs low, and when it resets.
struct Quota: View {
    let w: Window
    var body: some View {
        HStack(spacing: 10) {
            Text(w.name).foregroundStyle(Ink.meta).frame(width: 64, alignment: .leading)
            Gauge(value: min(max(w.left, 0), 100), in: 0...100) {}.gaugeStyle(.linearCapacity).labelsHidden()
                .tint(w.left < 15 ? Ink.rupture : w.left < 40 ? .orange : Ink.fg)
            Text("\(Int(w.left))%").monospacedDigit().frame(width: 40, alignment: .trailing)
            Group {
                if w.resets > 0 { Text(Date(timeIntervalSince1970: Double(w.resets) / 1000), style: .relative) } else { Text("") }
            }
            .foregroundStyle(Ink.meta).frame(width: 96, alignment: .trailing)
        }
        .font(.mono(Size.small))
    }
}

/// A sign-in a machine runs: a browser page, a device code, or a question, as the TUI shows them.
private struct SignIn: View {
    @Environment(Orb.self) private var orb
    @Environment(\.openURL) private var openURL
    let l: Login, remote: Bool
    @State private var text = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Caps("sign in · \(l.provider)")
            switch l.state {
            case "browser":
                Text("Continue in the browser").font(.mono(Size.body + 4, .semibold))
                // A machine signing in over Mitosis listens on its own localhost: the code or final URL comes back by paste.
                Text(remote ? "Finish on the page that opened, then paste the code it shows or the final redirect URL here." : "Finish on the page that opened; it comes back to Orb by itself.").foregroundStyle(Ink.mute)
                Button("Open the page again") { open(l.url) }
                if let p = l.prompt, p.kind == "manual_code" { answer(p) }
            case "code":
                Text("Enter this code").foregroundStyle(Ink.mute)
                Text(l.code).font(.mono(30, .bold)).textSelection(.enabled)
                Text("It is on your clipboard. The page is " + l.url.replacingOccurrences(of: "https://", with: "")).foregroundStyle(Ink.meta)
                Button("Open the page") { open(l.url) }
            case "asking":
                if let p = l.prompt {
                    if p.options.isEmpty { answer(p) } else {
                        Text(p.message).foregroundStyle(Ink.mute)
                        ForEach(p.options, id: \.self) { o in Button(o.label) { orb.send("login.answer", ["text": o.id]) } }
                    }
                }
            case "done":
                Text("Signed in").font(.mono(Size.body + 4, .semibold))
                Text(remote ? "That machine holds the new credential; its conversations can use the models now." : "Orb holds the new credential; its models are in the model menu.").foregroundStyle(Ink.mute)
            case "failed":
                Text(l.detail.isEmpty ? "Sign-in failed" : l.detail).foregroundStyle(Ink.rupture)
            default:
                HStack { ProgressView().controlSize(.small); Text(l.detail.isEmpty ? "starting…" : l.detail).foregroundStyle(Ink.mute) }
            }
            if !l.detail.isEmpty && !["failed", "starting"].contains(l.state) { Text(l.detail).font(.mono(Size.small)).foregroundStyle(Ink.meta) }
            HStack {
                Spacer()
                Button(["done", "failed"].contains(l.state) ? "Close" : "Cancel") { orb.send("login.cancel") }.keyboardShortcut(.cancelAction)
            }
        }
        .padding(24)
        .font(.mono())
        .onChange(of: l.url, initial: true) { if ["browser", "code"].contains(l.state) { open(l.url) } }
        .onChange(of: l.code, initial: true) {
            // The code rides the clipboard to the page.
            if !l.code.isEmpty { copy(l.code) }
        }
    }

    private func answer(_ p: Prompt) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(p.message).foregroundStyle(Ink.mute)
            HStack {
                Group {
                    if p.kind == "secret" { SecureField(p.placeholder, text: $text) } else { TextField(p.placeholder, text: $text) }
                }
                .textFieldStyle(.roundedBorder)
                .onSubmit(save)
                Button("Save", action: save).keyboardShortcut(.defaultAction)
            }
        }
    }

    private func save() {
        guard !text.trimmingCharacters(in: .whitespaces).isEmpty else { return }
        orb.send("login.answer", ["text": text.trimmingCharacters(in: .whitespaces)])
        text = ""
    }

    private func open(_ url: String) { if let u = URL(string: url), !url.isEmpty { openURL(u) } }
}

/// Mitosis: this device's devices, pairing one by code either way, and approving by fingerprint.
private struct Devices: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @State private var code = ""
    @State private var scanning = false
    @State private var error = ""
    @State private var updating: [String: String] = [:]
    @State private var forgetting: Machine? = nil
    @State private var naming: Machine? = nil
    @State private var name = ""

    var body: some View {
        Form {
            Section("Devices") {
                let peers = orb.home.machines.filter { !$0.here }
                if peers.isEmpty {
                    ContentUnavailableView("No device yet", systemImage: "point.3.connected.trianglepath.dotted", description: Text(local ? "Invite one below, or join one that ran orb mitosis." : "Join a computer: scan the code its Orb app or orb mitosis shows."))
                }
                ForEach(peers) { m in
                    HStack {
                        Label {
                            Text(m.name).fontWeight(m.connected ? .semibold : .regular)
                            Text(dotted(m.connected ? "\(m.running.count) running" : "disconnected", String(m.id.split(separator: ":").last?.prefix(6) ?? ""), m.version.isEmpty ? "" : "orb " + m.version, updating[m.id] ?? ""))
                        } icon: {
                            Image(systemName: m.launch ? "desktopcomputer" : "iphone").symbolEffect(.pulse, isActive: m.running.contains(where: \.busy))
                                .foregroundStyle(m.connected ? Ink.fg : Ink.rule)
                        }
                        Spacer()
                        // A device behind the latest release updates from here (its Orb swaps itself and restarts Mitosis).
                        if m.connected, orb.state.behind(m.version), updating[m.id] == nil {
                            Button("Update") {
                                updating[m.id] = "updating to \(orb.state.latest)…"
                                Task {
                                    do { updating[m.id] = try await orb.ask("update", ["machine": m.id], as: String.self) } catch { updating[m.id] = error.localizedDescription }
                                }
                            }
                        }
                        Button("Rename…") { name = m.name; naming = m }
                        Button("Forget…") { forgetting = m }
                    }
                    .contextMenu {
                        Menu("Color") {
                            Button("Auto") { orb.send("hue", ["machine": m.id, "hue": 0]) }
                            Divider()
                            ForEach(Array(Ink.hueNames.enumerated()), id: \.offset) { idx, cname in
                                Button(cname) { orb.send("hue", ["machine": m.id, "hue": idx + 1]) }
                            }
                        }
                        Button("Rename…") { name = m.name; naming = m }
                        Button("Forget…", role: .destructive) { forgetting = m }
                    }
                }
            }
            if local {
                Section("Invite a device") {
                    if let inv = orb.state.invitation {
                        let expires = Date(timeIntervalSince1970: TimeInterval(inv.expires))
                        LabeledContent("Single use, for") { Text(timerInterval: .now...max(.now, expires), countsDown: true).monospacedDigit() }
                        // A phone scans the code; a computer runs the command.
                        HStack(alignment: .top, spacing: 16) {
                            if let qr = qr(inv.code) { Image(decorative: qr, scale: 1).interpolation(.none).resizable().frame(width: 168, height: 168) }
                            VStack(alignment: .leading, spacing: 10) {
                                Text("orb mitosis join " + inv.code).font(.mono(Size.small)).textSelection(.enabled).lineLimit(4)
                                HStack {
                                    Button("Copy Command") { copy("orb mitosis join " + inv.code) }
                                    ShareLink(item: "orb mitosis join " + inv.code)
                                }
                                Text("You approve it here by fingerprint once it runs the command.").font(.mono(Size.small)).foregroundStyle(Ink.meta)
                            }
                        }
                    } else {
                        Button("Create an Invitation") { orb.send("invite") }
                    }
                }
            }
            Section("Join a device") {
                switch orb.state.joining {
                case "":
                    #if os(iOS) && !targetEnvironment(macCatalyst)
                    if DataScannerViewController.isSupported {
                        Button("Scan the Code") { scanning = true }
                            .sheet(isPresented: $scanning) { Scanner { code = $0; scanning = false; pair() }.ignoresSafeArea() }
                    }
                    #endif
                    TextField("orb-mitosis:v1:…", text: $code, axis: .vertical).lineLimit(2...4).font(.mono(Size.small))
                    HStack {
                        PasteButton(payloadType: String.self) { code = $0.first ?? code }
                        Button("Pair", action: pair).disabled(code.isEmpty)
                    }
                    if !error.isEmpty { Text(error).foregroundStyle(Ink.rupture) }
                case "paired":
                    Text("Paired. Its conversations appear in the sidebar.")
                    Button("Done") { code = ""; orb.send("join.cancel") }
                default:
                    // The fingerprint exactly as the terminal prints it, its start large enough to compare at a glance.
                    Text(orb.state.joining == "claiming" ? "Reaching the device…" : "On the device, answer y. It shows \(device) as").foregroundStyle(Ink.mute)
                    Text(String(orb.state.here.split(separator: ":").last?.prefix(8) ?? "")).font(.mono(26, .bold))
                    Text(orb.state.here).font(.mono(Size.small)).foregroundStyle(Ink.meta).textSelection(.enabled)
                    Button("Cancel") { orb.send("join.cancel") }
                }
            }
            Section(device.prefix(1).uppercased() + device.dropFirst()) {
                Text(orb.state.here).font(.mono(Size.small)).foregroundStyle(Ink.mute).textSelection(.enabled)
                Text("Each device is approved by fingerprint on its own screen. Pairs stay paired and reconnect by themselves; Forget revokes one.")
                    .font(.mono(Size.small)).foregroundStyle(Ink.meta)
            }
        }
        .formStyle(.grouped)
        // A code opened as a link pairs at once.
        .onChange(of: nav.code, initial: true) {
            guard !nav.code.isEmpty else { return }
            code = nav.code
            nav.code = ""
            pair()
        }
        .alert("Rename this device", isPresented: .constant(naming != nil), presenting: naming) { m in
            TextField("name", text: $name)
            Button("Rename") { orb.send("rename", ["machine": m.id, "name": name]); naming = nil }
            Button("Use Its Own Name") { orb.send("rename", ["machine": m.id, "name": ""]); naming = nil }
            Button("Cancel", role: .cancel) { naming = nil }
        } message: { _ in Text("The name it shows under on \(device), until you give it back its own.") }
        .confirmationDialog("Forget this device?", isPresented: .constant(forgetting != nil), presenting: forgetting) { m in
            Button("Forget \(m.name)", role: .destructive) { orb.send("forget", ["machine": m.id]); forgetting = nil }
            Button("Cancel", role: .cancel) { forgetting = nil }
        } message: { _ in Text("It loses its access to \(device); pairing again takes a new code.") }
    }

    private func pair() {
        error = ""
        Task {
            do { _ = try await orb.ask("join", ["text": code]) } catch where error.localizedDescription != "cancelled" { self.error = error.localizedDescription } catch {}
        }
    }
}

/// A QR code of [text], one pixel a module, drawn sharp at any size.
private func qr(_ text: String) -> CGImage? {
    let filter = CIFilter.qrCodeGenerator()
    filter.message = Data(text.utf8)
    guard let code = filter.outputImage else { return nil }
    return CIContext().createCGImage(code, from: code.extent)
}

#if os(iOS) && !targetEnvironment(macCatalyst)
/// The camera, reading the first pairing code it sees.
private struct Scanner: UIViewControllerRepresentable {
    let found: (String) -> Void

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let scanner = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], isHighlightingEnabled: true)
        scanner.delegate = context.coordinator
        DispatchQueue.main.async { try? scanner.startScanning() }
        return scanner
    }

    func updateUIViewController(_ scanner: DataScannerViewController, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(found: found) }

    @MainActor final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        let found: (String) -> Void
        init(found: @escaping (String) -> Void) { self.found = found }

        func dataScanner(_ scanner: DataScannerViewController, didAdd items: [RecognizedItem], allItems: [RecognizedItem]) {
            for case .barcode(let code) in items {
                guard let text = code.payloadStringValue, text.hasPrefix("orb-mitosis:") else { continue }
                scanner.stopScanning()
                return found(text)
            }
        }
    }
}
#endif

/// Orb's bundled plugins on a machine, and their choices. Each one only ever renders into a slot
/// or raises an interrupt.
private struct Plugins: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @State private var list: [Plugin] = []
    @State private var note = ""
    private var here: String { nav.machine.isEmpty ? orb.state.here : nav.machine }

    var body: some View {
        Form {
            Section {
                Picker("Machine", selection: Bindable(nav).machine) {
                    ForEach(orb.home.machines.filter { $0.here || $0.launch }) { Text($0.name).tag($0.here ? "" : $0.id) }
                }
                if !note.isEmpty { Text(note).foregroundStyle(Ink.rupture) }
            }
            Section {
                ForEach(list) { p in
                    Toggle(isOn: Binding { p.on } set: { change(["name": p.name, "on": $0]) }) {
                        Text(p.name)
                        Text(p.about).font(.mono(Size.small)).foregroundStyle(Ink.meta)
                    }
                    if p.on {
                        ForEach(p.choices, id: \.key) { c in
                            Picker(c.key, selection: Binding { c.value } set: { change(["name": p.name, "key": c.key, "value": $0]) }) {
                                ForEach(c.values, id: \.self) { Text($0).tag($0) }
                            }
                            .pickerStyle(.segmented)
                            .padding(.leading, 16)
                        }
                    }
                }
            } footer: {
                Text("An Orb reads its plugins when it starts: those open in this app reopen with a change at their next message.")
                    .font(.mono(Size.small)).foregroundStyle(Ink.meta)
            }
        }
        .formStyle(.grouped)
        .overlay { if list.isEmpty && note.isEmpty { ProgressView() } }
        .task(id: here) { list = []; await load() }
    }

    private func change(_ args: [String: Any]) {
        let here = here
        Task {
            do { _ = try await orb.ask("plugin", args.merging(["machine": here]) { a, _ in a }); note = "" } catch { note = error.localizedDescription }
            await load()
        }
    }

    private func load() async {
        do { list = try await orb.ask("plugins", ["machine": here], as: [Plugin].self) } catch { note = error.localizedDescription }
    }
}

/// MCP servers configured on a machine: enable/disable, OAuth sign-in/out, remove, and add remote or local servers.
struct MCPView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @State private var servers: [MCPServer] = []
    @State private var errors: [String] = []
    @State private var loading = true
    @State private var note = ""
    @State private var adding = false
    @State private var remoteMode = true
    @State private var name = ""
    @State private var url = ""
    @State private var command = ""
    @State private var token = ""

    private var here: String { nav.machine.isEmpty ? orb.state.here : nav.machine }

    var body: some View {
        Form {
            Section {
                Picker("Machine", selection: Bindable(nav).machine) {
                    ForEach(orb.home.machines.filter { $0.here || $0.launch }) { Text($0.name).tag($0.here ? "" : $0.id) }
                }
                if !note.isEmpty { Text(note).foregroundStyle(Ink.rupture) }
                ForEach(errors, id: \.self) { e in
                    Text(e).font(.mono(Size.small)).foregroundStyle(Ink.rupture)
                }
            }

            Section("Servers") {
                if !loading && servers.isEmpty {
                    Text("No MCP servers configured.").foregroundStyle(Ink.meta)
                }
                ForEach(servers) { s in
                    serverRow(s)
                }
            }

            Section {
                DisclosureGroup("Add MCP server", isExpanded: $adding) {
                    Picker("Type", selection: $remoteMode) {
                        Text("Remote URL").tag(true)
                        Text("Local command").tag(false)
                    }
                    .pickerStyle(.segmented)
                    TextField("Name (e.g. linear)", text: $name)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    if remoteMode {
                        TextField("https://mcp.example.com", text: $url)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .keyboardType(.URL)
                        SecureField("Bearer token (optional)", text: $token)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                    } else {
                        TextField("Command (e.g. npx -y @modelcontextprotocol/server-filesystem .)", text: $command)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                    }
                    Button("Add") { addServer() }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || (remoteMode ? url.trimmingCharacters(in: .whitespaces).isEmpty : command.trimmingCharacters(in: .whitespaces).isEmpty))
                }
            } footer: {
                Text("Public https:// servers and OAuth sign-ins sync automatically across Mitosis.")
                    .font(.mono(Size.small)).foregroundStyle(Ink.meta)
            }
        }
        .formStyle(.grouped)
        .overlay { if loading && servers.isEmpty && note.isEmpty { ProgressView() } }
        .task(id: here) { await load() }
        .onChange(of: orb.state.login?.state) {
            if orb.state.login?.state == "done", orb.state.login?.provider.hasPrefix("mcp:") == true {
                Task { await load() }
            }
        }
        .sheet(isPresented: .constant(orb.state.login?.provider.hasPrefix("mcp:") == true)) {
            if let l = orb.state.login { SignIn(l: l, remote: l.machine != orb.state.here) }
        }
    }

    private func serverRow(_ s: MCPServer) -> some View {
        let needsAuth = s.enabled && s.oauth && !s.signed_in
        let target = !s.target.isEmpty ? s.target : (!s.url.isEmpty ? s.url : s.command)
        let status: String = {
            if !s.enabled { return "disabled" }
            if s.oauth && s.signed_in { return s.synced ? "signed in · synced" : "signed in" }
            if s.oauth { return "needs sign-in" }
            if s.transport == "stdio" { return "local · stdio" }
            return s.synced ? "ready · synced" : "ready"
        }()
        let subtitle = needsAuth ? "needs sign-in" : (target.isEmpty ? status : "\(target) · \(status)")

        return HStack(spacing: 12) {
            Circle()
                .fill(!s.enabled ? Ink.rule : (needsAuth ? Ink.rupture : Ink.fg))
                .frame(width: 8, height: 8)
            VStack(alignment: .leading, spacing: 2) {
                Text(s.name)
                    .fontWeight(s.enabled ? .semibold : .regular)
                    .foregroundStyle(s.enabled ? Ink.fg : Ink.mute)
                    .lineLimit(1)
                Text(subtitle)
                    .font(.mono(Size.small))
                    .foregroundStyle(needsAuth ? Ink.rupture : Ink.meta)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            if needsAuth {
                Button("sign in") {
                    note = ""
                    orb.send("login", ["machine": here, "provider": "mcp:" + s.name, "auth": "oauth"])
                }
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(Ink.rupture)
                .buttonStyle(.plain)
            }
            Toggle(s.name, isOn: Binding { s.enabled } set: { on in
                run("mcp.toggle", ["machine": here, "name": s.name, "on": on])
            })
            .labelsHidden()
        }
        .padding(.vertical, 2)
        .contextMenu {
            if s.oauth && !s.signed_in {
                Button("Sign In") {
                    note = ""
                    orb.send("login", ["machine": here, "provider": "mcp:" + s.name, "auth": "oauth"])
                }
            } else if s.oauth && s.signed_in {
                Button("Sign Out") {
                    run("mcp.logout", ["machine": here, "name": s.name])
                }
            }
            Button("Remove", role: .destructive) {
                run("mcp.remove", ["machine": here, "name": s.name])
            }
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            Button("Remove", role: .destructive) {
                run("mcp.remove", ["machine": here, "name": s.name])
            }
            if s.oauth && s.signed_in {
                Button("Sign Out") {
                    run("mcp.logout", ["machine": here, "name": s.name])
                }
                .tint(.secondary)
            }
        }
    }

    private func addServer() {
        let trimmedName = name.trimmingCharacters(in: .whitespaces)
        let trimmedUrl = url.trimmingCharacters(in: .whitespaces)
        let parts = command.trimmingCharacters(in: .whitespaces).split(whereSeparator: \.isWhitespace).map(String.init)
        let args: [String: Any] = [
            "machine": here,
            "name": trimmedName,
            "url": remoteMode ? trimmedUrl : "",
            "command": remoteMode ? "" : (parts.first ?? ""),
            "args": remoteMode ? [] : Array(parts.dropFirst()),
            "token": remoteMode ? token.trimmingCharacters(in: .whitespaces) : "",
        ]
        Task {
            do {
                _ = try await orb.ask("mcp.add", args)
                note = ""
                name = ""
                url = ""
                command = ""
                token = ""
                adding = false
                await load()
            } catch {
                note = error.localizedDescription
            }
        }
    }

    private func run(_ intent: String, _ args: [String: Any]) {
        Task {
            do {
                _ = try await orb.ask(intent, args)
                note = ""
            } catch {
                note = error.localizedDescription
            }
            await load()
        }
    }

    private func load() async {
        loading = true
        do {
            let reply = try await orb.ask("mcp", ["machine": here], as: MCPListReply.self)
            servers = reply.servers
            errors = reply.errors
            note = ""
        } catch {
            note = error.localizedDescription
        }
        loading = false
    }
}
