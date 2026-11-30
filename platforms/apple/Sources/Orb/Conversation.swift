import SwiftUI

/// A conversation as the view sends it: its rows grouped in turns, what streams in followed only by
/// a reader at the bottom, earlier messages loading as the reader reaches them, the prompt (or the
/// question it asks) under it, and the terminal where it runs, when asked for.
struct Conversation: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.go) private var go
    let t: Tab
    @State private var position = ScrollPosition(edge: .bottom)
    @State private var follow = true
    @State private var kept: String? = nil // the turn read at the top while earlier messages load above it
    @State private var dismissedActing = false

    var body: some View {
        split
            .navigationTitle(t.title.isEmpty ? "new session" : t.title)
            .toolbar {
                Button { nav.inspector.toggle() } label: { Label("Inspector", systemImage: "sidebar.right") }.help("Model, usage and where it runs  ⌥⌘I")
            }
            .inspector(isPresented: Bindable(nav).inspector) { Details(t: t).inspectorColumnWidth(min: 260, ideal: 300, max: 400) }
    }

    @ViewBuilder private var split: some View {
        page
    }

    private var page: some View {
        VStack(spacing: 0) {
            if t.acting && !dismissedActing {
                PatternBlue(stop: { orb.send("abort", ["tab": t.id]) }, dismiss: { dismissedActing = true })
            }
            // The conversation scrolls on under the box, as in Messages.
            transcript.safeAreaInset(edge: .bottom, spacing: 0) {
                VStack(spacing: 6) {
                    // Read further up, the latest is a click away.
                    if !follow {
                        Button { follow = true; withAnimation { position.scrollTo(edge: .bottom) } } label: {
                            Image(systemName: "arrow.down").font(.system(size: 13, weight: .semibold)).frame(width: 30, height: 30).contentShape(.circle)
                        }
                        .buttonStyle(.plain).surface(15).help("Latest").transition(.opacity.combined(with: .scale(scale: 0.8)))
                    }
                    if !t.status.isEmpty || !t.online {
                        HStack(spacing: 8) {
                            if !t.online { Dot(color: Ink.meta, size: 6, pulse: !t.status.hasPrefix("ended")) }
                            Text(t.status.isEmpty ? "reconnecting" : t.status).font(.mono(Size.small)).foregroundStyle(Ink.mute).lineLimit(2)
                        }
                        .padding(.horizontal, 12).padding(.vertical, 6).surface(10)
                    }
                    if let ask = t.ask {
                        Interrupt(ask: ask) { orb.send("answer", ["tab": t.id, "value": $0 as Any? ?? NSNull()]) }
                    } else {
                        VStack(spacing: 0) {
                            LiveActivityBar(tab: t).padding(.horizontal, 16)
                            ActivityRail(active: t.busy || t.streaming, color: t.ask != nil ? Ink.rupture : Ink.fg)
                            PromptBox(tab: t, place: Text(t.remote ? t.where : device).foregroundStyle(t.remote ? orb.hue(t.peer) : Ink.mute)) { text in
                                follow = true
                                position.scrollTo(edge: .bottom)
                                Task { (try? await orb.ask("send", ["tab": t.id, "text": text], as: Outcome.self)).map(go) }
                            }
                        }
                    }
                }
            }
        }
        .frame(minHeight: 240)
        .animation(.easeOut(duration: 0.15), value: follow)
        .onChange(of: t.acting) { _, acting in if !acting { dismissedActing = false } }
    }

    private var transcript: some View {
        let rows = orb.feed(t.id).rows
        let turns = turns(rows)
        let lastRowLive = rows.last?.live == true
        return ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                // Reaching the top loads the hundred messages before it; what was read stays in place.
                if t.earlier {
                    ProgressView().controlSize(.small).frame(maxWidth: .infinity).padding(.vertical, 12)
                        .onAppear {
                            kept = turns.first?.first?.k
                            orb.send("earlier", ["tab": t.id])
                        }
                }
                ForEach(turns, id: \.first!.k) { Turn(rows: $0, tab: t.id).equatable() }
                // Room under the last message, where the caret or working cue waits while Orb runs.
                Group {
                    if t.streaming {
                        Rectangle().fill(Ink.rupture).frame(width: 8, height: 16)
                    } else if t.busy && !lastRowLive {
                        WorkingCue(text: t.status.isEmpty ? "working…" : t.status)
                    } else {
                        Color.clear.frame(height: 16)
                    }
                }
                .padding(.leading, 28).padding(.top, 6).padding(.bottom, 24)
            }
            .scrollTargetLayout()
            .frame(maxWidth: 820).frame(maxWidth: .infinity)
            .textSelection(.enabled)
        }
        .scrollPosition($position)
        .defaultScrollAnchor(.bottom, for: .initialOffset)
        .overlay {
            if turns.isEmpty {
                if t.busy {
                    WorkingCue(text: t.status.isEmpty ? "working…" : t.status)
                } else if t.loaded {
                    Caps("ready")
                } else {
                    ProgressView().controlSize(.small)
                }
            }
        }
        .onChange(of: turns.first?.first?.k) {
            if let k = kept {
                position.scrollTo(id: k, anchor: .top)
                kept = nil
            }
        }
        // Anchored at the top, the list never moves on its own: what streams in follows only a
        // reader at the bottom. Scrolling away leaves them where they read until they come back down, or send.
        .onScrollGeometryChange(for: CGFloat.self, of: \.contentSize.height) { _, _ in if follow { position.scrollTo(edge: .bottom) } }
        .onScrollPhaseChange { _, phase, context in
            if phase == .idle {
                let g = context.geometry
                follow = g.contentOffset.y + g.containerSize.height >= g.contentSize.height - 32
            }
        }
    }

    /// A turn is one speaker's run: what the person said, or everything Orb said and did until the next one.
    private func turns(_ rows: [Row]) -> [[Row]] {
        var out: [[Row]] = [], run: [Row] = []
        for r in rows {
            if r.kind == "you" {
                if !run.isEmpty { out.append(run) }
                out.append([r])
                run = []
            } else { run.append(r) }
        }
        if !run.isEmpty { out.append(run) }
        return out
    }
}

