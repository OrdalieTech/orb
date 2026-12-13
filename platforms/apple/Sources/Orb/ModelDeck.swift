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

/// Teenage Engineering model bottom sheet matching Android's ModelSheet:
/// current model + make-default + providers link, search field, provider filter chips with live
/// quota %, grouped/fuzzy-ranked models, per-provider account switcher, and thumb-friendly
/// reasoning level strip at the bottom.
struct ModelDeckSheet: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let session: Tab
    let done: () -> Void

    @State private var query = ""
    @State private var providerFilter = ""
    @State private var accounts: [Account] = []
    @State private var note = ""
    @State private var defaultToast = ""

    private var peer: String { session.peer.isEmpty ? orb.state.here : session.peer }
    private var isHome: Bool { session.id.isEmpty }
    private var activeTab: Tab {
        if isHome { return orb.defaults[peer] ?? session }
        return orb.tab(session.id) ?? session
    }
    private var defaultTab: Tab? { orb.defaults[peer] }

    var body: some View {
        let s = activeTab
        let providers = Array(NSOrderedSet(array: s.models.map { String($0.prefix { $0 != "/" }) }.filter { !$0.isEmpty })) as? [String] ?? []
        let scoped = providerFilter.isEmpty ? s.models : s.models.filter { $0.hasPrefix(providerFilter + "/") }
        let searching = !query.trimmingCharacters(in: .whitespaces).isEmpty
        let ranked = searching ? fuzzyFilterModels(scoped, query: query) : []
        let groups: [(String, [String])] = providerFilter.isEmpty
            ? s.catalog
            : [(providerFilter, scoped)]

        VStack(spacing: 0) {
            // Header row
            HStack(spacing: 8) {
                WherePip(hue: orb.hueIndex(peer), fallback: Ink.fg, size: 7)
                Text(s.shortModel.isEmpty ? "none" : s.shortModel)
                    .font(.mono(16, .semibold))
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if !isHome, let def = defaultTab, !s.model.isEmpty, s.model != def.model {
                    Button("make default") {
                        Task {
                            do {
                                try await orb.makeDefault(peer: peer, model: s.model, level: s.thinking)
                                note = ""
                            } catch { note = error.localizedDescription }
                        }
                    }
                    .font(.mono(Size.label, .medium))
                    .foregroundStyle(Ink.mute)
                    .buttonStyle(.plain)
                }
                Button("providers ›") {
                    done()
                    nav.openRoute(.providers(peer: peer))
                }
                .font(.mono(Size.label, .medium))
                .foregroundStyle(Ink.mute)
                .buttonStyle(.plain)
            }
            .padding(.horizontal, Metric.margin)
            .padding(.top, 14)
            .padding(.bottom, 8)

            // Search box
            HStack(spacing: 8) {
                SearchIcon(color: Ink.meta, size: 14)
                TextField("Search \(s.models.count) models…", text: $query)
                    .font(.mono(Size.body))
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                if !query.isEmpty {
                    Button { query = "" } label: { CloseIcon(color: Ink.meta, size: 11).frame(width: 24, height: 24) }
                        .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 9)
            .background(Ink.recessed, in: RoundedRectangle(cornerRadius: Metric.softRadius))
            .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(Ink.rule, lineWidth: 1))
            .padding(.horizontal, Metric.margin)
            .padding(.bottom, 8)

            // Provider filter chips with tightest remaining quota %
            if !providers.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        Button { providerFilter = "" } label: {
                            OrbChip(label: "all", kind: providerFilter.isEmpty ? .inverted : .outline)
                        }
                        .buttonStyle(.plain)
                        ForEach(providers, id: \.self) { prov in
                            let acct = accounts.first(where: { $0.provider == prov && $0.active }) ?? accounts.first(where: { $0.provider == prov })
                            let tight = acct?.windows.min(by: { $0.left < $1.left })
                            let suffix = tight.map { " \(Int($0.left.rounded()))%" } ?? ""
                            let warn = (tight?.left ?? 100) < 15
                            Button {
                                providerFilter = providerFilter == prov ? "" : prov
                            } label: {
                                OrbChip(label: shortProviderName(prov) + suffix, kind: providerFilter == prov ? .inverted : .outline, warn: warn)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, Metric.margin)
                }
                .padding(.bottom, 8)
            }

            if !defaultToast.isEmpty {
                Text(defaultToast)
                    .font(.mono(Size.label, .medium))
                    .foregroundStyle(Ink.active)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, Metric.margin)
                    .padding(.bottom, 6)
            }

            // Models list
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if s.models.isEmpty {
                        VStack(spacing: 10) {
                            Text("No model available yet")
                                .font(.mono(Size.body, .semibold))
                            Text("Connect a provider account or add an API key.")
                                .font(.mono(Size.small))
                                .foregroundStyle(Ink.meta)
                            OrbButton(label: "connect a provider", inverted: true) {
                                done()
                                nav.openRoute(.providers(peer: peer))
                            }
                        }
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 32)
                    } else if searching {
                        if ranked.isEmpty {
                            Text("no matching models")
                                .font(.mono(Size.small))
                                .foregroundStyle(Ink.meta)
                                .padding(.horizontal, Metric.margin)
                                .padding(.vertical, 16)
                        } else {
                            Caps("matches · \(ranked.count)")
                                .padding(.horizontal, Metric.margin)
                                .padding(.top, 10).padding(.bottom, 4)
                            ForEach(ranked, id: \.self) { id in
                                modelRow(id: id, s: s, showProvider: true)
                            }
                        }
                    } else {
                        ForEach(groups, id: \.0) { provider, ids in
                            if !ids.isEmpty {
                                Caps("\(provider) · \(ids.count)")
                                    .padding(.horizontal, Metric.margin)
                                    .padding(.top, 12).padding(.bottom, 4)
                                ForEach(ids, id: \.self) { id in
                                    modelRow(id: id, s: s, showProvider: false)
                                }
                            }
                        }
                    }

                    Button {
                        done()
                        nav.openRoute(.providers(peer: peer))
                    } label: {
                        HStack(spacing: 6) {
                            PlusIcon(color: Ink.mute, size: 12)
                            Text("connect a provider").font(.mono(Size.body, .medium)).foregroundStyle(Ink.mute)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, Metric.margin).padding(.vertical, 14)
                    }
                    .buttonStyle(.plain)
                }
            }
            .frame(maxHeight: .infinity)

            // Per-provider accounts switcher
            let acctProvider = providerFilter.isEmpty ? s.providerID : providerFilter
            let mine = accounts.filter { $0.provider == acctProvider }
            if !mine.isEmpty {
                Rule()
                VStack(alignment: .leading, spacing: 6) {
                    Caps("account · \(acctProvider) · \(s.where.isEmpty ? device : s.where)")
                    ForEach(mine.indices, id: \.self) { i in
                        let a = mine[i]
                        Button {
                            Task {
                                do {
                                    _ = try await orb.ask("account", ["machine": peer, "provider": a.provider, "account": a.id])
                                    note = ""
                                } catch { note = error.localizedDescription }
                                accounts = (try? await orb.ask("accounts", ["machine": peer], as: [Account].self)) ?? accounts
                            }
                        } label: {
                            HStack(spacing: 10) {
                                Dot(color: a.active ? Ink.fg : Ink.rule, size: 7)
                                Text(a.name).font(.mono(Size.small, a.active ? .semibold : .regular)).lineLimit(1)
                                Spacer(minLength: 0)
                                if let tight = a.windows.min(by: { $0.left < $1.left }) {
                                    Text("\(tight.name) \(Int(tight.left.rounded()))%")
                                        .font(.mono(Size.label))
                                        .foregroundStyle(tight.left < 15 ? Ink.rupture : Ink.meta)
                                }
                            }
                            .padding(.vertical, 4)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    if !note.isEmpty {
                        Text(note).font(.mono(Size.label)).foregroundStyle(Ink.rupture)
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.vertical, 10)
            }

            // Reasoning levels at thumb position
            if !s.levels.isEmpty {
                Rule()
                HStack(spacing: 8) {
                    Caps("reasoning")
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 6) {
                            ForEach(s.levels, id: \.self) { level in
                                Button {
                                    selectionHaptic()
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
                                } label: {
                                    OrbChip(label: level, kind: level == s.thinking ? .inverted : .outline)
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                .padding(.horizontal, Metric.margin)
                .padding(.vertical, 10)
            }
        }
        .background(Ink.bg)
        .font(.mono())
        .foregroundStyle(Ink.fg)
        .presentationDetents([.medium, .large])
        .presentationSizing(.form)
        .presentationDragIndicator(.visible)
        .task(id: peer) {
            async let loadDef: Void = orb.readDefault(peer: peer)
            async let loadAccts = try? orb.ask("accounts", ["machine": peer], as: [Account].self)
            _ = await loadDef
            accounts = (await loadAccts) ?? []
        }
        .onChange(of: s.models) { _, _ in
            if !providerFilter.isEmpty && !s.models.contains(where: { $0.hasPrefix(providerFilter + "/") }) {
                providerFilter = ""
            }
        }
    }

    private func modelRow(id: String, s: Tab, showProvider: Bool) -> some View {
        let on = id == s.model
        let provider = String(id.prefix { $0 != "/" })
        let short = id.contains("/") ? String(id.drop { $0 != "/" }.dropFirst()) : id
        return HStack(spacing: 8) {
            Button {
                selectionHaptic()
                if isHome {
                    Task {
                        do {
                            try await orb.makeDefault(peer: peer, model: id)
                            done()
                        } catch { note = error.localizedDescription }
                    }
                } else {
                    orb.send("model", ["tab": s.id, "name": id])
                    done()
                }
            } label: {
                HStack(spacing: 8) {
                    Text(short)
                        .font(.mono(Size.body, on ? .semibold : .regular))
                        .foregroundStyle(Ink.fg)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if showProvider && !provider.isEmpty {
                        Text(provider).font(.mono(Size.label)).foregroundStyle(Ink.meta).lineLimit(1)
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if id == defaultTab?.model {
                Text("default").font(.mono(Size.label, .medium)).foregroundStyle(Ink.meta)
            } else if !isHome {
                Button("set default") {
                    selectionHaptic()
                    Task {
                        do {
                            try await orb.makeDefault(peer: peer, model: id)
                            note = ""
                            defaultToast = "default model updated"
                            try? await Task.sleep(for: .seconds(1.5))
                            if defaultToast == "default model updated" { defaultToast = "" }
                        } catch { note = error.localizedDescription }
                    }
                }
                .font(.mono(Size.label, .medium))
                .foregroundStyle(Ink.meta)
                .buttonStyle(.plain)
            }
            if on { Dot(color: Ink.fg, size: 7) }
        }
        .padding(.horizontal, Metric.margin)
        .padding(.vertical, 10)
    }
}
