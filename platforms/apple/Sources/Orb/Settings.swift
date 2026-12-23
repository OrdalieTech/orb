import CoreImage.CIFilterBuiltins
import OrbKit
import SafariServices
import SwiftUI
#if os(iOS) && !targetEnvironment(macCatalyst)
import VisionKit
#endif

/// Providers & Accounts screen for any machine (this iPhone included), matching Android Providers.kt.
struct ProvidersScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String

    @State private var providers: [Provider] = []
    @State private var accounts: [Account] = []
    @State private var query = ""
    @State private var switching: String? = nil
    @State private var note = ""

    private var targetPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var machineName: String {
        if targetPeer == orb.state.here { return device }
        return orb.machine(targetPeer)?.name ?? "that device"
    }

    var body: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        let shown = providers.filter { q.isEmpty || $0.name.localizedCaseInsensitiveContains(q) || $0.id.localizedCaseInsensitiveContains(q) }
        let shownAccts = accounts.filter { q.isEmpty || $0.name.localizedCaseInsensitiveContains(q) || $0.provider_name.localizedCaseInsensitiveContains(q) }

        VStack(spacing: 0) {
            ScreenHeader(
                title: "Providers",
                sub: dotted(machineName, providers.isEmpty ? "reading providers…" : "\(providers.filter(\.ready).count) ready · \(providers.count) available"),
                hue: orb.hueIndex(targetPeer),
                back: { nav.popSetting() }
            )

            // Search field
            HStack(spacing: 8) {
                SearchIcon(color: Ink.meta, size: 14)
                TextField("Anthropic, OpenAI, Gemini…", text: $query)
                    .font(.sans(Size.body))
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                if !query.isEmpty {
                    Button { query = "" } label: { CloseIcon(color: Ink.meta, size: 11).frame(width: 24, height: 24) }
                        .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 14).frame(minHeight: 44)
            .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
            .padding(.horizontal, Metric.margin)
            .padding(.bottom, 14)

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 22) {
                    if !shownAccts.isEmpty {
                        SettingsGroup("accounts · quota left") {
                            ForEach(Array(shownAccts.enumerated()), id: \.offset) { _, a in
                                accountRow(a)
                            }
                        }
                        if !note.isEmpty {
                            Text(note).font(.mono(Size.small)).foregroundStyle(Ink.failInk)
                        }
                    }

                    providerSection("ready", rows: shown.filter(\.ready))
                    providerSection("your subscription", rows: shown.filter { !$0.ready && $0.methods.contains(where: \.account) })
                    providerSection("api key", rows: shown.filter { !$0.ready && !$0.methods.contains(where: \.account) })
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
        }
        .task(id: targetPeer) { await load() }
        .onChange(of: orb.state.login?.state) { _, st in
            if st == "done" { Task { await load() } }
        }
    }

    @ViewBuilder private func providerSection(_ title: String, rows: [Provider]) -> some View {
        if !rows.isEmpty {
            SettingsGroup(title) {
                ForEach(rows) { pr in
                    let sub = pr.ready ? pr.holds : pr.methods.map { $0.account ? "account" : "api key" }.joined(separator: " · ")
                    let state = pr.ready ? "\(pr.models) model\(pr.models == 1 ? "" : "s")" : (pr.methods.contains(where: \.account) ? "sign in ›" : "add key ›")
                    lineRow(title: pr.name, sub: sub, state: state, active: pr.ready) {
                        nav.openSetting(.vendor(id: pr.id, peer: targetPeer))
                    }
                }
            }
        }
    }

    private func lineRow(title: String, sub: String, state: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button {
            haptic(.light)
            action()
        } label: {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.sans(14)).foregroundStyle(active ? Ink.fg : Ink.mute).lineLimit(1)
                    if !sub.isEmpty {
                        Text(sub).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Text(state).font(.mono(12.5)).foregroundStyle(active ? Ink.fg : Ink.meta).lineLimit(1)
            }
            .settingsRow()
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
    }

    private func accountRow(_ a: Account) -> some View {
        let key = "\(a.provider)/\(a.id)"
        let busy = switching == key
        return Button {
                guard !busy else { return }
                haptic(.light)
                if a.reconnects { return nav.openSetting(.vendor(id: a.provider, peer: targetPeer)) }
                switching = key
                note = ""
                Task {
                    do {
                        _ = try await orb.ask("account", ["machine": targetPeer, "provider": a.provider, "account": a.id])
                    } catch { note = error.localizedDescription }
                    await load()
                    switching = nil
                }
        } label: {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 12) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(a.name).font(.sans(14)).foregroundStyle(a.active ? Ink.fg : Ink.mute).lineLimit(1)
                        Text(dotted(String(a.provider_name.prefix { $0 != "(" }).trimmingCharacters(in: .whitespaces), a.plan.capitalized))
                            .font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
                        if !a.pauseWords.isEmpty {
                            Text(a.pauseWords).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    Text(busy ? "switching…" : a.reconnects ? "reconnect ›" : (a.active ? "in use" : "use ›"))
                        .font(.mono(12.5))
                        .foregroundStyle(a.active ? Ink.fg : Ink.meta)
                }
                ForEach(a.drawn, id: \.self) { QuotaRow(w: $0) }
            }
            .settingsRow()
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
    }

    private func load() async {
        let p = targetPeer
        async let provs = try? orb.ask("providers", ["machine": p], as: [Provider].self)
        async let accts = try? orb.ask("accounts", ["machine": p], as: [Account].self)
        if let res = await provs { providers = res }
        if let res = await accts { accounts = res }
    }
}