/// What the person said sits at right on a soft ground (a peer's says it came by Mitosis); Orb just
/// speaks, full width, its actions inline. A turn redraws only when its rows change.
private struct Turn: View, Equatable {
    @Environment(Nav.self) private var nav
    let rows: [Row]
    let tab: String
    @State private var hovering = false

    nonisolated static func == (a: Turn, b: Turn) -> Bool { a.rows == b.rows && a.tab == b.tab }

    var body: some View {
        if rows.count == 1, let you = rows.first, you.kind == "you" {
            VStack(alignment: .trailing, spacing: 6) {
                if !you.via.isEmpty { Caps("from a peer", color: Ink.blue) }
                Pictures(refs: you.images, tab: tab)
                if !you.text.isEmpty {
                    Text(tokens(you.text)).lineSpacing(3).padding(.horizontal, 12).padding(.vertical, 8)
                        .background(Ink.fg.opacity(0.07), in: .rect(cornerRadius: 10))
                        .contextMenu {
                            Button("Copy") { copy(you.text) }
                            Button("Edit as New Message") { nav.drafts[tab] = you.text; nav.focus += 1 }
                        }
                }
            }
            .frame(maxWidth: .infinity, alignment: .trailing).padding(.leading, 96).padding(.horizontal, 24).padding(.top, 24).padding(.bottom, 12)
        } else {
            VStack(alignment: .leading, spacing: 10) {
                ForEach(pieces, id: \.first!.k) { piece in
                    if piece.count > 1 || piece[0].block.map(Prose.holds) == true {
                        Prose(blocks: piece.compactMap(\.block))
                    } else if let r = piece.first {
                        switch r.kind {
                        case "md": if let b = r.block { Markdown(b: b) }
                        case "run": if r.actions.count == 1 { ActionView(a: r.actions[0], tab: tab) } else { Worked(r: r, tab: tab) }
                        case "peer": if let ex = r.exchange { PeerExchangeView(ex: ex) }
                        case "note": Folded(text: r.text, color: r.alarm ? Ink.rupture : Ink.meta)
                        default: EmptyView()
                        }
                        // What the tools showed the model stays in view, even while their run is folded.
                        if r.kind == "run" { Pictures(refs: r.images, tab: tab) }
                    }
                }
            }
            .padding(.horizontal, 24).padding(.vertical, 6)
            .onHover { hovering = $0 }
            .overlay(alignment: .topTrailing) {
                if hovering && rows.contains(where: { $0.block != nil }) {
                    Button { copy(plain) } label: { Image(systemName: "doc.on.doc").frame(width: 24, height: 22) }
                        .buttonStyle(.borderless).foregroundStyle(Ink.meta).help("Copy the answer").padding(.trailing, 12)
                }
            }
        }
    }

