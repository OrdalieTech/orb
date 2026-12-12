import SwiftUI
import UIKit

/// The prompt box: a draft per conversation, the slash palette and `@` completion above it, and
/// under it where it runs, the model and its reasoning, what the context and plan have left, and
/// send, or queue and steer while Orb works. ↩ sends, ⇧↩ breaks the line, esc stops a turn.
struct PromptBox<Place: View>: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let tab: Tab?
    let place: Place
    let send: (String) -> Void
    @State private var cursor = 0
    @State private var found: [Completion] = []
    @State private var picked = 0
    @State private var height: CGFloat = 22
    @State private var recalled: Int? = nil // which of the messages sent here the box holds, ↑ walking back

    init(tab: Tab?, place: Place, send: @escaping (String) -> Void) {
        self.tab = tab
        self.place = place
        self.send = send
    }

    private var draft: Binding<String> {
        Binding { nav.drafts[tab?.id ?? "", default: ""] } set: { nav.drafts[tab?.id ?? ""] = $0 }
    }

    /// Typing / opens the palette: the app's commands and the Orb's, filtered as you type.
    private var commands: [Command] {
        let text = draft.wrappedValue
        guard text.hasPrefix("/"), !text.contains(where: \.isWhitespace) else { return [] }
        let q = text.dropFirst().lowercased()
        let all = orb.state.commands + (tab?.commands ?? [])
        return all.filter { $0.name.lowercased().hasPrefix(q) } + all.filter { !$0.name.lowercased().hasPrefix(q) && $0.name.lowercased().contains(q) }
    }

    /// The `@` token the cursor is in, which the Orb completes as the TUI does: skills, then files.
    private var at: String? {
        let before = (draft.wrappedValue as NSString).substring(to: min(cursor, (draft.wrappedValue as NSString).length))
        let token = before.split(separator: /\s/, omittingEmptySubsequences: false).last.map(String.init) ?? ""
        return token.hasPrefix("@") && tab != nil ? token : nil
    }

    private var choices: [(label: String, hint: String, pick: () -> Void)] {
        let commands = commands
        if !commands.isEmpty {
            return commands.map { c in
                ("/" + c.name, c.hint, {
                    if c.now { draft.wrappedValue = ""; send("/" + c.name) } else { draft.wrappedValue = "/" + c.name + " " }
                })
            }
        }
        guard let at else { return [] }
        return found.map { f in
            (f.text.hasPrefix("/skill:") ? "◆ " + f.label : f.label, f.detail, {
                // A folder keeps the token open, so completion goes on inside it.
                let text = draft.wrappedValue as NSString
                let end = text.rangeOfCharacter(from: .whitespacesAndNewlines, range: NSRange(location: cursor, length: text.length - cursor)).location
                let gap = f.text.hasSuffix("/") || f.text.hasSuffix("/\"") ? "" : " "
                draft.wrappedValue = text.substring(to: cursor - (at as NSString).length) + f.text + gap + (end == NSNotFound ? "" : text.substring(from: end))
            })
        }
    }

    var body: some View {
        let choices = choices
        let busy = tab?.busy == true
        VStack(alignment: .leading, spacing: 0) {
            if !choices.isEmpty {
                ScrollViewReader { scroll in
                    ScrollView {
                        VStack(spacing: 0) {
                            ForEach(choices.indices, id: \.self) { i in
                                HStack(spacing: 12) {
                                    Text(choices[i].label).font(.mono(Size.body, .semibold)).lineLimit(1)
                                    Text(choices[i].hint).font(.mono(Size.small)).foregroundStyle(Ink.meta).lineLimit(1)
                                    Spacer(minLength: 0)
                                }
                                .padding(.horizontal, 14).padding(.vertical, 6)
                                .background(i == picked ? Ink.fg.opacity(0.08) : .clear).contentShape(.rect)
                                .onTapGesture { choices[i].pick() }
                                .id(i)
                            }
                        }
                    }
                    .frame(maxHeight: 220).fixedSize(horizontal: false, vertical: true)
                    .onChange(of: picked) { scroll.scrollTo(picked) }
                }
                Rule()
            }
            Editor(text: draft, cursor: $cursor, height: $height, focus: nav.focus) { key in
                switch key {
                case .up where !choices.isEmpty: picked = max(0, picked - 1)
                case .down where !choices.isEmpty: picked = min(choices.count - 1, picked + 1)
                // ↑ in an empty box brings back what was sent before, as in the TUI; ↓ comes forward.
                case .up, .down:
                    let sent = tab.map { orb.feed($0.id).rows.filter { $0.kind == "you" && $0.via.isEmpty }.map(\.text) } ?? []
                    guard draft.wrappedValue.isEmpty || recalled.map({ sent.indices.contains($0) && sent[$0] == draft.wrappedValue }) == true else { return false }
                    let next = (recalled ?? sent.count) + (key == .up ? -1 : 1)
                    guard next >= 0 else { return true }
                    recalled = next < sent.count ? next : nil
                    draft.wrappedValue = recalled.map { sent[$0] } ?? ""
                // ↩ on a command typed in full runs it; otherwise ↩ and ⇥ take the choice.
                case .enter where commands.indices.contains(picked) && draft.wrappedValue == "/" + commands[picked].name: take().map(send)
                case .tab where !choices.isEmpty, .enter where !choices.isEmpty: choices[min(picked, choices.count - 1)].pick()
                case .enter: take().map(send)
                case .escape where !choices.isEmpty: found = []; if draft.wrappedValue.hasPrefix("/") { draft.wrappedValue = "" }
                case .escape where busy: orb.send("abort", ["tab": tab!.id])
                default: return false
                }
                return true
            }
            .overlay(alignment: .topLeading) {
                if draft.wrappedValue.isEmpty {
                    Text(busy ? "steer or queue a message" : "What should we work on?").font(.mono(Size.body + 1)).foregroundStyle(Ink.meta).allowsHitTesting(false)
                }
            }
            .padding(.horizontal, 14).padding(.top, 12).padding(.bottom, 6)
            HStack(spacing: 14) {
                place.font(.mono(Size.small, .semibold))
                if let tab { Model(t: tab) }
                Spacer(minLength: 0)
                if let tab {
                    Gauges(t: tab)
                }
                if busy && draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    Pill("stop", color: Ink.rupture) { orb.send("abort", ["tab": tab!.id]) }
                } else if busy {
                    Pill("queue") { take().map(send) }
                    Pill("steer", filled: true) { take().map { orb.send("steer", ["tab": tab!.id, "text": $0]) } }
                } else {
                    Pill("send", filled: true) { take().map(send) }
                }
            }
            .padding(.horizontal, 14).padding(.bottom, 10)
        }
        .surface(14)
        .frame(maxWidth: 820).padding(.horizontal, 16).padding(.bottom, 16)
        // Files dropped from the Finder are cited, as `@` would: this Mac's own, for a conversation here.
        .dropDestination(for: URL.self) { urls, _ in
            guard tab?.remote == false else { return false }
            let cites = urls.map { $0.path.contains(" ") ? "@\"\($0.path)\"" : "@" + $0.path }
            draft.wrappedValue += (draft.wrappedValue.isEmpty || draft.wrappedValue.hasSuffix(" ") ? "" : " ") + cites.joined(separator: " ") + " "
            return true
        }
        .onChange(of: choices.count) { picked = 0 }
        .task(id: at) {
            guard let at, let tab else { found = []; return }
            try? await Task.sleep(for: .milliseconds(120))
            found = (try? await orb.ask("complete", ["tab": tab.id, "text": String(at.dropFirst())], as: [Completion].self)) ?? []
        }
    }

    private func take() -> String? {
        let text = draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }
        draft.wrappedValue = ""
        recalled = nil
        return text
    }
}

