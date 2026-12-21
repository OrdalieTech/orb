import OrbKit
import SwiftUI

extension Orb {
    /// The conversation whose plan limits Usage shows: the open one when its Orb read them, else
    /// the first conversation that did.
    func usageTab(_ current: String?) -> Tab? {
        if let t = tab(current), t.usage != nil { return t }
        return state.tabs.first { $0.usage != nil }
    }
}

/// Usage (活動限界): provider quota only, for every account the conversation's machine holds. The
/// account the current conversation runs on comes first, its plan orbits beside a Thin numeral for
/// each window's used percent with plain sentences; every other account follows as a row, its
/// windows as short bars. Context belongs to a
/// conversation and stays on the composer's dial. A pane on wide layouts, a sheet on phones, a page
/// of Settings. The orbits draw in once per opening.
struct UsageView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    /// Inside Settings, whose page header carries the title.
    @Environment(\.settingsChrome) private var chrome
    var sheet = false
    @State private var reading = false

    /// What was read last for this machine: Usage opens on it at once and refreshes in place.
    private var accounts: [Account] { orb.accountsRead[peer]?.accounts ?? [] }
    private var read: Int64 { orb.accountsRead[peer]?.at ?? 0 }

    /// The machine whose accounts show: the open conversation's, else the chosen one, else here.
    private var peer: String {
        if let t = orb.tab(nav.tab), !t.peer.isEmpty { return t.peer }
        if let m = nav.target?.machine, !m.isEmpty { return m }
        return orb.state.here
    }

    /// The account the current conversation runs on: its provider's, with its plan, else the one
    /// in use.
    private func currentAccount(_ t: Tab?) -> Account? {
        guard let t, !t.providerID.isEmpty else { return nil }
        let mine = accounts.filter { $0.provider == t.providerID }
        let plan = t.usage?.plan.lowercased() ?? ""
        return mine.first { !plan.isEmpty && $0.plan.lowercased() == plan } ?? mine.first(where: \.active) ?? mine.first
    }

    var body: some View {
        // Big orbits beside the numerals need about 860 points; from 640 the phone-size orbits sit
        // beside them (tabletop's upper page); narrower panes stack them (book's trailing page).
        let phone = sheet || duo.mode.isCompact || duo.stageWidth < 860
        let beside = !sheet && !duo.mode.isCompact && duo.stageWidth >= 640 && duo.stageWidth < 860
        let source = orb.usageTab(nav.tab)
        let current = currentAccount(source)
        let windows = source?.usage?.windows ?? current?.windows ?? []
        let orbits = Orbit.windows(windows)
        let others = accounts.filter { $0 != current }
        ScrollView {
            VStack(alignment: .leading, spacing: phone ? 24 : 32) {
                header(source?.usage, phone: phone)
                if orbits.isEmpty && accounts.isEmpty {
                    Text("No plan limits read yet")
                        .font(.sans(14))
                        .foregroundStyle(Ink.faint)
                } else if !orbits.isEmpty {
                    let said = VStack(alignment: .leading, spacing: phone ? 16 : 22) {
                        heading(current, source: source)
                        numerals(orbits, phone: phone || beside)
                    }
                    if beside {
                        HStack(alignment: .center, spacing: 28) {
                            PlanOrbits(orbits: orbits, big: true, width: 300, height: 190)
                            said
                        }
                    } else if phone {
                        // Narrow: the account and its numbers first, then the orbits, centred.
                        VStack(alignment: .leading, spacing: 24) {
                            said
                            PlanOrbits(orbits: orbits, big: true, width: 300, height: 190)
                                .frame(maxWidth: .infinity)
                        }
                    } else {
                        HStack(alignment: .center, spacing: 48) {
                            PlanOrbits(orbits: orbits, big: true, width: 440, height: 270)
                            said
                        }
                    }
                }
                if !others.isEmpty {
                    SettingsGroup(orbits.isEmpty ? "accounts" : "other accounts") {
                        ForEach(Array(others.enumerated()), id: \.offset) { _, a in
                            AccountQuotaRow(account: a, wide: !phone)
                        }
                    }
                }
                Text("Context belongs to a conversation, so it stays on the composer's dial, not here.")
                    .font(.sans(13))
                    .foregroundStyle(Ink.faint)
            }
            .padding(.horizontal, chrome != nil ? Metric.margin : (phone ? 20 : 40))
            .padding(.top, chrome != nil ? 0 : (duo.isUnfoldedDuo ? 22 : (phone ? 24 : 28)))
            .padding(.bottom, 32)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollBounceBehavior(.basedOnSize)
        // Opens at the title, and stays there as the accounts arrive under it.
        .defaultScrollAnchor(.top)
        .defaultScrollAnchor(.top, for: .sizeChanges)
        .background(chrome != nil ? .clear : Ink.panel)
        .task(id: peer) {
            reading = true
            if let fresh = try? await orb.ask("accounts", ["machine": peer], as: [Account].self) {
                withAnimation(Motion.out(0.24)) {
                    orb.accountsRead[peer] = AccountsRead(at: Int64(Date.now.timeIntervalSince1970 * 1000), accounts: fresh)
                }
            }
            reading = false
        }
    }

    private func header(_ usage: Usage?, phone: Bool) -> some View {
        let closes = !sheet && !duo.mode.isCompact && chrome == nil
        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .lastTextBaseline, spacing: 16) {
                if chrome == nil {
                    TitleCard(kanji: "活動限界", word: "Usage", size: phone ? 30 : 34, wordSize: 16)
                }
                Spacer(minLength: 0)
                if closes {
                    Button { nav.usage = false } label: {
                        CloseIcon(color: Ink.meta, size: 12)
                            .frame(width: 32, height: 32)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityLabel("Close usage")
                }
            }
            let line = summary(usage)
            if !line.isEmpty {
                Text(line).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1)
            }
            // While it reads: a 2px read line, never a blank or a spinner over the last numbers.
            Capsule().fill(Ink.faint.opacity(reading ? 0.6 : 0)).frame(height: 2)
                .animation(Motion.out(0.18), value: reading)
        }
    }

    /// `4 accounts on 3 providers · read 2 min ago`.
    private func summary(_ usage: Usage?) -> String {
        let providers = Set(accounts.map(\.provider)).count
        let counted = accounts.isEmpty ? "" : "\(accounts.count) account\(accounts.count == 1 ? "" : "s") on \(providers) provider\(providers == 1 ? "" : "s")"
        let at = usage?.at ?? read
        return dotted(counted, at > 0 ? at.readAgo : "")
    }

    /// `Anthropic · Max` over `alex@acme.dev · this conversation's provider`.
    private func heading(_ a: Account?, source: Tab?) -> some View {
        let provider = a.map { String($0.provider_name.prefix { $0 != "(" }).trimmingCharacters(in: .whitespaces) } ?? source?.providerID ?? ""
        let plan = namedTitle(source?.usage?.plan ?? a?.plan ?? "")
        return VStack(alignment: .leading, spacing: 3) {
            Text(dotted(provider, plan)).font(.sans(15, .medium)).foregroundStyle(Ink.fg).lineLimit(1)
            Text(dotted(a?.name ?? "", source == nil ? "" : "this conversation's provider"))
                .font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1)
        }
    }

    private func numerals(_ orbits: [Orbit], phone: Bool) -> some View {
        VStack(alignment: .leading, spacing: phone ? 16 : 22) {
            ForEach(Array(orbits.enumerated()), id: \.offset) { _, o in
                HStack(alignment: .lastTextBaseline, spacing: 14) {
                    Text("\(Int((o.used * 100).rounded()))")
                        .font(.mono(phone ? 52 : 70, .thin))
                        .foregroundStyle(QuotaInk.tint(o.used))
                        .monospacedDigit()
                        .contentTransition(.numericText())
                        .fixedSize()
                    VStack(alignment: .leading, spacing: 3) {
                        Text("% of the \(o.phrase) window used")
                            .font(.sans(phone ? 14 : 14.5))
                            .foregroundStyle(Ink.fg)
                        if o.resets > 0 {
                            Text(o.resets.resetSentence)
                                .font(.sans(13))
                                .foregroundStyle(Ink.meta)
                        }
                    }
                }
            }
        }
    }
}

