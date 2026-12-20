import OrbKit
import SwiftUI

private func shortProviderName(_ provider: String) -> String {
    switch provider {
    case "openai-codex": return "codex"
    case "github-copilot": return "copilot"
    case "google-antigravity": return "antigravity"
    default: return provider
    }
}

/// The controls the model selector opens from as a popover, in every posture: small and beside
/// what it changes.
enum ModelAnchor: Equatable {
    case composer, route, general
}

extension View {
    /// The model selector as a popover from this control, while it was opened from here.
    func modelPopover(_ anchor: ModelAnchor) -> some View {
        modifier(ModelPopover(anchor: anchor))
    }

    /// Shows `nav.modelDeck` opened from no control as a sheet: compact on wide screens, half the
    /// screen on a folded phone. `active` hands it to a presenter above this one.
    func modelPanel(active: Bool) -> some View {
        modifier(ModelSheet(active: active))
    }
}

private struct ModelPopover: ViewModifier {
    @Environment(Nav.self) private var nav
    let anchor: ModelAnchor

    func body(content: Content) -> some View {
        content.popover(isPresented: Binding(
            get: { nav.modelDeck != nil && nav.modelAnchor == anchor },
            set: { if !$0 { nav.modelDeck = nil } }
        )) {
            if let tab = nav.modelDeck {
                ModelPanel(session: tab, maxHeight: 360)
                    .frame(width: 280)
                    .presentationCompactAdaptation(.popover)
                    .presentationBackground(Ink.float)
            }
        }
    }
}

private struct ModelSheet: ViewModifier {
    @Environment(Nav.self) private var nav
    let active: Bool

    func body(content: Content) -> some View {
        content.sheet(item: Binding(
            get: { active && nav.modelAnchor == nil ? nav.modelDeck : nil },
            set: { nav.modelDeck = $0 }
        )) { tab in
            // A compact sheet on wide screens; half the screen on a folded phone, a drag from full.
            ModelPanel(session: tab, sheet: true)
                .frame(idealWidth: 360, idealHeight: 480)
                .presentationSizing(.fitted)
                .presentationDetents([.medium, .large])
                .presentationDragIndicator(.visible)
                .presentationBackground(Ink.float)
        }
    }
}