/// The model and its reasoning as a small meter (one bar per level it takes, lit up to the
/// current one); a click, ⌘⇧M or /model opens the picker.
private struct Model: View {
    @Environment(Nav.self) private var nav
    let t: Tab

    var body: some View {
        let at = t.levels.firstIndex(of: t.thinking) ?? -1
        Button { nav.picking.toggle() } label: {
            HStack(spacing: 6) {
                Text(t.model.isEmpty ? "model" : String(t.model.drop { $0 != "/" }.dropFirst())).lineLimit(1)
                HStack(alignment: .bottom, spacing: 2) {
                    ForEach(t.levels.indices, id: \.self) { i in
                        Rectangle().fill(i <= at && t.levels[i] != "off" ? Ink.fg : Ink.rule).frame(width: 3, height: CGFloat(5 + 2 * i))
                    }
                }
                Image(systemName: "chevron.up.chevron.down").font(.system(size: 8, weight: .semibold))
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain).foregroundStyle(Ink.mute).help(dotted(t.model, t.thinking))
        .popover(isPresented: Bindable(nav).picking, arrowEdge: .top) { ModelPicker(t: t) { nav.picking = false } }
    }
}

/// The models a conversation can switch to, by provider, filtered as you type: ↩ takes the one
/// selected or the first match, ↑↓ move, a double click works too; its reasoning levels under them.
private struct ModelPicker: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let t: Tab
    let done: () -> Void
    @State private var query = ""
    @State private var selected: String? = nil
    @State private var accounts: [Account] = [] // of the machine the conversation runs on
    @State private var note = ""
    @FocusState private var searching: Bool