/// The share of a window used, in ink: `fg`, amber from half, rupture from 90%.
enum QuotaInk {
    static func tint(_ used: Double) -> Color {
        used >= 0.9 ? Ink.ruptureInk : (used >= 0.5 ? Ink.amber : Ink.fg)
    }
}

/// Another account: provider and plan over the account, then each window as a short bar (the track, the used share) with its percent and reset. Wide panes
/// put the windows beside the name; phones under it.
private struct AccountQuotaRow: View {
    let account: Account
    let wide: Bool

    var body: some View {
        let layout = wide ? AnyLayout(HStackLayout(alignment: .top, spacing: 16)) : AnyLayout(VStackLayout(alignment: .leading, spacing: 10))
        layout {
            VStack(alignment: .leading, spacing: 3) {
                Text(dotted(String(account.provider_name.prefix { $0 != "(" }).trimmingCharacters(in: .whitespaces), namedTitle(account.plan)))
                    .font(.sans(14)).foregroundStyle(Ink.fg).lineLimit(1)
                Text(account.name).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1)
            }
            .frame(width: wide ? 200 : nil, alignment: .leading)
            if account.windows.isEmpty {
                Text("no limits reported").font(.sans(13)).foregroundStyle(Ink.faint)
            }
            ForEach(Array(account.windows.enumerated()), id: \.offset) { _, w in
                window(w)
            }
        }
        .settingsRow()
        .accessibilityElement(children: .combine)
    }

    private func window(_ w: Window) -> some View {
        let used = min(max((100 - w.left) / 100, 0), 1)
        let tint = QuotaInk.tint(used)
        return VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 10) {
                Text(w.name).font(.mono(12.5)).foregroundStyle(Ink.meta).frame(width: 30, alignment: .leading)
                GeometryReader { g in
                    ZStack(alignment: .leading) {
                        Capsule().fill(Ink.track).frame(height: 2)
                        Capsule().fill(used >= 0.5 ? tint : Ink.fg).frame(width: g.size.width * used, height: 3)
                    }
                    .frame(maxHeight: .infinity)
                }
                .frame(height: 12)
                Text("\(Int((used * 100).rounded()))%").font(.mono(12.5)).foregroundStyle(tint).monospacedDigit().frame(width: 40, alignment: .trailing)
            }
            if w.resets > 0 {
                Text(w.resets.resetSentence).font(.mono(12)).foregroundStyle(Ink.meta).lineLimit(1).padding(.leading, 40)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
