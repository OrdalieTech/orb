import OrbKit
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// The composer: a floating box one fill step up, no shadow, radius 6. The message in the human
/// voice, then a foot: attach, the device and folder chip (or `⇥ next stop` on New), then the model
/// with its level bars, the context mini dial with its percent, the plan mini orbits with the
/// 5-hour percent (both open Usage), and the square send button, which stops the run. Keeps every
/// feature of the old prompt: cited files and attachments (Photos, Files, pasted images), the slash
/// command palette, `@` completion, history recall, queue and steer while a run goes, and the drag
/// to grow the editor.
struct PromptBox: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let tab: Tab?
    var placeholder: String = "Message, or / for commands"
    var targetOverride: (machine: String, cwd: String)? = nil
    var compact: Bool = false
    /// The message, and whether it steers the run under way (else it waits for its end).
    let onSend: (String, _ steer: Bool) -> Void
    /// ⇥ with nothing to complete moves the route's current stop.
    var nextStop: (() -> Void)? = nil
    /// Kept for callers; the composer always floats on its own.
    var joined: Bool = false

    @State private var cursor = 0
    @State private var pendingCursor: Int? = nil
    @State private var found: [Completion] = []
    @State private var picked = 0
    @State private var extraHeight: CGFloat = 0
    @State private var dragStart: CGFloat? = nil
    @State private var recalled: Int? = nil
    @State private var showPhotoPicker = false
    @State private var photoItems: [PhotosPickerItem] = []
    @State private var showFileImporter = false
    @State private var uploading = false
    @State private var attachError = ""

    private var draftKey: String { tab?.id ?? "" }

    private var isActivePrompt: Bool {
        (nav.tab ?? "") == draftKey && nav.route == nil && !nav.overview
    }

    /// Phones and phone-narrow panes: the foot drops the device chip and tightens its chips.
    private var phone: Bool { duo.mode.isCompact || duo.isNarrowStage }

    private var editorBounds: (minHeight: CGFloat, maxHeight: CGFloat, maxExtra: CGFloat) {
        let baseMin: CGFloat = compact ? 30 : 34
        // Keep maxHeight stable across keyboard up/down so long drafts never resize upward while
        // the keyboard glides down.
        let naturalMax: CGFloat = {
            if duo.mode.isTabletop { return 84 }
            if compact { return 96 }
            return duo.mode.showsSidebar ? 160 : 124
        }()
        let maxExtra: CGFloat = (compact || duo.mode.isTabletop) ? 72 : 160
        let clampedExtra = min(extraHeight, maxExtra)
        let effectiveMax = max(baseMin, naturalMax + clampedExtra)
        let effectiveMin = min(effectiveMax, baseMin + clampedExtra)
        return (effectiveMin, effectiveMax, maxExtra)
    }

    private var draft: Binding<String> {
        Binding {
            nav.drafts[draftKey, default: ""]
        } set: {
            nav.drafts[draftKey] = $0
        }
    }

    private var activeTarget: (machine: String, cwd: String) {
        if let tab { return (tab.peer.isEmpty ? orb.state.here : tab.peer, tab.cwd) }
        if let ov = targetOverride { return ov }
        if let t = nav.target { return t }
        return (orb.state.here, "")
    }

    private var commands: [Command] {
        let text = draft.wrappedValue
        guard text.hasPrefix("/"), !text.contains(where: \.isWhitespace) else { return [] }
        let q = text.dropFirst().lowercased()
        let all = orb.state.commands + (tab?.commands ?? [])
        return all.filter { $0.name.lowercased().hasPrefix(q) } + all.filter { !$0.name.lowercased().hasPrefix(q) && $0.name.lowercased().contains(q) }
    }

    private var atToken: String? {
        guard tab != nil else { return nil }
        let ns = draft.wrappedValue as NSString
        let limit = min(max(cursor, 0), ns.length)
        guard limit > 0 else { return nil }
        var start = limit
        let ws = CharacterSet.whitespacesAndNewlines
        while start > 0 {
            let codeUnit = ns.character(at: start - 1)
            if let scalar = UnicodeScalar(codeUnit), ws.contains(scalar) { break }
            start -= 1
        }
        guard start < limit, ns.character(at: start) == 0x40 else { return nil } // '@'
        return ns.substring(with: NSRange(location: start, length: limit - start))
    }

    private var choices: [(label: String, hint: String, pick: () -> Void)] {
        let cmds = commands
        if !cmds.isEmpty {
            return cmds.map { c in
                ("/" + c.name, c.hint, {
                    if c.now {
                        draft.wrappedValue = ""
                        pendingCursor = 0
                        onSend("/" + c.name, false)
                    } else {
                        let next = "/" + c.name + " "
                        draft.wrappedValue = next
                        pendingCursor = (next as NSString).length
                    }
                })
            }
        }
        guard let at = atToken else { return [] }
        return found.map { f in
            (f.text.hasPrefix("/skill:") ? "◆ " + f.label : f.label, f.detail, {
                let text = draft.wrappedValue as NSString
                let clampedCursor = min(max(cursor, 0), text.length)
                let end = text.rangeOfCharacter(from: .whitespacesAndNewlines, range: NSRange(location: clampedCursor, length: max(0, text.length - clampedCursor))).location
                let gap = f.text.hasSuffix("/") || f.text.hasSuffix("/\"") ? "" : " "
                let start = max(0, clampedCursor - (at as NSString).length)
                let inserted = f.text + gap
                let prefix = text.substring(to: start)
                let suffix = end == NSNotFound ? "" : text.substring(from: end)
                draft.wrappedValue = prefix + inserted + suffix
                pendingCursor = (prefix as NSString).length + (inserted as NSString).length
            })
        }
    }

    var body: some View {
        let choices = choices
        let busy = tab?.busy == true
        let cites = nav.cites[draftKey, default: []]
        let trimmed = draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let hasInput = !trimmed.isEmpty || !cites.isEmpty
        let bounds = editorBounds

        VStack(alignment: .leading, spacing: 0) {
            // Drag the top edge to grow the editor (no drawn handle: the edge is the control).
            Color.clear
                .frame(height: 8)
                .contentShape(Rectangle())
                .accessibilityLabel("Resize message input")
                .accessibilityAction(named: extraHeight > 0 ? "Collapse input" : "Expand input") {
                    extraHeight = extraHeight > 0 ? 0 : bounds.maxExtra * 0.6
                }
                .gesture(
                    DragGesture(minimumDistance: 4, coordinateSpace: .global)
                        .onChanged { val in
                            if dragStart == nil { dragStart = extraHeight }
                            let raw = (dragStart ?? 0) - val.translation.height
                            let clamped = min(max(raw, 0), bounds.maxExtra)
                            if (clamped == 0 && extraHeight > 0) || (clamped == bounds.maxExtra && extraHeight < bounds.maxExtra) {
                                selectionHaptic()
                            }
                            extraHeight = clamped
                        }
                        .onEnded { _ in dragStart = nil }
                )

            // Attached and cited files
            if !cites.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Metric.gap) {
                        ForEach(cites, id: \.self) { cite in
                            Button {
                                nav.cites[draftKey]?.removeAll { $0 == cite }
                            } label: {
                                HStack(spacing: 6) {
                                    Text("@ \(base(cite))").font(.mono(12.5)).foregroundStyle(Ink.mute)
                                    CloseIcon(color: Ink.meta, size: 9)
                                }
                                .padding(.horizontal, 8)
                                .frame(minHeight: 26)
                                .background(Ink.sunk, in: RoundedRectangle(cornerRadius: Metric.row))
                            }
                            .buttonStyle(.press)
                        }
                    }
                    .padding(.bottom, 6)
                }
            }

            if !attachError.isEmpty {
                Text(attachError)
                    .font(.sans(12.5))
                    .foregroundStyle(Ink.failInk)
                    .padding(.bottom, 6)
            }

            // Slash command and @ completion palette
            if !choices.isEmpty {
                ScrollViewReader { scroll in
                    ScrollView {
                        VStack(spacing: 1) {
                            ForEach(choices.indices, id: \.self) { i in
                                Button { choices[i].pick() } label: {
                                    HStack(spacing: 10) {
                                        Text(choices[i].label).font(.mono(duo.stepSize, .semibold)).foregroundStyle(Ink.fg).lineLimit(1)
                                        Text(choices[i].hint).font(.sans(13)).foregroundStyle(Ink.meta).lineLimit(1)
                                        Spacer(minLength: 0)
                                    }
                                    .padding(.horizontal, 10).padding(.vertical, 7)
                                    .background(i == picked ? Ink.sunk : .clear, in: RoundedRectangle(cornerRadius: Metric.row))
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .id(i)
                            }
                        }
                    }
                    .frame(maxHeight: duo.keyboardVisible ? 120 : 180)
                    .onChange(of: picked) { scroll.scrollTo(picked) }
                }
                .padding(.leading, -6)
                .padding(.bottom, 6)
            }

            Editor(
                text: draft,
                cursor: $cursor,
                pendingCursor: $pendingCursor,
                fontSize: duo.bodySize,
                minHeight: bounds.minHeight,
                maxHeight: bounds.maxHeight,
                focus: (isActivePrompt && nav.focusTargetKey == draftKey) ? nav.focusGen : 0,
                onConsumedFocus: {
                    if nav.focusTargetKey == draftKey { nav.focusTargetKey = nil }
                },
                onPasteImages: { images in
                    Task { await handlePastedImages(images) }
                }
            ) { key in
                switch key {
                case .up where !choices.isEmpty: picked = max(0, picked - 1)
                case .down where !choices.isEmpty: picked = min(choices.count - 1, picked + 1)
                case .up, .down:
                    let sent = tab.map { orb.feed($0.id).rows.filter { $0.kind == "you" && $0.via.isEmpty }.map(\.text) } ?? []
                    guard draft.wrappedValue.isEmpty || recalled.map({ sent.indices.contains($0) && sent[$0] == draft.wrappedValue }) == true else { return false }
                    let next = (recalled ?? sent.count) + (key == .up ? -1 : 1)
                    guard next >= 0 else { return true }
                    recalled = next < sent.count ? next : nil
                    let recalledText = recalled.map { sent[$0] } ?? ""
                    draft.wrappedValue = recalledText
                    pendingCursor = (recalledText as NSString).length
                case .enter where commands.indices.contains(picked) && draft.wrappedValue == "/" + commands[picked].name:
                    submit()
                case .tab where !choices.isEmpty, .enter where !choices.isEmpty:
                    choices[min(picked, choices.count - 1)].pick()
                case .tab where nextStop != nil:
                    nextStop?()
                case .enter:
                    submit()
                case .queue:
                    submit(steer: false)
                case .escape where !choices.isEmpty:
                    found = []
                    if draft.wrappedValue.hasPrefix("/") { draft.wrappedValue = "" }
                case .escape where busy:
                    if let tab { orb.send("abort", ["tab": tab.id]) }
                default: return false
                }
                return true
            }
            .frame(minHeight: bounds.minHeight, maxHeight: bounds.maxHeight, alignment: .top)
            .fixedSize(horizontal: false, vertical: true)
            .clipped()
            .overlay(alignment: .topLeading) {
                if draft.wrappedValue.isEmpty {
                    Text(busy ? "Steer, or queue a message" : placeholder)
                        .font(.sans(duo.bodySize))
                        .foregroundStyle(Ink.faint)
                        .lineLimit(1)
                        .padding(.top, 6)
                        .allowsHitTesting(false)
                }
            }

            foot(busy: busy, hasInput: hasInput)
                .padding(.top, 6)
                .padding(.leading, -6)
        }
        .padding(.leading, 16)
        .padding(.trailing, 12)
        .padding(.bottom, 10)
        .floating(Metric.composer)
        .onChange(of: choices.count) { picked = 0 }
        .task(id: atToken) {
            guard let at = atToken, let tab else { found = []; return }
            do {
                try await Task.sleep(for: .milliseconds(120))
                try Task.checkCancellation()
            } catch {
                return
            }
            let results = (try? await orb.ask("complete", ["tab": tab.id, "text": String(at.dropFirst())], as: [Completion].self)) ?? []
            guard !Task.isCancelled, atToken == at else { return }
            found = results
        }
        .photosPicker(isPresented: $showPhotoPicker, selection: $photoItems, maxSelectionCount: 4, matching: .images)
        .onChange(of: photoItems) { _, items in
            guard !items.isEmpty else { return }
            let pickedItems = items
            photoItems = []
            Task { await handlePickedPhotos(pickedItems) }
        }
        .fileImporter(isPresented: $showFileImporter, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result {
                Task { await handlePickedFiles(urls) }
            }
        }
    }

    // MARK: Foot

    private func foot(busy: Bool, hasInput: Bool) -> some View {
        let peer = activeTarget.machine
        let meter = orb.meter(orb.usageTab(tab?.id ?? nav.tab, on: peer))
        let orbits = Orbit.windows(meter?.plan)
        // A draft typed during a run: its keys (stop, queue, steer) take the instruments' room on a phone.
        let steering = busy && hasInput
        return HStack(spacing: 2) {
            attachControl
            if let tab, !phone {
                deviceChip(tab)
            } else if nextStop != nil && !phone {
                KeyHint(glyph: "⇥", label: "next stop")
                    .padding(.leading, 4)
            }
            Spacer(minLength: 4)
            if let t = tab, !t.modelName.isEmpty {
                modelChip(t)
            }
            if let t = tab, !(phone && steering) {
                chip(label: t.context > 0 ? percent(t.context) : "", accessibility: "Context, open usage") {
                    ContextDial(value: t.context > 0 ? t.context : nil, size: 15)
                }
            }
            if phone && steering {
            } else if let inner = orbits.first {
                chip(label: percent(inner.used), accessibility: "Plan limits, open usage") {
                    PlanOrbits(orbits: orbits, width: 26, height: 14)
                }
            } else if let meter, meter.spent > 0 {
                chip(label: dollars(meter.spent), accessibility: "\(dollars(meter.spent)) on \(meter.provider) this week, on \(orb.spentWhere(peer)), open usage") { EmptyView() }
            }
            if steering, let tab {
                Button { stop(tab) } label: {
                    StopIcon(color: Ink.meta, size: 12)
                        .frame(width: 34, height: 34)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Stop")
                Button { submit(steer: false) } label: {
                    Text("queue")
                        .font(.sans(13))
                        .foregroundStyle(Ink.meta)
                        .fixedSize()
                        .padding(.horizontal, 8)
                        .frame(height: 34)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .keyboardShortcut(.return, modifiers: .command)
                .accessibilityLabel("Queue for when the run ends")
            }
            sendButton(busy: busy, hasInput: hasInput)
                .padding(.leading, 6)
        }
    }

    private func deviceChip(_ t: Tab) -> some View {
        let entry = orb.entry(tab: t.id)
        let whereName = entry?.where.isEmpty == false ? entry!.where : (t.remote ? t.where : device)
        let folder = entry?.folder.isEmpty == false ? entry!.folder : base(t.cwd)
        return Button {
            nav.openRoute(.files(peer: t.peer.isEmpty ? orb.state.here : t.peer, path: t.cwd))
        } label: {
            HStack(spacing: 8) {
                Diamond(color: Ink.hue(entry?.hue ?? orb.hueIndex(t.peer)), size: 8)
                Text(dotted(whereName, folder))
                    .font(.sans(13))
                    .foregroundStyle(Ink.mute)
                    .lineLimit(1)
            }
            .padding(.horizontal, 9)
            .frame(height: 30)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .accessibilityLabel("Files in \(dotted(whereName, folder))")
    }

    private func modelChip(_ t: Tab) -> some View {
        Button {
            if !t.models.isEmpty { nav.openModel(t, from: .composer) } else { nav.openSetting(.providers(peer: activeTarget.machine)) }
        } label: {
            HStack(spacing: 8) {
                Text(t.modelName)
                    .font(.sans(13))
                    .foregroundStyle(Ink.mute)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if !t.levels.isEmpty {
                    LevelBars(levels: t.levels, current: t.thinking)
                }
            }
            .padding(.horizontal, 9)
            .frame(height: 30)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .modelPopover(.composer)
        .accessibilityLabel("Model, \(t.modelName), \(t.thinking)")
    }

    private func chip<Mark: View>(label: String, accessibility: String, @ViewBuilder mark: () -> Mark) -> some View {
        Button { nav.showUsage() } label: {
            HStack(spacing: 7) {
                mark()
                if !label.isEmpty {
                    Text(label).font(.mono(12.5)).foregroundStyle(Ink.meta)
                }
            }
            .padding(.horizontal, phone ? 6 : 9)
            .frame(height: 30)
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        .accessibilityLabel(accessibility)
    }

    private func stop(_ tab: Tab) {
        haptic(.light)
        orb.send("abort", ["tab": tab.id])
    }

    @ViewBuilder private func sendButton(busy: Bool, hasInput: Bool) -> some View {
        if busy && !hasInput, let tab {
            Button { stop(tab) } label: {
                StopIcon(color: Ink.panel, size: 12)
                    .frame(width: 34, height: 34)
                    .background(Ink.fg, in: RoundedRectangle(cornerRadius: Metric.row))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .accessibilityLabel("Stop")
        } else {
            Button { submit() } label: {
                ArrowIcon(dir: .up, color: Ink.panel, size: 14)
                    .frame(width: 34, height: 34)
                    .background(Ink.fg, in: RoundedRectangle(cornerRadius: Metric.row))
                    .opacity(hasInput ? 1 : 0.3)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .disabled(!hasInput)
            .accessibilityLabel(busy ? "Steer" : "Send")
        }
    }

    private var attachControl: some View {
        Menu {
            if UIPasteboard.general.hasImages {
                Button {
                    let images = UIPasteboard.general.images ?? []
                    if !images.isEmpty {
                        Task { await handlePastedImages(images) }
                    }
                } label: { Label("Paste image", systemImage: "doc.on.clipboard") }
            }
            Button { showPhotoPicker = true } label: { Label("Photo library", systemImage: "photo") }
            Button { showFileImporter = true } label: { Label("Choose file", systemImage: "doc") }
        } label: {
            Group {
                if uploading {
                    Text("…").font(.mono(12)).foregroundStyle(Ink.faint)
                } else {
                    PlusIcon(color: Ink.meta, size: 15)
                }
            }
            .frame(width: 30, height: 30)
            .contentShape(Rectangle())
        }
        .accessibilityLabel("Attach")
    }

    private func take() -> String? {
        let body = draft.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let cites = nav.cites[draftKey, default: []]
        guard !body.isEmpty || !cites.isEmpty else { return nil }
        let citePrefix = cites.map { $0.contains(" ") ? "@\"\($0)\"" : "@\($0)" }
        let combined = (citePrefix + (body.isEmpty ? [] : [body])).joined(separator: " ")
        draft.wrappedValue = ""
        nav.cites[draftKey] = []
        recalled = nil
        attachError = ""
        return combined
    }

    private func submit(steer: Bool = true) {
        guard let text = take() else { return }
        haptic(.light)
        onSend(text, steer && tab?.busy == true)
    }

    private func handlePastedImages(_ images: [UIImage]) async {
        guard !images.isEmpty else { return }
        uploading = true
        attachError = ""
        defer { uploading = false }
        let targetPeer = activeTarget.machine
        let ts = Int(Date.now.timeIntervalSince1970)
        for (idx, img) in images.prefix(4).enumerated() {
            let encoded: (data: Data, ext: String)? = await Task.detached(priority: .userInitiated) {
                if let jpg = img.jpegData(compressionQuality: 0.88) {
                    return (jpg, "jpg")
                }
                if let png = img.pngData() {
                    return (png, "png")
                }
                return nil
            }.value
            guard let encoded else { continue }
            let name = "paste-\(ts)-\(idx).\(encoded.ext)"
            do {
                let path = try await orb.attach(machine: targetPeer, name: name, data: encoded.data)
                nav.cites[draftKey, default: []].append(path)
                selectionHaptic()
            } catch {
                attachError = error.localizedDescription
            }
        }
    }

    private func handlePickedPhotos(_ items: [PhotosPickerItem]) async {
        uploading = true
        attachError = ""
        defer { uploading = false }
        let targetPeer = activeTarget.machine
        for (idx, item) in items.enumerated() {
            guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
            let name = "photo-\(Int(Date.now.timeIntervalSince1970))-\(idx).jpg"
            do {
                let path = try await orb.attach(machine: targetPeer, name: name, data: data)
                nav.cites[draftKey, default: []].append(path)
            } catch {
                attachError = error.localizedDescription
            }
        }
    }

    private func handlePickedFiles(_ urls: [URL]) async {
        uploading = true
        attachError = ""
        defer { uploading = false }
        let targetPeer = activeTarget.machine
        for url in urls {
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            guard let data = try? Data(contentsOf: url) else { continue }
            do {
                let path = try await orb.attach(machine: targetPeer, name: url.lastPathComponent, data: data)
                nav.cites[draftKey, default: []].append(path)
            } catch {
                attachError = error.localizedDescription
            }
        }
    }
}

/// The one full-colour moment: a question (or an approval, or a pairing check) takes the whole
/// screen in vermilion. White kanji title card, the device and conversation, the question in Orb Sans
/// 26, its detail in Term Curly, the choices as rows with square number keys (the suggested one
/// white with red text), and `1–n answer`, `tab type a reply`, `esc later`. It enters as a wipe
/// from the top in 260 ms on the drawer curve, content fading in over the last 120 ms; choosing
/// flashes the row inverted for 100 ms, then the page wipes away downward in 200 ms ease-in.
/// `later` leaves the same way without the flash. Reduced motion cuts straight to the end state.
/// On iPhone Duo it splits at the tabletop hinge and keeps to the trailing page in book posture.
struct Interrupt: View {
    let ask: Ask
    var source: String = ""
    var hue: Int = 0
    var later: (() -> Void)? = nil
    let answer: (_ value: String?, _ ticked: [String]) -> Void
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.horizontalSizeClass) private var hClass
    @Environment(\.duo) private var duo
    @State private var text = ""
    @State private var ticked: Set<String> = []
    @State private var typing = false
    @State private var flashed: Int? = nil
    @State private var enter: CGFloat = 0
    @State private var exit: CGFloat = 0
    @State private var shown: Double = 0
    @State private var leaving = false
    @FocusState private var replyFocused: Bool

    private var card: (kanji: String, word: String) {
        switch ask.owner {
        case "permissions": return ("承認", "Approval")
        case "mitosis": return ("接続", "Pairing")
        default: return ("質問", "Question")
        }
    }

    private var suggests: Bool { !ask.multi && ask.owner != "permissions" && ask.owner != "mitosis" }

    var body: some View {
        let all = (ask.title + "\n" + ask.message).trimmingCharacters(in: .whitespacesAndNewlines)
        let headline = String(all.prefix { $0 != "\n" })
        let detail = String(all.drop { $0 != "\n" }).trimmingCharacters(in: .whitespacesAndNewlines)
        let phone = hClass == .compact || duo.isNarrowStage

        // The vermilion fills the screen; the content keeps to the safe area, clear of status rails
        // and camera cutouts.
        ZStack(alignment: .top) {
            Ink.rupture.ignoresSafeArea(.container)
            Group {
                if case .tabletopSplit(let top, let gap) = duo.mode {
                    // Tabletop: what is asked reads above the hinge, the choices and keys sit below it.
                    VStack(spacing: 0) {
                        ScrollView {
                            asked(headline: headline, detail: detail, phone: phone)
                                .frame(maxWidth: 620, alignment: .leading)
                                .padding(.horizontal, phone ? 20 : 28)
                                .padding(.top, phone ? 36 : 40)
                                .padding(.bottom, 24)
                                .frame(maxWidth: .infinity)
                        }
                        .scrollBounceBehavior(.basedOnSize)
                        .frame(height: max(120, top))
                        Color.clear.frame(height: gap)
                        // The choices rest on the keys, under the thumbs.
                        ScrollView {
                            answers
                                .frame(maxWidth: 620, alignment: .leading)
                                .padding(.horizontal, phone ? 20 : 28)
                                .padding(.top, 16)
                                .padding(.bottom, 12)
                                .frame(maxWidth: .infinity)
                        }
                        .defaultScrollAnchor(.bottom)
                        .scrollBounceBehavior(.basedOnSize)
                        keys(phone: phone)
                            .padding(.horizontal, phone ? 16 : 28)
                            .padding(.bottom, phone ? 10 : 22)
                    }
                } else {
                    VStack(spacing: 0) {
                        ScrollView {
                            VStack(alignment: .leading, spacing: 22) {
                                asked(headline: headline, detail: detail, phone: phone)
                                answers
                            }
                            .frame(maxWidth: 620, alignment: .leading)
                            .padding(.horizontal, phone ? 20 : 28)
                            .padding(.top, phone ? 36 : 64)
                            .padding(.bottom, 24)
                            .frame(maxWidth: .infinity)
                        }
                        .scrollBounceBehavior(.basedOnSize)

                        keys(phone: phone)
                            .padding(.horizontal, phone ? 16 : 28)
                            .padding(.bottom, phone ? 10 : 22)
                    }
                }
            }
            .opacity(shown)
        }
        // Book: the takeover covers the conversation's page, so nothing sits in the crease and the
        // list stays in reach on the leading page.
        .padding(.leading, bookLeading)
        .mask {
            GeometryReader { g in
                Rectangle()
                    .frame(height: g.size.height * max(enter - exit, 0))
                    .offset(y: g.size.height * exit)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            }
            .ignoresSafeArea(.container)
        }
        .allowsHitTesting(!leaving)
        .onAppear {
            if still {
                enter = 1
                shown = 1
            } else {
                withAnimation(Motion.drawer(0.26)) { enter = 1 }
                withAnimation(Motion.out(0.12).delay(0.14)) { shown = 1 }
            }
        }
        .onChange(of: typing) { _, on in replyFocused = on }
    }

    private var bookLeading: CGFloat {
        if case .bookSplit(let leading, let gap) = duo.mode { return leading + gap }
        return 0
    }

    /// The title card, the device and conversation, the question and its detail.
    private func asked(headline: String, detail: String, phone: Bool) -> some View {
        VStack(alignment: .leading, spacing: 22) {
            TitleCard(
                kanji: card.kanji,
                word: card.word,
                size: phone ? 60 : 76,
                wordSize: 17,
                wordColor: .white.opacity(0.9),
                wordWeight: .regular,
                kanjiColor: .white
            )
            // Clear a camera cutout in the top-leading corner, as the headers do.
            .padding(.leading, max(0, duo.topLeadingOcclusionInset + 8 - (phone ? 20 : 28)))
            if !source.isEmpty {
                HStack(spacing: 9) {
                    Diamond(color: .white, size: 8)
                    Text(source).font(.sans(14)).foregroundStyle(.white.opacity(0.88)).lineLimit(1)
                }
            }
            Text(headline)
                .font(.sans(phone ? 22 : 26, .semibold))
                .foregroundStyle(.white)
                .lineSpacing(4)
                .fixedSize(horizontal: false, vertical: true)
            if !detail.isEmpty {
                Text(detail)
                    .font(.mono(13.5))
                    .foregroundStyle(.white)
                    .lineSpacing(5)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 12)
                    .background(Color.black.opacity(0.18), in: RoundedRectangle(cornerRadius: Metric.row))
                    .textSelection(.enabled)
            }
        }
    }

    /// The choices, the confirm row of a multiple choice, and the typed reply.
    private var answers: some View {
        VStack(spacing: 4) {
            ForEach(ask.choices.indices, id: \.self) { i in
                choiceRow(i)
            }
            if ask.multi {
                Button {
                    haptic(.medium)
                    let value: String? = text.isEmpty ? nil : text
                    let picks = Array(ticked)
                    leave(flash: nil) { answer(value, picks) }
                } label: {
                    Text("Confirm \(ticked.count)")
                        .font(.sans(16, .semibold))
                        .foregroundStyle(Ink.rupture)
                        .frame(maxWidth: .infinity, minHeight: 52)
                        .background(.white, in: RoundedRectangle(cornerRadius: Metric.bubble))
                }
                .buttonStyle(.press)
            }
            if ask.free && (typing || ask.choices.isEmpty) {
                TextField("", text: $text, prompt: Text("Type a reply").foregroundStyle(.white.opacity(0.7)))
                    .textFieldStyle(.plain)
                    .font(.sans(16))
                    .foregroundStyle(.white)
                    .tint(.white)
                    .submitLabel(.send)
                    .focused($replyFocused)
                    .padding(.horizontal, 14)
                    .frame(minHeight: 52)
                    .background(Color.black.opacity(0.18), in: RoundedRectangle(cornerRadius: Metric.bubble))
                    .onSubmit {
                        guard !text.isEmpty else { return }
                        haptic(.medium)
                        let value = text
                        let picks = Array(ticked)
                        leave(flash: nil) { answer(value, picks) }
                    }
            }
        }
    }

    private func keys(phone: Bool) -> some View {
        HStack(spacing: 18) {
            Spacer(minLength: 0)
            if !ask.choices.isEmpty && !ask.multi && !phone {
                HStack(spacing: 7) {
                    whiteKey("1")
                    if ask.choices.count > 1 {
                        Text("–").font(.mono(12)).foregroundStyle(.white.opacity(0.85))
                        whiteKey("\(min(ask.choices.count, 9))")
                    }
                    Text("answer").font(.sans(12.5)).foregroundStyle(.white.opacity(0.85))
                }
            }
            if ask.free && !ask.choices.isEmpty {
                Button {
                    typing.toggle()
                } label: {
                    HStack(spacing: 7) {
                        whiteKey("tab")
                        Text("type a reply").font(.sans(12.5)).foregroundStyle(.white.opacity(0.85))
                    }
                    .frame(minHeight: 40)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .keyboardShortcut(.tab, modifiers: [])
            }
            Button {
                haptic(.light)
                leave(flash: nil) {
                    if let later { later() } else { answer(nil, []) }
                }
            } label: {
                HStack(spacing: 7) {
                    whiteKey("esc")
                    Text(later == nil ? "dismiss" : "later").font(.sans(12.5)).foregroundStyle(.white.opacity(0.85))
                }
                .frame(minHeight: 40)
                .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            .keyboardShortcut(.cancelAction)
        }
    }

    private func whiteKey(_ glyph: String) -> some View {
        KeyCap(glyph: glyph, fill: Color.black.opacity(0.2), ink: .white)
    }

    @ViewBuilder private func choiceRow(_ i: Int) -> some View {
        let label = ask.choices[i]
        let suggested = i == 0 && suggests
        let isPicked = ticked.contains(label)
        let flash = flashed == i
        let light = suggested != flash
        let row = Button {
            haptic(.light)
            if ask.multi {
                if isPicked { ticked.remove(label) } else { ticked.insert(label) }
            } else {
                leave(flash: i) { answer(label, []) }
            }
        } label: {
            HStack(spacing: 14) {
                if ask.multi {
                    Rectangle()
                        .fill(isPicked ? Color.white : Color.black.opacity(0.2))
                        .frame(width: 16, height: 16)
                } else {
                    KeyCap(
                        glyph: "\(i + 1)",
                        fill: light ? Ink.rupture : Color.black.opacity(0.2),
                        ink: .white
                    )
                }
                Text(label)
                    .font(.sans(16, suggested || isPicked ? .semibold : .regular))
                    .foregroundStyle(light ? Ink.rupture : .white)
                    .lineLimit(2)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 14)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(light ? Color.white : Color.white.opacity(flash ? 0.0 : 0.13), in: RoundedRectangle(cornerRadius: Metric.bubble))
            .background(flash ? Color.black.opacity(0.35) : .clear, in: RoundedRectangle(cornerRadius: Metric.bubble))
            .contentShape(Rectangle())
        }
        .buttonStyle(.press)
        if i < 9 && !typing && !ask.multi {
            row.keyboardShortcut(KeyEquivalent(Character("\(i + 1)")), modifiers: [])
        } else {
            row
        }
    }

    /// Flashes the chosen row, wipes the page away downward, then acts.
    private func leave(flash index: Int?, then act: @escaping () -> Void) {
        guard !leaving else { return }
        leaving = true
        replyFocused = false
        if still {
            act()
            return
        }
        Task { @MainActor in
            if let index {
                flashed = index
                try? await Task.sleep(for: .milliseconds(100))
            }
            withAnimation(Motion.easeIn(0.2)) { exit = 1 }
            try? await Task.sleep(for: .milliseconds(200))
            act()
        }
    }
}

/// Hardware keyboard keys handled inside the prompt editor.
enum Key { case up, down, enter, queue, tab, escape }

/// Native UITextView prompt editor hosted inside a strictly clipping viewport with conditional
/// top/bottom alpha edge fades so long drafts scroll smoothly and never bleed over adjacent chrome.
struct Editor: UIViewRepresentable {
    @Binding var text: String
    @Binding var cursor: Int
    @Binding var pendingCursor: Int?
    var fontSize: CGFloat = Size.body
    var minHeight: CGFloat = 34
    var maxHeight: CGFloat = 148
    let focus: Int
    let onConsumedFocus: () -> Void
    let onPasteImages: ([UIImage]) -> Void
    let key: (Key) -> Bool

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> PromptEditorHostView {
        let host = PromptEditorHostView()
        let v = host.textView
        v.onKey = { context.coordinator.parent.key($0) }
        v.onPasteImages = { context.coordinator.parent.onPasteImages($0) }
        v.delegate = context.coordinator
        v.font = .sans(fontSize)
        v.textColor = UIColor(Ink.fg)
        v.tintColor = UIColor(Ink.amber)
        v.backgroundColor = .clear
        v.text = text
        return host
    }

    func updateUIView(_ host: PromptEditorHostView, context: Context) {
        context.coordinator.parent = self
        let v = host.textView
        if v.font?.pointSize != fontSize {
            v.font = .sans(fontSize)
            host.invalidateIntrinsicContentSize()
            host.setNeedsLayout()
        }
        if v.text != text {
            v.text = text
            let len = (text as NSString).length
            let loc = min(max(pendingCursor ?? len, 0), len)
            v.selectedRange = NSRange(location: loc, length: 0)
            if pendingCursor != nil {
                DispatchQueue.main.async { pendingCursor = nil }
            }
            host.invalidateIntrinsicContentSize()
            host.requestCaretReveal()
            host.updateEdgeMask()
        } else if let target = pendingCursor {
            let len = (v.text as NSString?)?.length ?? 0
            let loc = min(max(target, 0), len)
            v.selectedRange = NSRange(location: loc, length: 0)
            DispatchQueue.main.async { pendingCursor = nil }
            host.requestCaretReveal()
        }
        if focus > 0, context.coordinator.focused != focus {
            context.coordinator.focused = focus
            let consume = onConsumedFocus
            DispatchQueue.main.async {
                consume()
                if v.window != nil {
                    v.becomeFirstResponder()
                    host.requestCaretReveal()
                }
            }
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView host: PromptEditorHostView, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        let natural = host.naturalTextHeight(forWidth: width)
        let proposed = proposal.height.flatMap { $0.isFinite ? $0 : nil } ?? maxHeight
        let cap = max(minHeight, min(maxHeight, proposed))
        return CGSize(width: width, height: min(max(natural, minHeight), cap))
    }

    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: Editor
        var focused = 0
        init(_ parent: Editor) { self.parent = parent }

        func textViewDidChange(_ tv: UITextView) {
            let latest = tv.text ?? ""
            if parent.text != latest { parent.text = latest }
            let loc = tv.selectedRange.location
            if parent.cursor != loc { parent.cursor = loc }
            if let host = tv.superview as? PromptEditorHostView {
                host.invalidateIntrinsicContentSize()
                host.handleContentLayoutChange()
            }
        }

        func textViewDidChangeSelection(_ tv: UITextView) {
            let loc = tv.selectedRange.location
            if parent.cursor != loc { parent.cursor = loc }
        }

        func scrollViewDidScroll(_ scrollView: UIScrollView) {
            (scrollView.superview as? PromptEditorHostView)?.updateEdgeMask()
        }
    }
}

/// Strictly clipping viewport hosting `KeyTextView` and painting a state-driven top/bottom alpha
/// fade mask ONLY on edges that have scrolled-out text (zero GPU mask cost for short drafts).
final class PromptEditorHostView: UIView {
    let textView = KeyTextView()
    private let edgeMask = CAGradientLayer()
    private var lastLayoutSize: CGSize = .zero
    private var pendingCaretReveal = false

    override init(frame: CGRect) {
        super.init(frame: frame)
        clipsToBounds = true
        backgroundColor = .clear

        textView.isScrollEnabled = true
        textView.alwaysBounceVertical = false
        textView.alwaysBounceHorizontal = false
        textView.showsVerticalScrollIndicator = false
        textView.showsHorizontalScrollIndicator = false
        textView.clipsToBounds = true
        textView.contentInsetAdjustmentBehavior = .never
        textView.textContainer.lineFragmentPadding = 0
        textView.textContainer.widthTracksTextView = true
        textView.textContainerInset = UIEdgeInsets(top: 6, left: 0, bottom: 6, right: 0)
        textView.translatesAutoresizingMaskIntoConstraints = true
        textView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        textView.frame = bounds
        addSubview(textView)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) not supported") }

    func naturalTextHeight(forWidth width: CGFloat) -> CGFloat {
        let inset = textView.textContainerInset
        let textW = max(width - inset.left - inset.right, 1)
        let font = textView.font ?? .sans(Size.body)
        let oneLine = ceil(font.lineHeight + inset.top + inset.bottom)
        let str = textView.text ?? ""
        if str.isEmpty { return oneLine }
        let rect = (str as NSString).boundingRect(
            with: CGSize(width: textW, height: .greatestFiniteMagnitude),
            options: [.usesLineFragmentOrigin, .usesFontLeading],
            attributes: [.font: font],
            context: nil
        )
        let trailingLine: CGFloat = str.hasSuffix("\n") ? ceil(font.lineHeight) : 0
        return max(oneLine, ceil(rect.height) + trailingLine + inset.top + inset.bottom + 2)
    }

    func requestCaretReveal() {
        pendingCaretReveal = true
        setNeedsLayout()
    }

    func handleContentLayoutChange() {
        pendingCaretReveal = true
        DispatchQueue.main.async { [weak self] in
            self?.revealCaretIfNeeded()
            self?.updateEdgeMask()
        }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if textView.frame != bounds {
            textView.frame = bounds
        }
        let sizeChanged = abs(lastLayoutSize.width - bounds.width) > 0.5 || abs(lastLayoutSize.height - bounds.height) > 0.5
        if sizeChanged {
            lastLayoutSize = bounds.size
            pendingCaretReveal = true
        }
        if pendingCaretReveal {
            revealCaretIfNeeded()
        }
        updateEdgeMask()
    }

    private func revealCaretIfNeeded() {
        pendingCaretReveal = false
        guard textView.isFirstResponder,
              !textView.isDragging,
              !textView.isDecelerating,
              textView.markedTextRange == nil,
              let sel = textView.selectedTextRange,
              sel.isEmpty else { return }
        let caret = textView.caretRect(for: sel.end)
        guard caret.origin.x.isFinite && caret.origin.y.isFinite else { return }
        textView.scrollRectToVisible(caret.insetBy(dx: 0, dy: -10), animated: false)
    }

    func updateEdgeMask() {
        let h = bounds.height
        guard h > 12 else {
            if layer.mask != nil { layer.mask = nil }
            return
        }
        let inset = textView.adjustedContentInset
        let minY = -inset.top
        let maxY = max(minY, textView.contentSize.height - h + inset.bottom)
        let eps: CGFloat = 1.5
        let scrollable = maxY > minY + eps
        let fadeTop = scrollable && textView.contentOffset.y > minY + eps
        let fadeBottom = scrollable && textView.contentOffset.y < maxY - eps

        guard fadeTop || fadeBottom else {
            if layer.mask != nil { layer.mask = nil }
            return
        }

        let depth = min(14, h * 0.24)
        let frac = Double(depth / h)
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        edgeMask.frame = bounds
        edgeMask.startPoint = CGPoint(x: 0.5, y: 0)
        edgeMask.endPoint = CGPoint(x: 0.5, y: 1)
        edgeMask.colors = [
            fadeTop ? UIColor.clear.cgColor : UIColor.black.cgColor,
            UIColor.black.cgColor,
            UIColor.black.cgColor,
            fadeBottom ? UIColor.clear.cgColor : UIColor.black.cgColor,
        ]
        edgeMask.locations = [0, NSNumber(value: frac), NSNumber(value: 1.0 - frac), 1]
        if layer.mask !== edgeMask {
            layer.mask = edgeMask
        }
        CATransaction.commit()
    }
}

final class KeyTextView: UITextView {
    var onKey: (Key) -> Bool = { _ in false }
    var onPasteImages: ([UIImage]) -> Void = { _ in }

    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        pasteConfiguration = UIPasteConfiguration(forAccepting: UIImage.self)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) not supported") }

    override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
        if action == #selector(UIResponderStandardEditActions.paste(_:)), UIPasteboard.general.hasImages {
            return true
        }
        return super.canPerformAction(action, withSender: sender)
    }

    override func paste(_ sender: Any?) {
        if UIPasteboard.general.hasImages, let images = UIPasteboard.general.images, !images.isEmpty {
            onPasteImages(images)
            return
        }
        super.paste(sender)
    }

    override func paste(itemProviders: [NSItemProvider]) {
        let imageProviders = itemProviders.filter { $0.canLoadObject(ofClass: UIImage.self) }
        guard !imageProviders.isEmpty else {
            super.paste(itemProviders: itemProviders)
            return
        }
        for provider in imageProviders.prefix(4) {
            provider.loadObject(ofClass: UIImage.self) { [weak self] obj, _ in
                guard let image = obj as? UIImage else { return }
                Task { @MainActor [weak self] in
                    self?.onPasteImages([image])
                }
            }
        }
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        guard markedTextRange == nil else {
            super.pressesBegan(presses, with: event)
            return
        }
        for p in presses {
            guard let k = p.key else { continue }
            let mods = k.modifierFlags
            switch k.keyCode {
            case .keyboardReturnOrEnter where !mods.contains(.shift) && !mods.contains(.alternate):
                if onKey(mods.contains(.command) ? .queue : .enter) { return }
            case .keyboardTab where mods.isEmpty:
                if onKey(.tab) { return }
            case .keyboardUpArrow where mods.isEmpty:
                if onKey(.up) { return }
            case .keyboardDownArrow where mods.isEmpty:
                if onKey(.down) { return }
            case .keyboardEscape:
                if onKey(.escape) { return }
            default: break
            }
        }
        super.pressesBegan(presses, with: event)
    }
}