    var body: some View {
        let shown = t.catalog.map { ($0.provider, $0.models.filter { query.isEmpty || $0.localizedCaseInsensitiveContains(query) }) }.filter { !$0.1.isEmpty }
        let flat = shown.flatMap(\.1)
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Search \(t.models.count) models", text: $query).textFieldStyle(.plain).focused($searching)
                    .onSubmit { pick(selected.flatMap { flat.contains($0) ? $0 : nil } ?? flat.first) }
                    .onKeyPress(.downArrow) { selected = step(flat, 1); return .handled }
                    .onKeyPress(.upArrow) { selected = step(flat, -1); return .handled }
            }
            .font(.mono(Size.body + 1)).padding(.horizontal, 14).padding(.vertical, 11)
            Divider()
            Group {
                if t.models.isEmpty {
                    ContentUnavailableView {
                        Label("No model yet", systemImage: "key")
                    } description: { Text("Sign in to a provider, or add an API key.") } actions: {
                        Button("Providers…") { done(); nav.providers(of: t) }
                    }
                } else if flat.isEmpty {
                    ContentUnavailableView.search(text: query)
                } else {
                    ScrollViewReader { scroll in
                        List(selection: $selected) {
                            ForEach(shown, id: \.0) { provider, models in
                                // A quiet heading, not a sticky one: it scrolls with its models.
                                Caps(provider).padding(.top, 8).selectionDisabled().listRowSeparator(.hidden)
                                ForEach(models, id: \.self) { m in
                                    HStack {
                                        Text(m.dropFirst(provider.count + 1)).font(.mono(Size.body))
                                        Spacer()
                                        if m == t.model { Image(systemName: "checkmark").font(.system(size: 11, weight: .bold)) }
                                    }
                                    .tag(m).listRowSeparator(.hidden)
                                }
                            }
                        }
                        .listStyle(.plain).scrollContentBackground(.hidden)
                        .contextMenu(forSelectionType: String.self, menu: { _ in }, primaryAction: { pick($0.first) })
                        .onChange(of: selected) { if let selected { scroll.scrollTo(selected) } }
                    }
                }
            }
            .frame(maxHeight: .infinity)
            Divider()
            HStack(spacing: 12) {
                account
                Spacer()
                if !t.levels.isEmpty {
                    Image(systemName: "brain").foregroundStyle(.secondary).help("Reasoning")
                    Picker("Reasoning", selection: Binding { t.thinking } set: { orb.send("thinking", ["tab": t.id, "name": $0]) }) {
                        ForEach(t.levels, id: \.self) { Text($0).tag($0) }
                    }
                    .labelsHidden().pickerStyle(.menu).fixedSize()
                }
            }
            .font(.mono(Size.small + 1)).padding(.horizontal, 14).padding(.vertical, 8)
            if !note.isEmpty { Text(note).font(.mono(Size.small)).foregroundStyle(Ink.rupture).padding(.horizontal, 14).padding(.bottom, 8) }
        }
        .presentationDetents([.medium, .large])
        .onAppear {
            searching = true
            selected = t.model
        }
        .task(id: t.peer) { accounts = (try? await orb.ask("accounts", ["machine": t.peer], as: [Account].self)) ?? [] }
    }

    /// The account the model's provider uses on the machine the conversation runs on, the others a
    /// click away with what their plans have left; its providers and accounts in Settings.
    private var account: some View {
        let provider = String(t.model.prefix { $0 != "/" })
        let mine = accounts.filter { $0.provider == provider }
        let place = t.remote ? t.where : device
        return Menu {
            ForEach(mine.indices, id: \.self) { i in
                let a = mine[i]
                Toggle(dotted(a.name, a.windows.min { $0.left < $1.left }.map { "\($0.name) \(Int($0.left))% left" } ?? ""), isOn: Binding { a.active } set: { _ in
                    Task {
                        do { _ = try await orb.ask("account", ["machine": t.peer, "provider": a.provider, "account": a.id]); note = "" } catch { note = error.localizedDescription }
                        accounts = (try? await orb.ask("accounts", ["machine": t.peer], as: [Account].self)) ?? accounts
                    }
                })
            }
            if !mine.isEmpty { Divider() }
            Button("Providers and Accounts on \(place)…") { done(); nav.providers(of: t) }
        } label: {
            Label(mine.first(where: \.active)?.name ?? place, systemImage: "person.crop.circle")
        }
        .menuStyle(.borderlessButton).fixedSize().help("The account \(provider) uses on \(place)")
    }

    private func step(_ flat: [String], _ by: Int) -> String? {
        guard !flat.isEmpty else { return nil }
        let at = selected.flatMap { flat.firstIndex(of: $0) } ?? (by > 0 ? -1 : flat.count)
        return flat[min(max(at + by, 0), flat.count - 1)]
    }

    private func pick(_ model: String?) {
        if let model, model != t.model { orb.send("model", ["tab": t.id, "name": model]) }
        done()
    }
}