extension Account {
    /// Why Orb leaves it out and when it tries it again; empty while it uses it.
    var pauseWords: String {
        switch paused {
        case "refused": "not connected, next try \(due.resetClock)"
        case "limit": "limit reached, next try \(due.resetClock)"
        default: ""
        }
    }
}

/// One plan window: the share left as a bar over its track (coloured by the share used, as the
/// orbits are), the percent left and the reset clock.
struct QuotaRow: View {
    let w: Window
    var body: some View {
        let tint = Ink.plan(min(max((100 - w.left) / 100, 0), 1))
        HStack(spacing: 10) {
            Text(w.name).foregroundStyle(Ink.meta).frame(width: 66, alignment: .leading).lineLimit(1)
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    RoundedRectangle(cornerRadius: 2).fill(Ink.track)
                    RoundedRectangle(cornerRadius: 2).fill(tint).frame(width: g.size.width * CGFloat(min(max(w.left, 0), 100) / 100))
                }
            }
            .frame(height: 4)
            Text("\(Int(w.left.rounded()))%").monospacedDigit().foregroundStyle(tint).frame(width: 38, alignment: .trailing)
            if w.resets > 0 {
                Text(w.resets.resetClock).foregroundStyle(Ink.meta).frame(width: 68, alignment: .trailing).lineLimit(1)
            }
        }
        .font(.mono(Size.label))
    }
}