/// The model selector, a popover beside its control or a sheet: type to filter, models grouped by
/// provider with the plan window used (amber from half), the current one ticked and the default
/// named, reasoning keys, and the account with a way to the providers. Long-press a model to start
/// new conversations on it.
struct ModelPanel: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let session: Tab
    var sheet = false
    var maxHeight: CGFloat = 480

    @State private var query = ""
    @State private var accounts: [Account] = []
    @State private var note = ""
    @State private var listHeight: CGFloat = 240

    private var peer: String { session.peer.isEmpty ? orb.state.here : session.peer }
    private var isHome: Bool { session.id.isEmpty }
    private var activeTab: Tab {
        if isHome { return orb.defaults[peer] ?? session }
        return orb.tab(session.id) ?? session
    }
    private var defaultModel: String { orb.defaults[peer]?.model ?? "" }

    var body: some View {
        let s = activeTab
        let q = query.trimmingCharacters(in: .whitespaces)
        // The current model's provider first: what you are likely to pick is at hand.
        let catalog = s.catalog.filter { $0.provider == s.providerID } + s.catalog.filter { $0.provider != s.providerID }
        let groups: [(provider: String, models: [String])] = q.isEmpty ? catalog : [("", fuzzyFilterModels(s.models, query: q))]
        let room = max(120, maxHeight - 132)

        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Text("›").font(.mono(13)).foregroundStyle(Ink.faint)
                TextField("", text: $query, prompt: Text("filter \(s.models.count) models").foregroundStyle(Ink.faint))
                    .font(.mono(13))
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .submitLabel(.done)
                    .onSubmit {
                        if !q.isEmpty, let first = groups.first?.models.first { pick(first, in: s) }
                    }
            }
            .padding(.horizontal, 14)
            .frame(height: 42)

            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if s.models.isEmpty {
                        Text("No model is ready yet.")
                            .font(.sans(13))
                            .foregroundStyle(Ink.meta)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)
                    } else if groups.allSatisfy({ $0.models.isEmpty }) {
                        Text("No model matches.")
                            .font(.sans(13))
                            .foregroundStyle(Ink.meta)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)
                    }
                    ForEach(groups, id: \.provider) { g in
                        if !g.provider.isEmpty, !g.models.isEmpty {
                            providerHead(g.provider)
                        }
                        ForEach(g.models, id: \.self) { row($0, in: s, filtered: !q.isEmpty) }
                    }
                }
                .padding(.bottom, 6)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { listHeight = $0 }
            }
            .frame(height: sheet ? nil : min(listHeight, room))
            .frame(maxHeight: sheet ? .infinity : nil)
            .scrollBounceBehavior(.basedOnSize)

            if !s.levels.isEmpty {
                HStack(spacing: 10) {
                    Text("reasoning").font(.sans(12.5)).foregroundStyle(Ink.faint)
                    Spacer(minLength: 6)
                    SegmentedKeys(options: s.levels, selected: s.thinking, bare: true) { level in
                        if isHome {
                            Task {
                                do {
                                    try await orb.makeDefault(peer: peer, model: s.model, level: level)
                                    note = ""
                                } catch { note = error.localizedDescription }
                            }
                        } else {
                            orb.send("thinking", ["tab": s.id, "name": level])
                        }
                    }
                }
                .padding(.horizontal, 14)
                .frame(height: 44)
            }

            footer(s)

            if !note.isEmpty {
                Text(note)
                    .font(.mono(12))
                    .foregroundStyle(Ink.failInk)
                    .padding(.horizontal, 14)
                    .padding(.bottom, 10)
            }
        }
        .frame(maxHeight: sheet ? .infinity : nil, alignment: .top)
        .font(.sans())
        .foregroundStyle(Ink.fg)
        .background {
            Button("") { nav.modelDeck = nil }
                .keyboardShortcut(.cancelAction)
                .opacity(0)
                .accessibilityHidden(true)
        }
        .padding(.top, sheet ? 14 : 0)
        .task(id: peer) {
            async let loadDefault: Void = orb.readDefault(peer: peer)
            async let loadAccounts = try? orb.ask("accounts", ["machine": peer], as: [Account].self)
            _ = await loadDefault
            accounts = (await loadAccounts) ?? []
        }
    }

    private func providerHead(_ provider: String) -> some View {
        let acct = accounts.first { $0.provider == provider && $0.active } ?? accounts.first { $0.provider == provider }
        let window = acct?.windows.min { $0.left < $1.left }
        return HStack {
            Text(shortProviderName(provider)).font(.sans(12.5)).foregroundStyle(Ink.faint)
            Spacer(minLength: 8)
            if let w = window {
                let used = Int((100 - w.left).rounded())
                Text("\(w.name) \(used)%")
                    .font(.mono(12))
                    .foregroundStyle(used >= 50 ? Ink.amber : Ink.faint)
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 10)
        .padding(.bottom, 3)
    }

    private func row(_ id: String, in s: Tab, filtered: Bool) -> some View {
        let on = id == s.model
        let provider = String(id.prefix { $0 != "/" })
        let short = id.contains("/") ? String(id.drop { $0 != "/" }.dropFirst()) : id
        return Button { pick(id, in: s) } label: {
            HStack(spacing: 8) {
                Text(short)
                    .font(.mono(13))
                    .foregroundStyle(on ? Ink.fg : Ink.mute)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if filtered && !provider.isEmpty {
                    Text(shortProviderName(provider)).font(.mono(12)).foregroundStyle(Ink.faint).lineLimit(1)
                }
                Spacer(minLength: 8)
                if id == defaultModel {
                    Text("default").font(.mono(12)).foregroundStyle(Ink.faint)
                }
                if on {
                    Tick(color: Ink.fg).frame(width: 12, height: 12)
                }
            }
            .padding(.horizontal, 14)
            .frame(height: 33)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .contextMenu {
            if id != defaultModel {
                Button("Use for new conversations") {
                    Task {
                        do {
                            try await orb.makeDefault(peer: peer, model: id)
                            note = ""
                        } catch { note = error.localizedDescription }
                    }
                }
            }
        }
        .accessibilityLabel(dotted(short, on ? "current" : "", id == defaultModel ? "default" : ""))
    }

    private func footer(_ s: Tab) -> some View {
        let mine = accounts.filter { $0.provider == s.providerID }
        let current = mine.first(where: \.active) ?? mine.first
        return HStack(spacing: 8) {
            if let current {
                if mine.count > 1 {
                    Menu {
                        ForEach(mine.indices, id: \.self) { i in
                            let a = mine[i]
                            Button(a.active ? "\(a.name) ✓" : a.name) { use(a) }
                        }
                    } label: {
                        HStack(spacing: 6) {
                            Text(current.name).font(.mono(12)).foregroundStyle(Ink.meta).lineLimit(1)
                            ChevronIcon(dir: .down, color: Ink.faint, size: 9)
                        }
                        .frame(minHeight: 36)
                        .contentShape(Rectangle())
                    }
                } else {
                    Text(current.name).font(.mono(12)).foregroundStyle(Ink.faint).lineLimit(1)
                }
            }
            Spacer(minLength: 8)
            Button {
                nav.modelDeck = nil
                nav.openSetting(.providers(peer: peer))
            } label: {
                Text("providers ›")
                    .font(.mono(12))
                    .foregroundStyle(Ink.meta)
                    .frame(minHeight: 36)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.press)
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 40)
    }

    private func pick(_ id: String, in s: Tab) {
        selectionHaptic()
        if isHome {
            Task {
                do {
                    try await orb.makeDefault(peer: peer, model: id)
                    nav.modelDeck = nil
                } catch { note = error.localizedDescription }
            }
        } else {
            orb.send("model", ["tab": s.id, "name": id])
            nav.modelDeck = nil
        }
    }

    private func use(_ a: Account) {
        Task {
            do {
                _ = try await orb.ask("account", ["machine": peer, "provider": a.provider, "account": a.id])
                note = ""
            } catch { note = error.localizedDescription }
            accounts = (try? await orb.ask("accounts", ["machine": peer], as: [Account].self)) ?? accounts
        }
    }
}

/// The current choice's tick.
private struct Tick: View {
    let color: Color

    var body: some View {
        Canvas { ctx, size in
            var p = Path()
            p.move(to: CGPoint(x: size.width * 0.1, y: size.height * 0.55))
            p.addLine(to: CGPoint(x: size.width * 0.4, y: size.height * 0.82))
            p.addLine(to: CGPoint(x: size.width * 0.92, y: size.height * 0.18))
            ctx.stroke(p, with: .color(color), style: StrokeStyle(lineWidth: 1.4, lineCap: .round, lineJoin: .round))
        }
        .accessibilityHidden(true)
    }
}