    /// What Orb wrote in the turn, as text: prose as it reads, code and tables as they are.
    private var plain: String {
        rows.compactMap(\.block).map { b in
            switch b.type {
            case "code", "art": b.text
            case "table": b.rows.map { $0.map { $0.map(\.t).joined() }.joined(separator: "\t") }.joined(separator: "\n")
            default: Prose.text([b]).string
            }
        }
        .joined(separator: "\n\n")
    }

    /// The turn's rows, consecutive prose together as one text a selection runs across.
    private var pieces: [[Row]] {
        rows.reduce(into: []) { out, r in
            if let b = r.block, Prose.holds(b), let last = out.last?.last?.block, Prose.holds(last) {
                out[out.count - 1].append(r)
            } else {
                out.append([r])
            }
        }
    }

    /// Cited files, skills, references and bare URLs stay recognisable after sending.
    private func tokens(_ text: String) -> AttributedString {
        var out = AttributedString(text)
        for m in text.matches(of: /(?:^|\s)(\/skill:[\w.-]+|@\S+|#[\w-]+|https?:\/\/[^\s<>]+)/) {
            let token = m.output.1
            if token.hasPrefix("http://") || token.hasPrefix("https://") {
                var trimmed = token
                while let last = trimmed.last, ".,;:!?)".contains(last) {
                    trimmed = trimmed.dropLast()
                }
                guard !trimmed.isEmpty,
                      let url = URL(string: String(trimmed)),
                      let range = Range(trimmed.startIndex..<trimmed.endIndex, in: out) else { continue }
                out[range].link = url
                out[range].underlineStyle = .single
            } else {
                guard let range = Range(token.startIndex..<token.endIndex, in: out) else { continue }
                if token.hasPrefix("/") {
                    out[range].foregroundColor = Ink.bg
                    out[range].backgroundColor = Ink.fg
                } else { out[range].underlineStyle = .single }
            }
        }
        return out
    }
}

/// A run of actions folds into one line, as the TUI folds exploration, naming what runs now; it opens to the actions.
private struct Worked: View {
    let r: Row, tab: String
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button { open.toggle() } label: {
                ActionLine(verb: r.live ? "working" : "worked", target: dotted(r.what, open ? "" : r.now),
                           result: r.failed > 0 ? "\(r.failed) failed" : "", live: r.live, failed: r.failed > 0, open: open)
            }
            .buttonStyle(.plain)
            if open { ForEach(r.actions) { ActionView(a: $0, tab: tab).padding(.leading, 16) } }
        }
    }
}

/// A thought or a tool call: one line that opens into its whole text, or what it was given and returned.
private struct ActionView: View {
    @Environment(Orb.self) private var orb
    let a: Action, tab: String
    @State private var open = false
    @State private var detail: [String: String] = [:]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button { open.toggle() } label: { ActionLine(verb: a.verb, target: a.target, result: a.result, live: a.live, failed: a.failed, open: open) }
                .buttonStyle(.plain)
            if open {
                VStack(alignment: .leading, spacing: 8) {
                    if a.verb == "thought" {
                        Text(detail["text"] ?? "…").font(.mono(Size.small)).foregroundStyle(Ink.mute)
                    } else {
                        if let args = detail["args"], !args.isEmpty { Caps("input"); Text(args).font(.mono(Size.small)).foregroundStyle(Ink.mute) }
                        Caps("output")
                        Text(detail["output"] ?? "…").font(.mono(Size.small)).foregroundStyle(a.failed ? Ink.rupture : Ink.fg)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading).padding(12)
                .background(Ink.raised, in: .rect(cornerRadius: 10)).overlay(RoundedRectangle(cornerRadius: 10).stroke(Ink.rule.opacity(0.6)))
                .padding(.leading, 16).padding(.top, 4)
                .task(id: "\(open)\(a.result)\(a.live)") {
                    detail = (try? await orb.ask("detail", ["tab": tab, "key": a.k], as: [String: String].self)) ?? [:]
                }
            }
        }
    }
}