/// One provider's sign-in methods, live OAuth / device-code / API-key flow, and sign-out.
struct VendorScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let id: String
    let peer: String

    @State private var provider: Provider? = nil
    @State private var note = ""
    @State private var safariURL: URL? = nil

    private var targetPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var flow: Login? {
        guard let l = orb.state.login, l.provider == id, (l.machine == targetPeer || l.machine.isEmpty) else { return nil }
        return l
    }

    var body: some View {
        let pr = provider ?? Provider(id: id, name: id, methods: [], models: 0, ready: false, holds: "", status: "", source: "")
        VStack(spacing: 0) {
            ScreenHeader(
                title: pr.name,
                sub: pr.methods.map(\.about).filter { !$0.isEmpty }.joined(separator: " · "),
                back: {
                    if let l = flow, !["done", "failed"].contains(l.state) { orb.send("login.cancel") }
                    nav.popSetting()
                }
            )

            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text(pr.ready ? "Ready through \(pr.holds) · \(pr.models) model\(pr.models == 1 ? "" : "s")" : "Not signed in")
                        .font(.mono(Size.body, .medium))
                        .foregroundStyle(pr.ready ? Ink.fg : Ink.mute)

                    if let f = flow, f.state != "failed" {
                        LoginFlowCard(
                            login: f,
                            remote: targetPeer != orb.state.here,
                            onOpenURL: { safariURL = $0 },
                            onAnswer: { orb.send("login.answer", ["text": $0]) },
                            onCancel: { orb.send("login.cancel") }
                        )
                    } else {
                        if let f = flow, f.state == "failed" {
                            Text(f.detail.isEmpty ? "Sign-in failed" : f.detail)
                                .font(.mono(Size.small))
                                .foregroundStyle(Ink.failInk)
                        }
                        ForEach(pr.methods, id: \.self) { m in
                            VStack(alignment: .leading, spacing: 6) {
                                Caps(m.account ? "account" : "api key")
                                Text(m.label).font(.mono(17, .semibold))
                                if !m.about.isEmpty {
                                    Text(m.about).font(.mono(Size.small)).foregroundStyle(Ink.meta)
                                }
                                OrbButton(
                                    label: m.account ? (pr.ready ? "sign in again" : "sign in") : (pr.ready ? "replace key" : "add key"),
                                    inverted: !pr.ready
                                ) {
                                    note = ""
                                    orb.send("login", ["machine": targetPeer, "provider": id, "auth": m.auth])
                                }
                                .padding(.top, 6)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(16)
                            .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
                        }

                        if pr.ready {
                            if pr.status == "oauth" || pr.source == "stored" {
                                OrbButton(label: pr.status == "oauth" ? "sign out" : "remove key", color: Ink.rupture) {
                                    Task {
                                        do {
                                            _ = try await orb.ask("logout", ["machine": targetPeer, "provider": pr.id])
                                            note = pr.status == "oauth" ? "Signed out of \(pr.name)" : "Key removed"
                                            await reload()
                                        } catch { note = error.localizedDescription }
                                    }
                                }
                            } else {
                                Text("Configured outside Orb (\(pr.source)); change it there.")
                                    .font(.sans(Size.small)).foregroundStyle(Ink.meta)
                            }
                        }
                    }

                    if !note.isEmpty {
                        Text(note).font(.mono(Size.small)).foregroundStyle(Ink.mute)
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
        }
        .task(id: "\(targetPeer)|\(id)") { await reload() }
        .onChange(of: flow?.state) { _, st in
            if st == "done" {
                safariURL = nil
                Task { await reload() }
            }
        }
        .sheet(isPresented: Binding(get: { safariURL != nil }, set: { if !$0 { safariURL = nil } })) {
            if let url = safariURL { SafariSheet(url: url).ignoresSafeArea() }
        }
    }

    private func reload() async {
        let list = (try? await orb.ask("providers", ["machine": targetPeer], as: [Provider].self)) ?? []
        provider = list.first { $0.id == id }
        await orb.readDefault(peer: targetPeer)
    }
}

/// Shared sign-in flow view (used by both Providers and MCP OAuth).
struct LoginFlowCard: View {
    let login: Login
    let remote: Bool
    let onOpenURL: (URL) -> Void
    let onAnswer: (String) -> Void
    let onCancel: () -> Void

    @State private var answerText = ""
    @State private var showManual = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            switch login.state {
            case "starting":
                HStack(spacing: 10) {
                    TelemetryLoader(color: Ink.mute, width: 14, height: 11)
                    Text(login.detail.isEmpty ? "starting…" : login.detail).font(.mono(Size.body)).foregroundStyle(Ink.mute)
                }
            case "browser":
                Text("Continue in the browser").font(.sans(Size.title - 2, .semibold))
                Text(remote
                    ? "Finish on the page that opened, then paste the code or final redirect URL here."
                    : "Finish on the page that opened; it redirects straight back to Orb on this iPhone.")
                    .font(.mono(Size.small)).foregroundStyle(Ink.mute)
                HStack(spacing: 8) {
                    OrbButton(label: "open page", inverted: true) {
                        if let u = URL(string: login.url) { onOpenURL(u) }
                    }
                    OrbButton(label: "cancel", action: onCancel)
                }
                if let p = login.prompt, p.kind == "manual_code" {
                    if remote || showManual {
                        promptInput(p)
                    } else {
                        Button("Signing in from another device? Paste code or URL") { showManual = true }
                            .font(.sans(Size.label)).foregroundStyle(Ink.meta).buttonStyle(.plain)
                    }
                }
            case "code":
                Caps("enter this code")
                Button {
                    copy(login.code)
                    haptic(.light)
                } label: {
                    Text(login.code).font(.mono(30, .bold)).foregroundStyle(Ink.fg).textSelection(.enabled)
                }
                .buttonStyle(.plain)
                Text("Copied to clipboard. Page: \(login.url.replacingOccurrences(of: "https://", with: ""))")
                    .font(.sans(Size.small)).foregroundStyle(Ink.mute)
                HStack(spacing: 8) {
                    OrbButton(label: "open page", inverted: true) {
                        if let u = URL(string: login.url) { onOpenURL(u) }
                    }
                    OrbButton(label: "cancel", action: onCancel)
                }
            case "asking":
                if let p = login.prompt {
                    if !p.options.isEmpty {
                        Text(p.message).font(.mono(Size.body)).foregroundStyle(Ink.mute)
                        ForEach(Array(p.options.enumerated()), id: \.offset) { idx, opt in
                            OrbButton(label: opt.label, inverted: idx == 0) { onAnswer(opt.id) }
                        }
                    } else {
                        promptInput(p)
                    }
                }
                OrbButton(label: "cancel", action: onCancel)
            case "done":
                Text("Signed in").font(.sans(Size.title - 2, .semibold))
                Text(remote
                    ? "That device holds the new credential; its sessions can use the models now."
                    : "This iPhone holds the new credential and synced it to your group.")
                    .font(.mono(Size.small)).foregroundStyle(Ink.mute)
                OrbButton(label: "done", inverted: true, action: onCancel)
            default:
                Text(login.detail.isEmpty ? login.state : login.detail).font(.mono(Size.small)).foregroundStyle(Ink.mute)
                OrbButton(label: "cancel", action: onCancel)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Metric.group)
        .onChange(of: login.url, initial: true) { _, urlStr in
            if ["browser", "code"].contains(login.state), let u = URL(string: urlStr), !urlStr.isEmpty {
                onOpenURL(u)
            }
        }
        .onChange(of: login.code, initial: true) { _, code in
            if !code.isEmpty { copy(code) }
        }
    }

    private func promptInput(_ p: Prompt) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            if !p.message.isEmpty {
                Text(p.message).font(.mono(Size.small)).foregroundStyle(Ink.mute)
            }
            HStack(spacing: 8) {
                Group {
                    if p.kind == "secret" {
                        SecureField(p.placeholder.isEmpty ? "Enter secret…" : p.placeholder, text: $answerText)
                    } else {
                        TextField(p.placeholder.isEmpty ? "Paste code or URL…" : p.placeholder, text: $answerText)
                    }
                }
                .font(.mono(Size.body))
                .textFieldStyle(.plain)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .padding(.horizontal, 10).padding(.vertical, 8)
                .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                .onSubmit { sendAnswer() }
                OrbButton(label: "save", inverted: true) { sendAnswer() }
            }
        }
    }

    private func sendAnswer() {
        let trimmed = answerText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty || login.prompt?.allow_empty == true else { return }
        onAnswer(trimmed)
        answerText = ""
    }
}

private struct SafariSheet: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> SFSafariViewController {
        let vc = SFSafariViewController(url: url)
        vc.preferredBarTintColor = UIColor(Ink.bg)
        vc.preferredControlTintColor = UIColor(Ink.fg)
        return vc
    }
    func updateUIViewController(_ uiViewController: SFSafariViewController, context: Context) {}
}