/// What the context holds, the plan's window nearest its limit (a click shows them all), what it cost.
private struct Gauges: View {
    let t: Tab
    @State private var plan = false
    var body: some View {
        HStack(spacing: 12) {
            if t.context >= 0.01 { Text("\(Int(t.context * 100))%").foregroundStyle(t.context > 0.8 ? Ink.rupture : Ink.meta).help("of the context window in use") }
            if let u = t.usage, let w = u.windows.min(by: { $0.left < $1.left }) {
                Button("\(w.name) \(Int(w.left))% left") { plan.toggle() }.buttonStyle(.plain).foregroundStyle(w.left < 15 ? Ink.rupture : Ink.meta)
                    .popover(isPresented: $plan) {
                        VStack(alignment: .leading, spacing: 8) {
                            Caps(dotted(String(t.model.prefix { $0 != "/" }), u.plan, "read " + u.at.ago))
                            ForEach(u.windows, id: \.self) { Quota(w: $0) }
                        }
                        .padding(14).frame(width: 340).font(.mono())
                    }
            }
            if t.cost >= 0.005 { Text(String(format: "$%.2f", t.cost)).foregroundStyle(Ink.meta) }
        }
        .font(.mono(Size.small)).lineLimit(1)
    }
}

private struct Pill: View {
    let label: String
    var filled = false
    var color = Ink.fg
    let action: () -> Void
    init(_ label: String, filled: Bool = false, color: Color = Ink.fg, action: @escaping () -> Void) {
        self.label = label; self.filled = filled; self.color = color; self.action = action
    }
    var body: some View {
        Button(action: action) {
            Text(label).font(.mono(Size.small + 1, .semibold)).foregroundStyle(filled ? Ink.bg : color)
                .padding(.horizontal, 12).padding(.vertical, 4)
                .background(filled ? color : .clear, in: .capsule).overlay(Capsule().stroke(color))
        }
        .buttonStyle(.plain)
    }
}

/// A plugin waiting on an answer, over the whole app on the rupture red: an approval, a pairing, or
/// one question of a series. The request's first line is the question, the rest scrolls under it;
/// the choices wait at the bottom, the ordinary question's default filled black.
struct Interrupt: View {
    let ask: Ask
    let answer: (String?) -> Void
    @State private var text = ""
    @Environment(\.accessibilityReduceMotion) private var still

    private var word: String {
        switch ask.owner {
        case "permissions": "Approval"
        case "mitosis": "Pairing"
        default: "Question"
        }
    }

    /// Flat, a darker red: neutral choices and the answer field.
    private let shade = Ink.black.opacity(0.12)