/// One line per action — a tool call, a thought, a group of them: a mark, the verb, what it acted
/// on, what came of it. Live ones get the dot; ones that open show › or ⌄. Every action aligns.
private struct ActionLine: View {
    let verb: String, target: String, result: String
    let live: Bool, failed: Bool, open: Bool

    var body: some View {
        HStack(spacing: 0) {
            Group { if live { TelemetryLoader(color: Ink.rupture, width: 12, height: 10) } else { Text(open ? "⌄" : "›").foregroundStyle(Ink.meta) } }.frame(width: 16, alignment: .leading)
            Text(verb).font(.mono(Size.body, .medium)).frame(width: 76, alignment: .leading)
            Text(target).frame(maxWidth: .infinity, alignment: .leading)
            Text(result).font(.mono(Size.small)).foregroundStyle(failed ? Ink.rupture : Ink.meta).frame(maxWidth: 220, alignment: .trailing).padding(.leading, 8)
        }
        .foregroundStyle(live ? Ink.fg : Ink.mute).lineLimit(1).padding(.vertical, 2).contentShape(.rect)
    }
}

/// Long errors fold to three lines; a click opens them.
private struct Folded: View {
    let text: String, color: Color
    @State private var open = false
    var body: some View {
        Text(text).font(.mono(Size.small + 1)).foregroundStyle(color).lineLimit(open ? nil : 3).onTapGesture { open.toggle() }
    }
}

/// A block of what Orb wrote that is not prose: code, a drawing, or a table.
struct Markdown: View {
    let b: Block

    var body: some View {
        Group { if b.type == "table" { Table(rows: b.rows) } else { Code(b: b) } }
            .padding(.leading, CGFloat(b.depth) * 18)
    }
}

/// Styled runs as text: bold, italic, code on a raised ground, struck, links that open.
func spans(_ spans: [Span]) -> AttributedString {
    spans.reduce(into: AttributedString()) { out, s in
        var a = AttributedString(s.t)
        if s.b { a.font = .mono(Size.body, .semibold) }
        if s.i { a.font = (a.font ?? .mono()).italic() }
        if s.c { a.foregroundColor = Ink.mute; a.backgroundColor = Ink.raised }
        if s.s { a.strikethroughStyle = .single }
        if !s.h.isEmpty, let url = URL(string: s.h) { a.link = url; a.underlineStyle = .single }
        out += a
    }
}

/// Code and drawings keep their lines: a long one scrolls sideways.
private struct Code: View {
    let b: Block
    @State private var copied = false
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Caps(b.lang)
                Spacer()
                Button(copied ? "copied" : "copy") {
                    copy(b.text)
                    copied = true
                    Task { try? await Task.sleep(for: .seconds(1.5)); copied = false }
                }
                .buttonStyle(.plain).font(.mono(Size.label, .medium)).foregroundStyle(copied ? Ink.fg : Ink.meta)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                Text(b.text).font(.mono(Size.small)).lineSpacing(b.type == "art" ? 0 : 2).fixedSize()
            }
        }
        .padding(12).frame(maxWidth: .infinity, alignment: .leading)
        .background(Ink.raised, in: .rect(cornerRadius: 10)).overlay(RoundedRectangle(cornerRadius: 10).stroke(Ink.rule.opacity(0.6)))
    }
}

/// A table as wide as its cells (each up to 28 characters wide, wrapping beyond); a wide one scrolls sideways.
private struct Table: View {
    let rows: [[[Span]]]
    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            Grid(alignment: .topLeading, horizontalSpacing: 0, verticalSpacing: 0) {
                ForEach(rows.indices, id: \.self) { r in
                    if r > 0 { Rule() }
                    GridRow {
                        ForEach(rows[r].indices, id: \.self) { c in
                            Text(spans(rows[r][c])).font(.mono(Size.body - 1, r == 0 ? .semibold : .regular))
                                .frame(maxWidth: 28 * 8, alignment: .leading).fixedSize(horizontal: false, vertical: true)
                                .padding(.horizontal, 8).padding(.vertical, 5)
                        }
                    }
                    .background(r == 0 ? Ink.raised : .clear)
                }
            }
            .overlay(RoundedRectangle(cornerRadius: 6).stroke(Ink.rule.opacity(0.6)))
        }
    }
}