/// Mitosis (同期): everything about the group of devices. Each device first (status, update, menu),
/// then sync and shared files, pairing a computer (QR, paste or an orb-mitosis link), inviting a
/// device (QR, share, SSH spread) and this device's peer identity.
struct MitosisScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav

    @State private var code = ""
    @State private var scanning = false
    @State private var joinError = ""
    @State private var showInvite = false
    @State private var spreadInfo: SpreadInfoReply? = nil
    @State private var sshTarget = ""
    @State private var spreading = false
    @State private var spreadStatus = ""

    var body: some View {
        let peers = orb.home.machines.filter { !$0.here }

        VStack(spacing: 0) {
            ScreenHeader(
                title: "Mitosis",
                sub: orb.state.up ? dotted("on · peer to peer", peers.isEmpty ? "" : "\(peers.filter(\.connected).count) of \(peers.count) connected") : "starting…",
                back: { nav.popSetting() }
            )

            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    DevicesGroup()

                    SettingsGroup("sync") {
                        Button { nav.openRoute(.files(peer: "mitosis", path: "")) } label: {
                            HStack(spacing: 12) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Shared files").font(.sans(14)).foregroundStyle(Ink.fg)
                                    Text("The folder every device in the group sees").font(.sans(12.5)).foregroundStyle(Ink.meta)
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                ChevronIcon(dir: .right, color: Ink.faint, size: 11)
                            }
                            .settingsRow()
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.press)
                    }

                    // Pair a computer card
                    VStack(alignment: .leading, spacing: 10) {
                        Text("Pair a device").font(.sans(Size.title - 2, .semibold))
                        Text("On another computer, run").font(.sans(Size.small)).foregroundStyle(Ink.mute)
                        Text("orb mitosis")
                            .font(.mono(Size.body, .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 8)
                            .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                        Text("Then scan its QR code or paste the code below.")
                            .font(.sans(Size.label)).foregroundStyle(Ink.meta)

                        switch orb.state.joining {
                        case "":
                            HStack(spacing: 8) {
                                #if os(iOS) && !targetEnvironment(macCatalyst)
                                if DataScannerViewController.isSupported {
                                    OrbButton(label: "scan QR", inverted: true) { scanning = true }
                                }
                                #endif
                                OrbButton(label: "paste code") {
                                    let clip = paste()
                                    if !clip.isEmpty { code = clip }
                                }
                            }
                            TextField("orb-mitosis:v1:… or XXXX-XXXX-XXXX", text: $code, axis: .vertical)
                                .font(.mono(Size.small))
                                .textFieldStyle(.plain)
                                .lineLimit(1...3)
                                .autocorrectionDisabled()
                                .textInputAutocapitalization(.never)
                                .padding(10)
                                .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                            if !code.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                                OrbButton(label: "pair", inverted: true) { startPair() }
                            }
                            if !joinError.isEmpty {
                                Text(joinError).font(.mono(Size.label)).foregroundStyle(Ink.failInk)
                            }
                        case "paired":
                            Text("Paired! Its conversations now appear in Orb.")
                                .font(.sans(Size.body, .medium)).foregroundStyle(Ink.active)
                            OrbButton(label: "done", inverted: true) {
                                code = ""
                                orb.send("join.cancel")
                            }
                        default:
                            Text(orb.state.joining == "claiming"
                                ? "Reaching the device…"
                                : "Approve on the other device. It shows \(device) as:")
                                .font(.mono(Size.small)).foregroundStyle(Ink.mute)
                            Text(String(orb.state.here.split(separator: ":").last?.prefix(8) ?? ""))
                                .font(.mono(26, .bold))
                            Text(orb.state.here).font(.mono(Size.label)).foregroundStyle(Ink.meta).textSelection(.enabled)
                            OrbButton(label: "cancel") { orb.send("join.cancel") }
                        }
                    }
                    .padding(16)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))

                    // Invite a device (full standalone peer!)
                    VStack(alignment: .leading, spacing: 10) {
                        HStack {
                            Caps(device)
                            Spacer()
                            OrbButton(label: showInvite ? "hide invite" : "invite a device") {
                                showInvite.toggle()
                                if showInvite && orb.state.invitation == nil { orb.send("invite") }
                            }
                        }
                        .padding(.top, 4)

                        if showInvite {
                            inviteCard
                        }

                        Text(orb.state.here)
                            .font(.mono(Size.label))
                            .foregroundStyle(Ink.mute)
                            .textSelection(.enabled)
                        Text("Each device is approved by fingerprint on its own screen. Pairs reconnect automatically; forget revokes one.")
                            .font(.sans(Size.label))
                            .foregroundStyle(Ink.meta)
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
        }
        #if os(iOS) && !targetEnvironment(macCatalyst)
        .sheet(isPresented: $scanning) {
            QRScannerView { scanned in
                scanning = false
                code = scanned
                startPair()
            }
            .ignoresSafeArea()
        }
        #endif
        .onChange(of: nav.pendingCode, initial: true) { _, incoming in
            guard !incoming.isEmpty else { return }
            code = incoming
            nav.pendingCode = ""
            startPair()
        }
        .task {
            spreadInfo = try? await orb.ask("spread.info", as: SpreadInfoReply.self)
        }
    }

    @ViewBuilder private var inviteCard: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let inv = orb.state.invitation {
                let cmd = "orb mitosis join \(inv.code)"
                let expires = Date(timeIntervalSince1970: TimeInterval(inv.expires))
                HStack {
                    Caps("single-use invitation")
                    Spacer()
                    Text(timerInterval: .now...max(.now, expires), countsDown: true)
                        .font(.mono(Size.label)).foregroundStyle(Ink.meta).monospacedDigit()
                }
                HStack(alignment: .top, spacing: 14) {
                    if let cg = renderQR(inv.code) {
                        Image(decorative: cg, scale: 1)
                            .interpolation(.none)
                            .resizable()
                            .frame(width: 140, height: 140)
                            .padding(6)
                            .background(.white, in: RoundedRectangle(cornerRadius: Metric.row))
                    }
                    VStack(alignment: .leading, spacing: 8) {
                        Text(cmd).font(.mono(Size.label)).foregroundStyle(Ink.mute).lineLimit(4).textSelection(.enabled)
                        HStack(spacing: 8) {
                            OrbButton(label: "copy", inverted: true) { copy(cmd) }
                            ShareLink(item: cmd) {
                                Text("share")
                                    .font(.sans(Size.small, .semibold))
                                    .padding(.horizontal, 12).padding(.vertical, 7)
                                    .background(Ink.sunk, in: RoundedRectangle(cornerRadius: Metric.row))
                            }
                        }
                        Text("Approve by fingerprint here once the other device runs it.")
                            .font(.sans(12)).foregroundStyle(Ink.meta)
                    }
                }
                if let info = spreadInfo, !info.ssh_hosts.isEmpty {
                    Rule()
                    Caps("spread via SSH on \(info.machine_name)")
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 6) {
                            ForEach(info.ssh_hosts) { h in
                                Button {
                                    sshTarget = h.alias
                                } label: {
                                    OrbChip(label: h.alias, kind: sshTarget == h.alias ? .inverted : .outline)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                    HStack(spacing: 8) {
                        TextField("user@host or SSH alias", text: $sshTarget)
                            .font(.mono(Size.small))
                            .textFieldStyle(.plain)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .padding(8)
                            .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.row))
                        OrbButton(label: spreading ? "spreading…" : "spread", inverted: true) {
                            guard !spreading, !sshTarget.trimmingCharacters(in: .whitespaces).isEmpty else { return }
                            spreading = true
                            spreadStatus = ""
                            let target = sshTarget.trimmingCharacters(in: .whitespaces)
                            Task {
                                do {
                                    _ = try await orb.ask("spread.ssh", ["machine": info.machine, "target": target, "code": inv.code])
                                    spreadStatus = "Paired \(target)"
                                } catch { spreadStatus = error.localizedDescription }
                                spreading = false
                            }
                        }
                    }
                    if !spreadStatus.isEmpty {
                        Text(spreadStatus).font(.mono(Size.label)).foregroundStyle(Ink.mute)
                    }
                }
            } else {
                HStack(spacing: 8) {
                    TelemetryLoader(color: Ink.mute, width: 14, height: 11)
                    Text("creating invitation…").font(.sans(Size.small)).foregroundStyle(Ink.mute)
                }
            }
        }
        .padding(14)
        .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
    }

    private func startPair() {
        let trimmed = code.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        joinError = ""
        Task {
            do { _ = try await orb.ask("join", ["text": trimmed]) }
            catch where error.localizedDescription != "cancelled" { joinError = error.localizedDescription }
            catch {}
        }
    }

    private static let qrCIContext = CIContext()

    private func renderQR(_ text: String) -> CGImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let output = filter.outputImage else { return nil }
        return Self.qrCIContext.createCGImage(output, from: output.extent)
    }
}

