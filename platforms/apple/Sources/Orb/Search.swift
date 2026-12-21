import OrbKit
import SwiftUI

/// Search (検索), as a ⌘K menu: the field focused with the keyboard up, then `New conversation` and
/// every conversation under the lists' date labels in Home's order. Typing filters at once on the
/// title, folder, device and preview line, best matches first; the view's own search over every
/// conversation adds what Home does not hold under `Older` (message text is not searched: the
/// view does not serve it). The picked row is `sunk`; ↑↓ move it, ⏎ opens it, esc closes. A page
/// pushed over Home on phones, a sheet on wide layouts.
struct ConversationSearch: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let sheet: Bool

    @State private var query = ""
    /// The picked row: 0 is New conversation, then the matches in order.
    @State private var picked = 0
    /// What the view found that Home does not hold (`search` reaches every conversation).
    @State private var older: [Entry] = []
    @FocusState private var focused: Bool

    private var typed: String { query.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Home's order while empty; typed, the matches best first: the title's start, then anywhere
    /// in the title, then the folder or device, then the preview line, each in Home's order.
    private var matches: [Entry] {
        let q = typed
        guard !q.isEmpty else { return orb.home.entries }
        func rank(_ e: Entry) -> Int? {
            let title = namedTitle(e.title)
            if title.range(of: q, options: [.caseInsensitive, .diacriticInsensitive, .anchored]) != nil { return 0 }
            if title.localizedCaseInsensitiveContains(q) { return 1 }
            if e.folder.localizedCaseInsensitiveContains(q) || e.where.localizedCaseInsensitiveContains(q) { return 2 }
            if e.detail.localizedCaseInsensitiveContains(q) { return 3 }
            return nil
        }
        return orb.home.entries.enumerated()
            .compactMap { i, e in rank(e).map { (rank: $0, at: i, e: e) } }
            .sorted { ($0.rank, $0.at) < ($1.rank, $1.at) }
            .map(\.e)
    }

    var body: some View {
        let rows = matches + older
        // Typed, the matches stand alone, best first; empty, the list under its date labels.
        let sections = typed.isEmpty ? dateSections(rows) : [(label: "", rows: matches), (label: "Older", rows: older)].filter { !$0.rows.isEmpty }
        VStack(spacing: 0) {
            field
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 1) {
                        Button { startNew() } label: {
                            HStack(spacing: 10) {
                                PlusIcon(color: Ink.mute, size: 13)
                                Text("New conversation").font(.sans(duo.uiSize)).foregroundStyle(Ink.fg)
                                Spacer(minLength: 0)
                                if sheet { KeyCap(glyph: "⌘N") }
                            }
                            .padding(.horizontal, 10)
                            .frame(minHeight: 44)
                            .background(picked == 0 ? Ink.sunk : .clear, in: RoundedRectangle(cornerRadius: Metric.row))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.press)
                        .id(0)
                        if rows.isEmpty && !query.isEmpty {
                            Text("Nothing matches")
                                .font(.sans(13))
                                .foregroundStyle(Ink.faint)
                                .padding(.horizontal, 10)
                                .padding(.vertical, 14)
                        }
                        ForEach(Array(sections.enumerated()), id: \.offset) { i, section in
                            if !section.label.isEmpty { DateLabel(text: section.label, first: false) }
                            ForEach(section.rows) { e in
                                let at = (rows.firstIndex { $0.key == e.key } ?? 0) + 1
                                Button { open(e) } label: {
                                    ActivityRow(e: e, selected: picked == at, onSide: false)
                                }
                                .buttonStyle(.press)
                                .id(at)
                            }
                        }
                        Color.clear.frame(height: 24)
                    }
                    .padding(.horizontal, 8)
                    .padding(.top, 4)
                }
                .scrollDismissesKeyboard(.interactively)
                .onChange(of: picked) { _, p in proxy.scrollTo(p) }
            }
        }
        .background(Ink.panel)
        .background(keys(count: rows.count))
        .onChange(of: query) { _, _ in picked = typed.isEmpty || matches.isEmpty ? 0 : 1 }
        // Home holds a month: the view searches every conversation, and what Home lacks comes after.
        .task(id: typed) {
            guard !typed.isEmpty else { older = []; return }
            do { try await Task.sleep(for: .milliseconds(220)) } catch { return }
            let found = (try? await orb.ask("search", ["text": typed], as: [Entry].self)) ?? []
            let shown = Set(orb.home.entries.map(\.key))
            older = found.filter { !shown.contains($0.key) }
        }
        .onAppear {
            nav.sideSearching = true
            focused = true
        }
        .onDisappear { nav.sideSearching = false }
    }

    private var field: some View {
        HStack(spacing: 8) {
            if !sheet {
                Button { close() } label: {
                    ChevronIcon(dir: .left, color: Ink.fg, size: 18)
                        .frame(width: 36, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Back")
            }
            // The field has no box: the words, and `esc` at the right where a keyboard closes it.
            HStack(spacing: 8) {
                TextField("", text: $query, prompt: Text("Search conversations").foregroundStyle(Ink.faint))
                    .font(.sans(15))
                    .foregroundStyle(Ink.fg)
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .submitLabel(.go)
                    .focused($focused)
                    .onSubmit { openPicked() }
                if !query.isEmpty {
                    Button { query = "" } label: {
                        CloseIcon(color: Ink.meta, size: 10)
                            .frame(width: 28, height: 28)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .accessibilityLabel("Clear search")
                }
                if sheet {
                    Text("esc").font(.mono(12)).foregroundStyle(Ink.faint)
                }
            }
            .padding(.leading, sheet ? 10 : 2)
            .padding(.trailing, 4)
            .frame(height: 44)
        }
        .padding(.leading, sheet ? Metric.margin : max(6, duo.topLeadingOcclusionInset))
        .padding(.trailing, Metric.margin)
        .padding(.top, sheet ? 16 : 6)
        .padding(.bottom, 8)
    }

    /// ↑↓ move the pick, esc closes; ⏎ is the field's submit.
    private func keys(count: Int) -> some View {
        Group {
            Button("") { picked = max(0, picked - 1) }.keyboardShortcut(.upArrow, modifiers: [])
            Button("") { picked = min(count, picked + 1) }.keyboardShortcut(.downArrow, modifiers: [])
            Button("") { close() }.keyboardShortcut(.cancelAction)
        }
        .frame(width: 0, height: 0)
        .opacity(0)
        .accessibilityHidden(true)
    }

    private func openPicked() {
        let rows = matches + older
        if picked == 0 { startNew() } else if rows.indices.contains(picked - 1) { open(rows[picked - 1]) }
    }

    private func open(_ e: Entry) {
        close()
        nav.openEntry(e, orb: orb)
    }

    private func startNew() {
        close()
        nav.showHome()
        nav.requestFocus(for: "")
    }

    private func close() {
        focused = false
        nav.searching = false
    }
}