/// Thumbnails fetched small from the Orb, decoded once; a click opens a swipeable gallery of all
/// images in the conversation.
private struct Pictures: View {
    @Environment(Orb.self) private var orb
    let refs: [String], tab: String
    @State private var gallery: Gallery? = nil
    var body: some View {
        if !refs.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(refs, id: \.self) { ref in
                        Picture(ref: ref, tab: tab, px: 384).frame(height: 112).onTapGesture {
                            let all = orb.feed(tab).rows.flatMap(\.images)
                            let items = all.contains(ref) ? all : [ref]
                            gallery = Gallery(refs: items, index: items.firstIndex(of: ref) ?? 0)
                        }
                    }
                }
            }
            .sheet(item: $gallery) { g in
                PictureGallery(refs: g.refs, tab: tab, initialIndex: g.index) { gallery = nil }
            }
        }
    }
    private struct Gallery: Identifiable {
        let id = UUID()
        let refs: [String]
        let index: Int
    }
}

private struct PictureGallery: View {
    let refs: [String], tab: String
    let close: () -> Void
    @State private var index: Int

    init(refs: [String], tab: String, initialIndex: Int, close: @escaping () -> Void) {
        self.refs = refs
        self.tab = tab
        self.close = close
        self._index = State(initialValue: initialIndex)
    }

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            TabView(selection: $index) {
                ForEach(Array(refs.enumerated()), id: \.offset) { idx, ref in
                    Picture(ref: ref, tab: tab, px: 2048)
                        .padding()
                        .tag(idx)
                }
            }
            #if os(iOS)
            .tabViewStyle(.page(indexDisplayMode: .automatic))
            #endif
        }
        .overlay(alignment: .top) {
            HStack {
                if refs.count > 1 {
                    Text("\(index + 1) / \(refs.count)")
                        .font(.mono(Size.small, .medium))
                        .foregroundStyle(.white.opacity(0.85))
                        .padding(.horizontal, 10).padding(.vertical, 5)
                        .background(.black.opacity(0.45), in: .capsule)
                }
                Spacer()
                Button(action: close) {
                    Image(systemName: "xmark")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(.white)
                        .frame(width: 32, height: 32)
                        .background(.white.opacity(0.16), in: .circle)
                }
                .buttonStyle(.plain)
            }
            .padding(16)
        }
    }
}

@MainActor private let pictures = NSCache<NSString, NativeImage>()

struct Picture: View {
    @Environment(Orb.self) private var orb
    let ref: String, tab: String, px: Int
    @State private var image: NativeImage? = nil
    var body: some View {
        Group {
            if let image { Image(native: image).resizable().scaledToFit().clipShape(.rect(cornerRadius: 6)) } else { RoundedRectangle(cornerRadius: 6).fill(Ink.raised).frame(width: 96) }
        }
        .task(id: ref + "\(px)") {
            let key = "\(ref):\(px)" as NSString
            if let cached = pictures.object(forKey: key) { image = cached; return }
            if px > 384, let thumb = pictures.object(forKey: "\(ref):384" as NSString) {
                image = thumb
            }
            struct Data64: Decodable { @D var data = "" }
            guard let r = try? await orb.ask("image", ["tab": tab, "ref": ref, "px": px], as: Data64.self), let bytes = Data(base64Encoded: r.data), let decoded = NativeImage(data: bytes) else { return }
            pictures.setObject(decoded, forKey: key)
            image = decoded
        }
    }
}

/// Another Orb is driving this device. Blue fills space here and nowhere else.
private struct PatternBlue: View {
    let stop: () -> Void
    let dismiss: () -> Void
    var body: some View {
        HStack(spacing: 10) {
            VStack(alignment: .leading, spacing: 8) {
                Stretch(text: "PATTERN BLUE", height: 26, color: Ink.paper)
                Text("A peer is prompting \(device)").font(.mono(Size.body, .medium)).foregroundStyle(Ink.paper)
            }
            Spacer()
            Button("stop", action: stop).buttonStyle(.plain).font(.mono(Size.body, .semibold)).foregroundStyle(Ink.blue)
                .padding(.horizontal, 14).padding(.vertical, 6).background(Ink.paper, in: .capsule)
            Button(action: dismiss) {
                Text("×").font(.mono(18, .semibold)).foregroundStyle(Ink.paper)
                    .frame(width: 28, height: 28).contentShape(.rect)
            }
            .buttonStyle(.plain).help("Dismiss")
        }
        .padding(.horizontal, 24).padding(.vertical, 14).background(Ink.blue)
    }
}