#if os(iOS) && !targetEnvironment(macCatalyst)
private struct QRScannerView: UIViewControllerRepresentable {
    let found: (String) -> Void
    func makeCoordinator() -> Coordinator { Coordinator(found) }
    func makeUIViewController(context: Context) -> DataScannerViewController {
        let vc = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], isHighlightingEnabled: true)
        vc.delegate = context.coordinator
        try? vc.startScanning()
        return vc
    }
    func updateUIViewController(_ vc: DataScannerViewController, context: Context) {}

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        let found: (String) -> Void
        var done = false
        init(_ found: @escaping (String) -> Void) { self.found = found }
        func dataScanner(_ s: DataScannerViewController, didAdd added: [RecognizedItem], allItems: [RecognizedItem]) {
            guard !done else { return }
            for case .barcode(let b) in added {
                if let payload = b.payloadStringValue, payload.contains("orb-mitosis:") || payload.contains("invitation_id") {
                    done = true
                    s.stopScanning()
                    found(payload)
                    return
                }
            }
        }
    }
}
#endif

/// Plugins management screen for any machine (this iPhone included).
struct PluginsScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String

    @State private var list: [Plugin] = []
    @State private var note = ""

    private var targetPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var isPhone: Bool { targetPeer == orb.state.here }
    private var machineName: String { isPhone ? device : (orb.machine(targetPeer)?.name ?? "that device") }

    var body: some View {
        VStack(spacing: 0) {
            ScreenHeader(
                title: "Plugins",
                sub: dotted(machineName, list.isEmpty ? "reading…" : "\(list.filter(\.on).count) of \(list.count) on"),
                hue: orb.hueIndex(targetPeer),
                back: { nav.popSetting() }
            )

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 22) {
                    SettingsGroup {
                        ForEach(list) { pl in
                            VStack(alignment: .leading, spacing: 8) {
                                HStack(spacing: 12) {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(pl.name).font(.mono(13.5)).foregroundStyle(pl.on ? Ink.fg : Ink.mute).lineLimit(1)
                                        Text(pl.about).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(3)
                                    }
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    SettingSwitch(on: pl.on, label: pl.name) { mutate(["name": pl.name, "on": !pl.on]) }
                                }
                                if pl.on {
                                    ForEach(pl.choices, id: \.key) { ch in
                                        HStack(spacing: 10) {
                                            Text(ch.key).font(.sans(12.5)).foregroundStyle(Ink.meta).lineLimit(1)
                                            Spacer(minLength: 8)
                                            SegmentedKeys(options: ch.values, selected: ch.value) { val in
                                                mutate(["name": pl.name, "key": ch.key, "value": val])
                                            }
                                        }
                                    }
                                }
                            }
                            .settingsRow()
                        }
                    }

                    Text(note.isEmpty
                        ? "An Orb reads its plugins when it starts: open conversations reopen with changes on their next message."
                        : note)
                        .font(.sans(12.5))
                        .foregroundStyle(note.isEmpty ? Ink.faint : Ink.failInk)
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
        }
        .task(id: targetPeer) { await load() }
    }

    private func load() async {
        do {
            let res = try await orb.ask("plugins", ["machine": targetPeer], as: [Plugin].self)
            list = res.filter { !isPhone || $0.name != "claude-sessions" }
        } catch { note = error.localizedDescription }
    }

    private func mutate(_ args: [String: Any]) {
        Task {
            do {
                _ = try await orb.ask("plugin", args.merging(["machine": targetPeer]) { a, _ in a })
                note = ""
            } catch { note = error.localizedDescription }
            await load()
        }
    }
}