    var body: some View {
        let all = (ask.title + "\n" + ask.message).trimmingCharacters(in: .whitespacesAndNewlines)
        let detail = all.drop { $0 != "\n" }.trimmingCharacters(in: .whitespacesAndNewlines)
        GeometryReader { g in
            VStack(alignment: .leading, spacing: 0) {
                Card(word: word).frame(height: min(96, g.size.height * 0.15)).padding(.top, 8)
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        Text(all.prefix { $0 != "\n" }).font(.mono(Size.body + 6, .bold))
                        if !detail.isEmpty { Text(detail).font(.mono(Size.small + 1)) }
                    }
                    .textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading).padding(16)
                }
                // Long choices scroll too, in at most half the screen.
                ScrollView {
                    VStack(spacing: 8) {
                        ForEach(ask.choices.indices, id: \.self, content: choice)
                        if ask.free {
                            TextField("", text: $text, prompt: Text("Type an answer").foregroundStyle(Ink.black.opacity(0.6)))
                                .textFieldStyle(.plain).font(.mono(Size.body + 1)).submitLabel(.send)
                                .padding(.horizontal, 16).frame(minHeight: 56).background(shade)
                                .onSubmit { if !text.isEmpty { answer(text); text = "" } }
                        }
                    }
                    .padding(.horizontal, 16)
                }
                .frame(maxHeight: g.size.height * 0.5).fixedSize(horizontal: false, vertical: true)
                HStack {
                    Text(ask.owner).lineLimit(1)
                    Spacer()
                    Button { answer(nil) } label: { Text("Dismiss").frame(minHeight: 44).contentShape(.rect) }.keyboardShortcut(.cancelAction)
                }
                .font(.mono(Size.small, .semibold)).padding(.horizontal, 16)
            }
        }
        .foregroundStyle(Ink.black).tint(Ink.black).buttonStyle(.plain)
        .background(Ink.rupture.ignoresSafeArea())
        .accessibilityAddTraits(.isModal)
        // It rises over the app; with Reduce Motion it only fades in.
        .transition(still ? .opacity : .move(edge: .bottom))
    }

    /// A choice as a full-width row, ⌘1 to ⌘9 for the first nine; pairing takes no shortcut, so a
    /// keystroke meant for something else never lets a device in.
    private func choice(_ i: Int) -> some View {
        let first = i == 0 && word == "Question", pairing = ask.owner == "mitosis"
        return Button { answer(ask.choices[i]) } label: {
            HStack(spacing: 12) {
                if !pairing { Text("\(i + 1)") }
                Text(ask.choices[i]).frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.mono(Size.body + 1, .semibold)).foregroundStyle(first ? Ink.rupture : Ink.black)
            .padding(.horizontal, 16).padding(.vertical, 12).frame(minHeight: 56)
            .background(first ? Ink.black : shade).contentShape(.rect)
        }
        .keyboardShortcut(i < 9 && !pairing ? KeyboardShortcut(KeyEquivalent(Character(String(i + 1)))) : nil)
    }
}

/// The tangent circles use the same 128-unit space as desktop/intervention.svg.
private struct Card: View {
    let word: String
    var body: some View {
        Canvas { ctx, size in
            let font = UIFont.systemFont(ofSize: 100, weight: .bold, width: .condensed)
            let text = ctx.resolve(Text(word).font(Font(font as CTFont)).foregroundStyle(Ink.black))
            let box = text.measure(in: CGSize(width: CGFloat.greatestFiniteMagnitude, height: .greatestFiniteMagnitude))
            // Reserve room for ascenders and descenders outside the capital height.
            let top = size.height * 0.06, base = size.height * 0.78, h = base - top
            guard h > 0 else { return }
            let sy = h / font.capHeight, sx = min((size.width * 0.7 - 16) / box.width, sy)
            var letters = ctx
            letters.translateBy(x: 16, y: base)
            letters.scaleBy(x: sx, y: sy)
            letters.draw(text, at: CGPoint(x: 0, y: -text.firstBaseline(in: box)), anchor: .topLeading)
            let x0 = 16 + box.width * sx + h / 6
            let remaining = size.width - x0 - 16
            guard remaining > 0 else { return }
            let unit = min(remaining, h) / 128
            ctx.translateBy(x: x0 + remaining / 2, y: top + h / 2)
            ctx.rotate(by: .degrees(-32))
            ctx.scaleBy(x: unit, y: unit)
            func circle(_ r: CGFloat) -> Path {
                Path(ellipseIn: CGRect(x: 58 - 2 * r, y: -r, width: 2 * r, height: 2 * r))
            }
            let rings: [(CGFloat, CGFloat)] = [(58, 2), (54, 2.5), (49, 3), (43, 4), (36, 6)]
            for (r, width) in rings {
                ctx.stroke(circle(r), with: .color(Ink.black), lineWidth: width)
            }
            ctx.fill(circle(26), with: .color(Ink.black))
        }
        .accessibilityElement().accessibilityLabel(word).accessibilityAddTraits(.isHeader)
    }
}

enum Key { case enter, up, down, tab, escape }

/// The text the prompt box edits: the system's own field, growing with what is typed, its cursor
/// taken at the end; the box's buttons send.
private struct Editor: View {
    @Binding var text: String
    @Binding var cursor: Int
    @Binding var height: CGFloat
    let focus: Int // grows each time the box is asked for
    let key: (Key) -> Bool
    @FocusState private var focused: Bool

    var body: some View {
        TextField("", text: $text, axis: .vertical).font(.mono(Size.body + 1)).lineLimit(1...8).focused($focused)
            .onChange(of: text, initial: true) { cursor = (text as NSString).length }
            .onChange(of: focus) { focused = true }
    }
}