/// What a conversation is and where it runs, in the inspector: its name, machine and folder, its
/// model and reasoning, how full its context is, what its plan has left and what it cost.
private struct Details: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.go) private var go
    let t: Tab
    @State private var name = ""

    var body: some View {
        Form {
            Section("Conversation") {
                TextField("Name", text: $name).onSubmit { orb.send("rename", ["tab": t.id, "name": name]) }
                LabeledContent("Machine", value: t.remote ? t.where : device)
                LabeledContent("Folder") { Text(t.cwd.replacingOccurrences(of: NSHomeDirectory(), with: "~")).textSelection(.enabled) }
            }
            Section("Model") {
                Picker("Model", selection: Binding { t.model } set: { orb.send("model", ["tab": t.id, "name": $0]) }) {
                    ForEach(t.catalog, id: \.provider) { p in Section(p.provider) { ForEach(p.models, id: \.self) { Text($0.dropFirst(p.provider.count + 1)).tag($0) } } }
                }
                if !t.levels.isEmpty {
                    Picker("Reasoning", selection: Binding { t.thinking } set: { orb.send("thinking", ["tab": t.id, "name": $0]) }) {
                        ForEach(t.levels, id: \.self) { Text($0).tag($0) }
                    }
                }
            }
            Section("Usage") {
                Gauge(value: min(t.context, 1)) { Text("Context") } currentValueLabel: { Text("\(Int(t.context * 100))%") }
                    .tint(t.context > 0.8 ? Ink.rupture : Ink.fg)
                if t.cost > 0 { LabeledContent("Cost", value: String(format: "$%.2f", t.cost)) }
                if let u = t.usage { ForEach(u.windows, id: \.self) { Quota(w: $0) } }
            }
            Section {
                ForEach([("Copy Last Answer", "/copy"), ("Compact Context", "/compact"), ("New Session Here", "/new")], id: \.1) { label, command in
                    Button(label) { Task { (try? await orb.ask("send", ["tab": t.id, "text": command], as: Outcome.self)).map(go) } }
                }
            }
        }
        .formStyle(.grouped)
        .onChange(of: t.title, initial: true) { name = t.title }
    }
}

/// A lightweight inter-agent message (Mitosis peer or local subagent) on a quiet recessed surface.
private struct PeerExchangeView: View {
    let ex: Exchange
    @State private var open = false

    private var accent: Color {
        if ex.failed { return Ink.rupture }
        if ex.scope == "peer" { return Ink.blue }
        return Ink.meta
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text(ex.dir == "in" ? "←" : "→").font(.caption.weight(.bold)).foregroundStyle(accent)
                Text(ex.who).font(.caption.weight(.semibold)).foregroundStyle(Ink.fg).lineLimit(1)
                Spacer(minLength: 6)
                if !ex.status.isEmpty {
                    Text(ex.status).font(.caption2).foregroundStyle(ex.failed ? Ink.rupture : Ink.meta)
                }
            }
            if !ex.text.isEmpty {
                Text(ex.text).font(.body).foregroundStyle(Ink.fg).textSelection(.enabled)
            }
            if ex.scope == "subagent", !ex.reply.isEmpty || !ex.steps.isEmpty {
                let preview = open ? "hide reply" : (ex.reply.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.first { !$0.isEmpty } ?? "view details")
                Button { open.toggle() } label: {
                    HStack(spacing: 6) {
                        Text("←").foregroundStyle(Ink.meta)
                        Text(preview).foregroundStyle(Ink.meta).lineLimit(1)
                    }.font(.caption)
                }.buttonStyle(.plain)
                if open {
                    VStack(alignment: .leading, spacing: 4) {
                        if !ex.steps.isEmpty {
                            Text(ex.steps).font(.caption2.monospaced()).foregroundStyle(Ink.meta).textSelection(.enabled)
                        }
                        if !ex.reply.isEmpty {
                            Text(ex.reply).font(.caption).foregroundStyle(Ink.fg).textSelection(.enabled)
                        }
                    }
                    .padding(8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Ink.fg.opacity(0.04), in: .rect(cornerRadius: 4))
                }
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Ink.fg.opacity(0.045), in: .rect(cornerRadius: 4))
    }
}
