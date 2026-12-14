import OrbKit
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// Machined prompt box matching Android's Teenage Engineering aesthetic:
/// - Draggable top resize handle
/// - Cited file chips (`@file ×`) + Photos / Files attachment pickers
/// - Slash command palette & `@` file/skill completion
/// - `Where` selector (local iPhone, running Orbs, or any folder on a paired machine)
/// - Model + reasoning bar meter opening `ModelDeckSheet`
/// - Animated Send / Queue / Steer / Stop controls
struct PromptBox: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    let tab: Tab?
    var placeholder: String = "Message…"
    var targetOverride: (machine: String, cwd: String)? = nil
    var compact: Bool = false
    let onSend: (String) -> Void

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

    private var editorBounds: (minHeight: CGFloat, maxHeight: CGFloat, maxExtra: CGFloat) {
        let baseMin: CGFloat = compact ? 32 : 38
        // Keep maxHeight stable across keyboard up/down so long drafts never resize upward while
        // the keyboard glides down.
        let naturalMax: CGFloat = {
            if duo.mode.isTabletop { return 84 }
            if compact { return 96 }
            return duo.mode.showsSidebar ? 140 : 124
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

    private var activeModelTab: Tab? {
        if let tab { return tab }
        return orb.defaults[activeTarget.machine] ?? orb.defaults[orb.state.here]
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
                        onSend("/" + c.name)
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
            // Subtle top drag handle to expand draft height (1:1 global-space direct manipulation).
            Color.clear
                .frame(height: 18)
                .overlay {
                    RoundedRectangle(cornerRadius: 2)
                        .fill(extraHeight > 0 ? Ink.fg : Ink.rule.opacity(0.55))
                        .frame(width: 36, height: 3)
                }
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

            // Attached/cited file chips
            if !cites.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(cites, id: \.self) { cite in
                            Button {
                                nav.cites[draftKey]?.removeAll { $0 == cite }
                            } label: {
                                HStack(spacing: 5) {
                                    Text("@ \(base(cite))").font(.mono(Size.label, .medium)).foregroundStyle(Ink.fg)
                                    CloseIcon(color: Ink.meta, size: 9)
                                }
                                .padding(.horizontal, 8).padding(.vertical, 3)
                                .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(Ink.rule, lineWidth: 1))
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, 12).padding(.bottom, 4)
                }
            }

            if !attachError.isEmpty {
                Text(attachError)
                    .font(.mono(Size.label))
                    .foregroundStyle(Ink.rupture)
                    .padding(.horizontal, 14).padding(.bottom, 4)
            }

            // Slash command / @ completion palette
            if !choices.isEmpty {
                ScrollViewReader { scroll in
                    ScrollView {
                        VStack(spacing: 0) {
                            ForEach(choices.indices, id: \.self) { i in
                                Button { choices[i].pick() } label: {
                                    HStack(spacing: 10) {
                                        Text(choices[i].label).font(.mono(Size.body, .semibold)).foregroundStyle(Ink.fg).lineLimit(1)
                                        Text(choices[i].hint).font(.mono(Size.small)).foregroundStyle(Ink.meta).lineLimit(1)
                                        Spacer(minLength: 0)
                                    }
                                    .padding(.horizontal, 14).padding(.vertical, 7)
                                    .background(i == picked ? Ink.fg.opacity(0.08) : .clear)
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
                Rule()
            }

            // Strictly bounded native scrolling editor with conditional top/bottom fade-out mask so
            // long drafts never overflow or visually clash with the handle or bottom toolbar.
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
                case .enter:
                    submit()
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
                    Text(busy ? "Steer or queue…" : placeholder)
                        .font(.mono(duo.bodySize))
                        .foregroundStyle(Ink.meta)
                        .padding(.top, 6)
                        .allowsHitTesting(false)
                }
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 4)

            // Bottom control bar: Where · Model + Reasoning · Attach · Send/Steer/Stop
            HStack(spacing: 8) {
                whereControl.layoutPriority(0)
                modelControl.layoutPriority(1)
                Spacer(minLength: 4)
                attachControl.layoutPriority(2)
                actionControl(busy: busy, hasInput: hasInput).layoutPriority(2)
            }
            .padding(.leading, 16)
            .padding(.trailing, 8)
            .padding(.bottom, 6)
        }
        .surface(Metric.promptRadius)
        .padding(.horizontal, duo.mode.showsSidebar ? (duo.size.width >= 760 ? 20 : 12) : 12)
        // On Duo (trailing hardware rail / unfolded sidebar), align bottom edge cleanly at 14pt
        // with the floating + rail button; on standard iPhones, respect the full Home Indicator
        // safe area (~34pt) when the keyboard is closed so display corners never clip PromptBox.
        .padding(.bottom, (duo.mode.showsSidebar || duo.hasTrailingHardwareRail) ? 14 : (duo.keyboardVisible ? 10 : max(32, duo.safeAreaInsets.bottom)))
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

    /// Machine & folder selector (interactive on Home, fixed badge inside an open chat).
    @ViewBuilder private var whereControl: some View {
        let target = activeTarget
        let label = whereLabel(target)
        let hue = orb.hueIndex(target.machine)
        if tab == nil && targetOverride == nil {
            Menu {
                Button("new on \(device)") {
                    nav.target = nil
                    Task { await orb.readDefault(peer: orb.state.here) }
                }
                let running = orb.home.machines.flatMap { m in m.running.filter { !$0.open }.map { (m, $0) } }
                if !running.isEmpty {
                    Section("Running") {
                        ForEach(running, id: \.1.instance) { _, r in
                            Button(r.label) {
                                Task {
                                    if let out = try? await orb.ask("open", ["key": "i:" + r.instance], as: Outcome.self), !out.tab.isEmpty {
                                        nav.selectTab(out.tab)
                                    }
                                }
                            }
                        }
                    }
                }
                let hosts = orb.home.machines.filter { !$0.here && $0.launch }
                ForEach(hosts) { m in
                    Menu("on \(m.name)") {
                        Button("default folder") {
                            nav.target = (m.id, "")
                            Task { await orb.readDefault(peer: m.id) }
                        }
                        ForEach(m.folders.prefix(10), id: \.cwd) { f in
                            Button(base(f.cwd).isEmpty ? f.cwd : base(f.cwd)) {
                                nav.target = (m.id, f.cwd)
                                Task { await orb.readDefault(peer: m.id) }
                            }
                        }
                        Button("browse folders…") { nav.openRoute(.device(peer: m.id)) }
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    WherePip(hue: hue, fallback: Ink.fg, size: 7)
                    Text(label).font(.mono(Size.small, .semibold)).foregroundStyle(Ink.fg).lineLimit(1)
                    ChevronIcon(dir: .down, color: Ink.fg, size: 10)
                }
                .padding(.vertical, 6)
                .contentShape(Rectangle())
            }
        } else {
            HStack(spacing: 6) {
                WherePip(hue: hue, fallback: Ink.mute, size: 7)
                Text(label).font(.mono(Size.small, .semibold)).foregroundStyle(tab?.remote == true ? Ink.hue(hue) : Ink.mute).lineLimit(1)
            }
            .padding(.vertical, 6)
        }
    }

    private func whereLabel(_ target: (machine: String, cwd: String)) -> String {
        if let tab {
            return tab.remote ? tab.where : device
        }
        let m = orb.machine(target.machine)
        let peerName = (m == nil || m!.here) ? device : m!.name
        let folderName = base(target.cwd)
        if !folderName.isEmpty {
            let p = peerName.count > 9 ? String(peerName.prefix(8)) + "…" : peerName
            let f = folderName.count > 10 ? String(folderName.prefix(9)) + "…" : folderName
            return "\(p) · \(f)"
        }
        return peerName.count > 14 ? String(peerName.prefix(13)) + "…" : peerName
    }

    private var modelControl: some View {
        let on = activeModelTab
        let name: String = {
            if let m = on?.shortModel, !m.isEmpty { return m }
            if on?.loaded == true && on?.asleep == false && (on?.models.isEmpty ?? true) { return "connect provider" }
            return "model"
        }()
        let levels = on?.levels ?? []
        let at = levels.firstIndex(of: on?.thinking ?? "") ?? -1
        return Button {
            haptic(.light)
            if let on, !on.models.isEmpty {
                nav.modelDeck = on
            } else {
                nav.openRoute(.providers(peer: activeTarget.machine))
            }
        } label: {
            HStack(spacing: 5) {
                Text(name)
                    .font(.mono(Size.small, .medium))
                    .foregroundStyle(Ink.mute)
                    .lineLimit(1)
                    .truncationMode(.middle)
                ChevronIcon(dir: .down, color: Ink.mute, size: 10)
                if !levels.isEmpty {
                    HStack(alignment: .bottom, spacing: 2) {
                        ForEach(levels.indices, id: \.self) { i in
                            Rectangle()
                                .fill(i <= at && levels[i] != "off" ? Ink.fg : Ink.rule)
                                .frame(width: 2.5, height: CGFloat(4 + 2 * i))
                        }
                    }
                    .padding(.leading, 2)
                }
            }
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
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
                    TelemetryLoader(color: Ink.mute, width: 14, height: 11)
                } else {
                    AttachIcon(color: Ink.mute, size: 17)
                }
            }
            .frame(width: 44, height: 44)
            .contentShape(Rectangle())
        }
        .accessibilityLabel("Attach")
    }

    @ViewBuilder private func actionControl(busy: Bool, hasInput: Bool) -> some View {
        if busy && !hasInput {
            Button {
                haptic(.medium)
                if let tab { orb.send("abort", ["tab": tab.id]) }
            } label: {
                StopIcon(color: Ink.bg, size: 12)
                    .frame(width: 34, height: 34)
                    .background(Ink.rupture, in: Circle())
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Stop")
        } else if busy {
            HStack(spacing: 4) {
                Button("queue") { submit() }
                    .font(.mono(Size.small, .medium))
                    .foregroundStyle(Ink.mute)
                    .padding(.horizontal, 8).padding(.vertical, 10)
                    .contentShape(Rectangle())
                    .buttonStyle(.plain)
                Button {
                    if let text = take(), let tab {
                        haptic(.light)
                        orb.send("steer", ["tab": tab.id, "text": text])
                    }
                } label: {
                    SendIcon(color: Ink.bg, size: 16)
                        .frame(width: 34, height: 34)
                        .background(Ink.fg, in: Circle())
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Steer")
            }
        } else {
            Button { submit() } label: {
                SendIcon(color: Ink.bg, size: 17)
                    .frame(width: 36, height: 36)
                    .background(hasInput ? Ink.fg : Ink.rule, in: Circle())
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .disabled(!hasInput)
            .buttonStyle(.plain)
            .accessibilityLabel("Send")
        }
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

    private func submit() {
        guard let text = take() else { return }
        haptic(.light)
        onSend(text)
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

/// Full-screen Vermilion Rupture interrupt overlay for approvals, pairing fingerprint checks, and
/// agent questions (single choice, multi-select checkboxes, and free-text answer).
struct Interrupt: View {
    let ask: Ask
    let answer: (_ value: String?, _ ticked: [String]) -> Void
    @State private var text = ""
    @State private var ticked: Set<String> = []

    private var word: String {
        switch ask.owner {
        case "permissions": return "Approval"
        case "mitosis": return "Pairing"
        default: return "Question"
        }
    }

    private let shade = Ink.black.opacity(0.12)

    var body: some View {
        let all = (ask.title + "\n" + ask.message).trimmingCharacters(in: .whitespacesAndNewlines)
        let headline = String(all.prefix { $0 != "\n" })
        let detail = String(all.drop { $0 != "\n" }).trimmingCharacters(in: .whitespacesAndNewlines)

        GeometryReader { g in
            VStack(alignment: .leading, spacing: 0) {
                Text(word)
                    .font(.mono(min(44, g.size.height * 0.08), .bold))
                    .foregroundStyle(Ink.black)
                    .padding(.horizontal, 16)
                    .padding(.top, 14)

                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        Text(headline).font(.mono(Size.body + 5, .bold))
                        if !detail.isEmpty {
                            Text(detail).font(.mono(Size.small + 1))
                        }
                    }
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(16)
                }

                ScrollView {
                    VStack(spacing: 8) {
                        ForEach(ask.choices.indices, id: \.self) { i in
                            choiceRow(i)
                        }
                        if ask.multi {
                            Button {
                                haptic(.medium)
                                answer(text.isEmpty ? nil : text, Array(ticked))
                                text = ""
                                ticked = []
                            } label: {
                                Text("Confirm (\(ticked.count))")
                                    .font(.mono(Size.body + 1, .bold))
                                    .foregroundStyle(Ink.rupture)
                                    .frame(maxWidth: .infinity, minHeight: 52)
                                    .background(Ink.black, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                            }
                            .buttonStyle(.plain)
                        }
                        if ask.free {
                            TextField("", text: $text, prompt: Text("Type an answer").foregroundStyle(Ink.black.opacity(0.6)))
                                .textFieldStyle(.plain)
                                .font(.mono(Size.body + 1))
                                .submitLabel(.send)
                                .padding(.horizontal, 16)
                                .frame(minHeight: 52)
                                .background(shade, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                                .onSubmit {
                                    guard !text.isEmpty else { return }
                                    haptic(.medium)
                                    answer(text, Array(ticked))
                                    text = ""
                                }
                        }
                    }
                    .padding(.horizontal, 16)
                }
                .frame(maxHeight: g.size.height * 0.5)
                .fixedSize(horizontal: false, vertical: true)

                HStack {
                    Text(ask.owner).lineLimit(1)
                    Spacer()
                    Button {
                        haptic(.light)
                        answer(nil, [])
                    } label: {
                        Text("Dismiss").frame(minHeight: 44).contentShape(Rectangle())
                    }
                    .keyboardShortcut(.cancelAction)
                }
                .font(.mono(Size.small, .semibold))
                .padding(.horizontal, 16)
            }
            .foregroundStyle(Ink.black)
            .tint(Ink.black)
            .buttonStyle(.plain)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Ink.rupture.ignoresSafeArea())
        }
    }

    private func choiceRow(_ i: Int) -> some View {
        let label = ask.choices[i]
        let isDefault = i == 0 && !ask.multi && (ask.owner != "permissions" && ask.owner != "mitosis")
        let isPicked = ticked.contains(label)
        return Button {
            haptic(.light)
            if ask.multi {
                if isPicked { ticked.remove(label) } else { ticked.insert(label) }
            } else {
                answer(label, [])
            }
        } label: {
            HStack(spacing: 12) {
                if ask.multi {
                    Rectangle()
                        .fill(isPicked ? Ink.black : .clear)
                        .overlay(Rectangle().stroke(Ink.black, lineWidth: 1.5))
                        .frame(width: 16, height: 16)
                }
                Text(label).font(.mono(Size.body + 1, isDefault || isPicked ? .bold : .semibold))
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 16)
            .frame(maxWidth: .infinity, minHeight: 52)
            .foregroundStyle(isDefault ? Ink.rupture : Ink.black)
            .background(isDefault ? Ink.black : shade, in: RoundedRectangle(cornerRadius: Metric.softRadius))
        }
    }
}

/// Hardware keyboard keys handled inside the prompt editor.
enum Key { case up, down, enter, tab, escape }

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
        v.font = .mono(fontSize)
        v.textColor = UIColor(Ink.fg)
        v.tintColor = UIColor(Ink.fg)
        v.backgroundColor = .clear
        v.text = text
        return host
    }

    func updateUIView(_ host: PromptEditorHostView, context: Context) {
        context.coordinator.parent = self
        let v = host.textView
        if v.font?.pointSize != fontSize {
            v.font = .mono(fontSize)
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
        let font = textView.font ?? .mono(Size.body)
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
                if onKey(.enter) { return }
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