/// Cross-platform MCP server management screen matching Android Mcp.kt.
struct MCPScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let initialPeer: String

    @State private var peer: String
    @State private var servers: [MCPServer] = []
    @State private var errors: [String] = []
    @State private var loading = true
    @State private var busy = false
    @State private var note = ""
    @State private var adding = false
    @State private var remoteMode = true
    @State private var name = ""
    @State private var url = ""
    @State private var command = ""
    @State private var token = ""
    @State private var safariURL: URL? = nil

    init(initialPeer: String) {
        self.initialPeer = initialPeer
        _peer = State(initialValue: initialPeer)
    }

    private var targetPeer: String { peer.isEmpty ? orb.state.here : peer }
    private var login: Login? {
        guard let l = orb.state.login, l.provider.hasPrefix("mcp:"), (l.machine == targetPeer || l.machine.isEmpty) else { return nil }
        return l
    }

    var body: some View {
        let machines = orb.home.machines.filter { $0.here || $0.launch }
        let devName = targetPeer == orb.state.here ? device : (orb.machine(targetPeer)?.name ?? "that device")

        VStack(spacing: 0) {
            ScreenHeader(
                title: "MCP",
                sub: dotted(devName, loading && servers.isEmpty ? "reading…" : "\(servers.filter(\.enabled).count) of \(servers.count) on"),
                hue: orb.hueIndex(targetPeer),
                back: {
                    if let l = login, !["done", "failed"].contains(l.state) { orb.send("login.cancel") }
                    nav.popSetting()
                }
            ) {
                Button { adding.toggle() } label: {
                    DropdownKey(value: adding ? "done" : "+ add", chevron: false)
                }
                .buttonStyle(.press)
            }

            if machines.count > 1 {
                SegmentedKeys(
                    options: machines.map { $0.here ? device : $0.name },
                    selected: machines.first { $0.id == targetPeer }.map { $0.here ? device : $0.name } ?? ""
                ) { name in
                    if let m = machines.first(where: { ($0.here ? device : $0.name) == name }) {
                        peer = m.id
                        note = ""
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 10)
            }

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let l = login {
                        LoginFlowCard(
                            login: l,
                            remote: targetPeer != orb.state.here,
                            onOpenURL: { safariURL = $0 },
                            onAnswer: { orb.send("login.answer", ["text": $0]) },
                            onCancel: { orb.send("login.cancel") }
                        )
                        .padding(.horizontal, Metric.margin)
                    }

                    if !note.isEmpty {
                        Text(note).font(.mono(Size.small)).foregroundStyle(Ink.failInk).padding(.horizontal, Metric.margin)
                    }
                    ForEach(errors, id: \.self) { e in
                        Text(e).font(.mono(Size.label)).foregroundStyle(Ink.failInk).padding(.horizontal, Metric.margin)
                    }

                    if adding {
                        addForm.padding(.horizontal, Metric.margin)
                    }

                    if servers.isEmpty && !loading {
                        Text("No MCP servers configured yet.")
                            .font(.sans(Size.small)).foregroundStyle(Ink.meta)
                            .padding(.horizontal, Metric.margin).padding(.vertical, 24)
                    } else if !servers.isEmpty {
                        SettingsGroup {
                            ForEach(servers) { s in
                                serverRow(s)
                            }
                        }
                        .padding(.horizontal, Metric.margin)
                    }
                }
                .padding(.bottom, 24)
            }
        }
        .task(id: targetPeer) { await load() }
        .onChange(of: login?.state) { _, st in
            if st == "done" {
                safariURL = nil
                Task { await load() }
            }
        }
        .sheet(isPresented: Binding(get: { safariURL != nil }, set: { if !$0 { safariURL = nil } })) {
            if let u = safariURL { SafariSheet(url: u).ignoresSafeArea() }
        }
    }

    private var addForm: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Button { remoteMode = true } label: { OrbChip(label: "Remote URL", kind: remoteMode ? .inverted : .outline) }.buttonStyle(.plain)
                Button { remoteMode = false } label: { OrbChip(label: "Local command", kind: !remoteMode ? .inverted : .outline) }.buttonStyle(.plain)
            }
            field("Name (e.g. linear)", text: $name)
            if remoteMode {
                field("https://mcp.example.com", text: $url)
                field("Bearer token (optional)", text: $token, secret: true)
            } else {
                field("Command (e.g. npx -y @modelcontextprotocol/server-filesystem .)", text: $command)
            }
            HStack(spacing: 8) {
                OrbButton(label: busy ? "adding…" : "add server", inverted: true) { addServer() }
                OrbButton(label: "cancel") { adding = false }
            }
        }
        .padding(14)
        .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
    }

    private func field(_ hint: String, text: Binding<String>, secret: Bool = false) -> some View {
        Group {
            if secret { SecureField(hint, text: text) } else { TextField(hint, text: text) }
        }
        .font(.mono(Size.small + 1))
        .textFieldStyle(.plain)
        .autocorrectionDisabled()
        .textInputAutocapitalization(.never)
        .padding(.horizontal, 10).padding(.vertical, 8)
        .background(Ink.settingsKey, in: RoundedRectangle(cornerRadius: Metric.row))
    }

    private func serverRow(_ s: MCPServer) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(s.name).font(.mono(13.5)).foregroundStyle(s.enabled ? Ink.fg : Ink.mute).lineLimit(1)
                        if s.synced { Text("synced").font(.sans(12)).foregroundStyle(Ink.active) }
                    }
                    let target = s.transport == "http" ? (s.url.isEmpty ? s.target : s.url) : (s.command.isEmpty ? s.target : s.command)
                    Text(dotted(s.transport, target, s.oauth ? (s.signed_in ? "signed in" : "needs sign-in") : ""))
                        .font(.mono(Size.label)).foregroundStyle(s.oauth && !s.signed_in ? Ink.ruptureInk : Ink.meta).lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)

                SettingSwitch(on: s.enabled, label: s.name) { toggleServer(s, on: !s.enabled) }

                Menu {
                    if s.oauth {
                        Button(s.signed_in ? "Sign in again" : "Sign in") {
                            orb.send("login", ["machine": targetPeer, "provider": "mcp:" + s.name, "auth": "oauth"])
                        }
                        if s.signed_in {
                            Button("Sign out") {
                                Task {
                                    _ = try? await orb.ask("mcp.logout", ["machine": targetPeer, "name": s.name])
                                    await load()
                                }
                            }
                        }
                    }
                    Button("Remove", role: .destructive) {
                        Task {
                            _ = try? await orb.ask("mcp.remove", ["machine": targetPeer, "name": s.name])
                            await load()
                        }
                    }
                } label: {
                    MoreIcon(color: Ink.meta, size: 16).frame(width: 30, height: 40).contentShape(Rectangle())
                }
            }
            .settingsRow()
        }
    }

    private func load() async {
        let peerForLoad = targetPeer
        loading = true
        note = ""
        servers = []
        errors = []
        token = ""
        do {
            // Client-facing wire intent in mitosis/view/host.go is "mcp" (maps to host.mcp.list).
            let reply = try await orb.ask("mcp", ["machine": peerForLoad], as: MCPListReply.self)
            guard !Task.isCancelled, targetPeer == peerForLoad else { return }
            servers = reply.servers
            errors = reply.errors
        } catch is CancellationError {
            return
        } catch {
            guard targetPeer == peerForLoad else { return }
            note = error.localizedDescription
        }
        if targetPeer == peerForLoad { loading = false }
    }

    private func toggleServer(_ s: MCPServer, on: Bool) {
        Task {
            do {
                _ = try await orb.ask("mcp.toggle", ["machine": targetPeer, "name": s.name, "on": on])
                await load()
            } catch { note = error.localizedDescription }
        }
    }

    private func addServer() {
        let trimmedName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !busy, !trimmedName.isEmpty else { note = "Enter a server name."; return }
        var args: [String: Any] = ["machine": targetPeer, "name": trimmedName]
        if remoteMode {
            let trimmedURL = url.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmedURL.isEmpty else { note = "Enter a server URL."; return }
            args["url"] = trimmedURL
            let tok = token.trimmingCharacters(in: .whitespacesAndNewlines)
            if !tok.isEmpty { args["token"] = tok }
        } else {
            let parts = command.trimmingCharacters(in: .whitespacesAndNewlines).split(whereSeparator: \.isWhitespace).map(String.init)
            guard let cmd = parts.first else { note = "Enter a command."; return }
            args["command"] = cmd
            if parts.count > 1 { args["args"] = Array(parts.dropFirst()) }
        }
        busy = true
        note = ""
        Task {
            do {
                _ = try await orb.ask("mcp.add", args)
                name = ""; url = ""; command = ""; token = ""; adding = false
                await load()
            } catch { note = error.localizedDescription }
            busy = false
        }
    }
}

/// Browse folders on a paired machine (or open any path).
struct DeviceScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String
    @State private var path = ""

    var body: some View {
        let m = orb.machine(peer)
        let folders = m?.folders ?? []
        let threadsTotal = folders.reduce(0) { $0 + $1.threads }

        VStack(spacing: 0) {
            ScreenHeader(
                title: m?.name ?? "Device",
                sub: dotted("\(folders.count) folder\(folders.count == 1 ? "" : "s") · \(threadsTotal) threads", m?.version.isEmpty == false ? "orb \(m!.version)" : ""),
                hue: orb.hueIndex(peer),
                back: { nav.popSetting() }
            ) {
                HStack(spacing: 6) {
                    Button { nav.openRoute(.files(peer: peer, path: "")) } label: { DropdownKey(value: "files", chevron: false) }
                        .buttonStyle(.press)
                    Button { nav.openRoute(.terminal(peer: peer, cwd: "", label: m?.name ?? "device")) } label: { DropdownKey(value: "terminal", chevron: false) }
                        .buttonStyle(.press)
                }
            }

            HStack(spacing: 8) {
                TextField("another folder · ~/code/project", text: $path)
                    .font(.mono(Size.small + 1))
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .padding(.horizontal, 10).padding(.vertical, 8)
                    .background(Ink.settingsKey, in: RoundedRectangle(cornerRadius: Metric.row))
                Button {
                    let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !trimmed.isEmpty { nav.openSetting(.folder(peer: peer, cwd: trimmed)) }
                } label: { DropdownKey(value: "open", chevron: false) }
                .buttonStyle(.press)
            }
            .padding(.leading, 14)
            .padding(.trailing, 6)
            .background(Ink.settingsRow, in: RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
            .padding(.horizontal, Metric.margin)
            .padding(.bottom, 14)

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    SettingsGroup("folders") {
                        ForEach(folders, id: \.cwd) { f in
                            HStack(spacing: 10) {
                                Button {
                                    selectionHaptic()
                                    nav.openSetting(.folder(peer: peer, cwd: f.cwd))
                                } label: {
                                    HStack(spacing: 10) {
                                        WherePip(hue: orb.hueIndex(peer), live: f.live, size: 7)
                                        Text(base(f.cwd).isEmpty ? "/" : base(f.cwd))
                                            .font(.mono(13.5))
                                            .foregroundStyle(Ink.fg)
                                            .lineLimit(1)
                                            .frame(maxWidth: .infinity, alignment: .leading)
                                        Text(dotted("\(f.threads)", f.modified.ago))
                                            .font(.mono(12)).foregroundStyle(Ink.meta)
                                    }
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.press)

                                Button {
                                    selectionHaptic()
                                    nav.openRoute(.files(peer: peer, path: f.cwd))
                                } label: {
                                    FolderIcon(color: Ink.meta, size: 15)
                                        .frame(width: 36, height: 40)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.press)
                                .accessibilityLabel("Browse files in \(base(f.cwd))")
                            }
                            .settingsRow()
                        }
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.bottom, 24)
            }
        }
    }
}

/// One folder on a machine: active threads, Archived toggle & unarchive, and direct PromptBox.
struct FolderScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let peer: String
    let cwd: String

    @State private var showArchived = false
    @State private var archived: [Entry] = []
    @State private var loadingArchived = false

    var body: some View {
        let m = orb.machine(peer)
        let folderName = base(cwd).isEmpty ? cwd : base(cwd)
        let threads = orb.home.entries.filter { $0.machine == peer && $0.cwd == cwd && !$0.unstored }

        VStack(spacing: 0) {
            ScreenHeader(
                title: folderName,
                sub: dotted(m?.name ?? "", tidyPath(cwd)),
                hue: orb.hueIndex(peer),
                back: { nav.popSetting() }
            ) {
                Button { nav.openRoute(.files(peer: peer, path: cwd)) } label: { DropdownKey(value: "files", chevron: false) }
                    .buttonStyle(.press)
            }

            HStack {
                Caps(showArchived
                    ? (loadingArchived ? "loading archived…" : (archived.isEmpty ? "no archived threads" : ""))
                    : (threads.isEmpty ? "no threads here yet" : ""), color: Ink.faint)
                Spacer()
                SegmentedKeys(options: ["threads", "archived"], selected: showArchived ? "archived" : "threads") { showArchived = $0 == "archived" }
            }
            .padding(.horizontal, Metric.margin)
            .padding(.bottom, 10)

            ScrollView {
                LazyVStack(alignment: .leading, spacing: Metric.gap) {
                    if showArchived {
                        ForEach(archived) { e in
                            Button {
                                Task {
                                    if (try? await orb.ask("archive", ["key": e.key, "archived": false])) != nil {
                                        archived.removeAll { $0.key == e.key }
                                    }
                                }
                            } label: {
                                HStack(spacing: 10) {
                                    Text(namedTitle(e.title)).font(.sans(14)).foregroundStyle(Ink.fg).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                                    Text(dotted("unarchive", e.modified.ago)).font(.mono(12)).foregroundStyle(Ink.meta)
                                }
                                .settingsRow()
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.press)
                        }
                    } else {
                        ForEach(threads) { e in
                            Button {
                                Task {
                                    if let out = try? await orb.ask("open", ["key": e.key], as: Outcome.self), !out.tab.isEmpty {
                                        nav.selectTab(out.tab)
                                    }
                                }
                            } label: {
                                HStack(spacing: 10) {
                                    Text(namedTitle(e.title)).font(.sans(14, e.live ? .medium : .regular)).foregroundStyle(Ink.fg).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                                    Text(e.asks ? "now" : e.modified.ago).font(.mono(12)).foregroundStyle(e.asks ? Ink.ruptureInk : Ink.meta)
                                }
                                .settingsRow()
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.press)
                        }
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: Metric.group, style: .continuous))
                .padding(.horizontal, Metric.margin)
            }

            PromptBox(
                tab: nil,
                placeholder: "Work in \(folderName) on \(m?.name ?? "device")…",
                targetOverride: (peer, cwd)
            ) { text, _ in
                Task {
                    do {
                        let out = try await orb.ask("start", ["machine": peer, "cwd": cwd, "text": text], as: Outcome.self)
                        nav.apply(out, orb: orb)
                    } catch {
                        if nav.drafts["", default: ""].trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                            nav.drafts[""] = text
                        }
                    }
                }
            }
            .frame(maxWidth: Metric.column)
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 14)
            .frame(maxWidth: .infinity)
        }
        .task(id: showArchived) {
            guard showArchived else { return }
            loadingArchived = true
            if let r = try? await orb.ask("threads.archived", ["machine": peer], as: ArchivedReply.self) {
                archived = r.entries.filter { $0.cwd == cwd }
            }
            loadingArchived = false
        }
    }
}
