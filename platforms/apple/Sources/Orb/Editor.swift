import OrbKit
import SwiftUI
import UIKit

/// How a file edits: Markdown and plain notes as prose in Orb Sans with light live styling,
/// everything else as code in Term Curly with line numbers.
enum EditKind {
    case markdown, code

    init(path: String) {
        let ext = (path as NSString).pathExtension.lowercased()
        self = ["", "md", "markdown", "mdx", "txt", "text"].contains(ext) ? .markdown : .code
    }
}

/// The text of an open file (docs/DESIGN.md, "Files and the editor"). It keeps its own undo
/// across saves, reopens at the cursor last left in the file, and searches with the system find.
struct TextFileEditor: UIViewRepresentable {
    @Binding var text: String
    let kind: EditKind
    /// Where the cursor is remembered between openings; empty for a draft.
    let cursorKey: String
    var focus = false
    var onSave: () -> Void = {}

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeUIView(context: Context) -> EditorTextView {
        let v = EditorTextView(kind: kind)
        v.delegate = context.coordinator
        v.onSave = onSave
        v.text = text
        v.restyle()
        if !cursorKey.isEmpty, let at = UserDefaults.standard.object(forKey: cursorKey) as? Int, at <= (text as NSString).length {
            v.selectedRange = NSRange(location: at, length: 0)
            DispatchQueue.main.async { v.scrollRangeToVisible(v.selectedRange) }
        }
        if focus {
            DispatchQueue.main.async { v.becomeFirstResponder() }
        }
        return v
    }

    func updateUIView(_ v: EditorTextView, context: Context) {
        let c = context.coordinator
        c.parent = self
        v.onSave = onSave
        // Only a reload replaces the text. What the view itself pushed never comes back over it,
        // even when an update lands between two fast keys.
        if text != c.pushed && text != v.text {
            c.pushed = text
            v.text = text
            v.restyle()
        }
    }

    @MainActor final class Coordinator: NSObject, UITextViewDelegate {
        var parent: TextFileEditor
        /// The last text this view sent up.
        var pushed: String
        init(_ parent: TextFileEditor) {
            self.parent = parent
            pushed = parent.text
        }

        func textViewDidChange(_ tv: UITextView) {
            pushed = tv.text
            if parent.text != tv.text { parent.text = tv.text }
            (tv as? EditorTextView)?.redrawGutter()
        }

        func textViewDidChangeSelection(_ tv: UITextView) {
            guard !parent.cursorKey.isEmpty else { return }
            UserDefaults.standard.set(tv.selectedRange.location, forKey: parent.cursorKey)
        }

        func textView(_ tv: UITextView, shouldChangeTextIn range: NSRange, replacementText t: String) -> Bool {
            guard t == "\n", let v = tv as? EditorTextView else { return true }
            return !v.newline(replacing: range)
        }
    }
}

/// The editing surface: TextKit 1 so line numbers can follow line fragments.
final class EditorTextView: UITextView, NSTextStorageDelegate {
    let kind: EditKind
    var onSave: () -> Void = {}
    private let gutter = LineGutter()
    private let alongside = Alongside()

    init(kind: EditKind) {
        self.kind = kind
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: .zero)
        container.widthTracksTextView = true
        layout.addTextContainer(container)
        storage.addLayoutManager(layout)
        super.init(frame: .zero, textContainer: container)
        backgroundColor = .clear
        tintColor = UIColor(Ink.amber)
        alwaysBounceVertical = true
        keyboardDismissMode = .interactive
        isFindInteractionEnabled = true
        smartQuotesType = .no
        smartDashesType = .no
        smartInsertDeleteType = .no
        if kind == .code {
            autocorrectionType = .no
            autocapitalizationType = .none
            spellCheckingType = .no
        }
        textContainer.lineFragmentPadding = 0
        textContainerInset = UIEdgeInsets(top: 14, left: kind == .code ? LineGutter.width + 10 : 20, bottom: 48, right: 20)
        typingAttributes = base
        textStorage.delegate = self
        inputAccessoryView = keyRow()
        if kind == .code {
            gutter.textView = self
            gutter.isUserInteractionEnabled = false
            addSubview(gutter)
        }
        // The box tap runs alongside the text view's own taps, so a tap still places the cursor
        // and brings up the keyboard.
        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped(_:)))
        tap.cancelsTouchesInView = false
        tap.delegate = alongside
        addGestureRecognizer(tap)
    }

    required init?(coder: NSCoder) { fatalError() }

    // MARK: Styling

    private var base: [NSAttributedString.Key: Any] {
        let style = NSMutableParagraphStyle()
        style.lineSpacing = kind == .code ? 3 : 5
        return [
            .font: kind == .code ? NativeFont.mono(13) : NativeFont.sans(15),
            .foregroundColor: UIColor(Ink.fg),
            .paragraphStyle: style,
        ]
    }

    private static let heading = try! NSRegularExpression(pattern: #"^(#{1,6})[ \t]+.*$"#, options: .anchorsMatchLines)
    private static let fence = try! NSRegularExpression(pattern: #"^```[^\n]*\n[\s\S]*?^```[ \t]*$"#, options: .anchorsMatchLines)
    private static let inlineCode = try! NSRegularExpression(pattern: "`[^`\\n]+`")
    private static let bold = try! NSRegularExpression(pattern: #"\*\*[^*\n]+\*\*"#)
    private static let marker = try! NSRegularExpression(pattern: #"^[ \t]*(?:[-*+] \[[ xX]\]|[-*+]|\d+[.)])(?= )"#, options: .anchorsMatchLines)
    private static let done = try! NSRegularExpression(pattern: #"^[ \t]*[-*+] \[[xX]\] .*$"#, options: .anchorsMatchLines)
    private static let quote = try! NSRegularExpression(pattern: #"^>.*$"#, options: .anchorsMatchLines)

    /// Styles the whole text, for a load or a reload.
    func restyle() {
        textStorage.beginEditing()
        style(textStorage)
        textStorage.endEditing()
        typingAttributes = base
        redrawGutter()
    }

    func redrawGutter() {
        if kind == .code { gutter.setNeedsDisplay() }
    }

    /// Styling runs inside the storage's own edit pass, where attributes can change without
    /// disturbing the keyboard's input in flight.
    nonisolated func textStorage(_ textStorage: NSTextStorage, didProcessEditing editedMask: NSTextStorage.EditActions, range editedRange: NSRange, changeInLength delta: Int) {
        guard editedMask.contains(.editedCharacters) else { return }
        // The storage is this view's own; read it on the main actor rather than send it across.
        MainActor.assumeIsolated { style(self.textStorage) }
    }

    /// Light live styling for Markdown: headings at their sizes, code in Term Curly, list marks
    /// and quotes quieter, ticked items faint. Code files keep one face.
    private func style(_ s: NSTextStorage) {
        guard kind == .markdown else { return }
        let all = NSRange(location: 0, length: s.length)
        let string = s.string
        s.setAttributes(base, range: all)
        guard s.length <= 120_000 else { return }
        for m in Self.heading.matches(in: string, range: all) {
            let level = m.range(at: 1).length
            let bump: [CGFloat] = [7, 4, 2, 1, 0, 0]
            s.addAttribute(.font, value: NativeFont.sans(15 + bump[level - 1], weight: .semibold), range: m.range)
            s.addAttribute(.foregroundColor, value: UIColor(Ink.faint), range: m.range(at: 1))
        }
        for m in Self.done.matches(in: string, range: all) {
            s.addAttribute(.foregroundColor, value: UIColor(Ink.faint), range: m.range)
        }
        for m in Self.marker.matches(in: string, range: all) {
            s.addAttribute(.foregroundColor, value: UIColor(Ink.meta), range: m.range)
        }
        for m in Self.quote.matches(in: string, range: all) {
            s.addAttribute(.foregroundColor, value: UIColor(Ink.mute), range: m.range)
        }
        for m in Self.bold.matches(in: string, range: all) {
            s.addAttribute(.font, value: NativeFont.sans(15, weight: .semibold), range: m.range)
        }
        for m in Self.inlineCode.matches(in: string, range: all) {
            s.addAttribute(.font, value: NativeFont.mono(13.5), range: m.range)
            s.addAttribute(.backgroundColor, value: UIColor(Ink.recessed), range: m.range)
        }
        for m in Self.fence.matches(in: string, range: all) {
            s.addAttribute(.font, value: NativeFont.mono(13.5), range: m.range)
            s.addAttribute(.foregroundColor, value: UIColor(Ink.mute), range: m.range)
        }
    }

    // MARK: Lines

    private var ns: NSString { text as NSString }

    /// The line holding `location`, without its newline.
    private func line(at location: Int) -> NSRange {
        let r = ns.lineRange(for: NSRange(location: min(location, ns.length), length: 0))
        var length = r.length
        if length > 0, NSMaxRange(r) <= ns.length, ns.character(at: NSMaxRange(r) - 1) == 10 { length -= 1 }
        return NSRange(location: r.location, length: length)
    }

    private static let list = try! NSRegularExpression(pattern: #"^([ \t]*)(?:([-*+]) \[[ xX]\] |([-*+]) |(\d+)([.)]) )"#)

    /// A list item's mark: how long it is and what the next item starts with.
    private func listMark(_ text: String) -> (length: Int, next: String)? {
        let t = text as NSString
        guard let m = Self.list.firstMatch(in: text, range: NSRange(location: 0, length: t.length)) else { return nil }
        let indent = t.substring(with: m.range(at: 1))
        if m.range(at: 2).location != NSNotFound {
            return (m.range.length, indent + t.substring(with: m.range(at: 2)) + " [ ] ")
        }
        if m.range(at: 3).location != NSNotFound {
            return (m.range.length, indent + t.substring(with: m.range(at: 3)) + " ")
        }
        let n = Int(t.substring(with: m.range(at: 4))) ?? 0
        return (m.range.length, indent + "\(n + 1)" + t.substring(with: m.range(at: 5)) + " ")
    }

    /// ⏎ continues a list and ends it on an empty item; in code it keeps the line's indentation.
    /// Returns whether it handled the key.
    func newline(replacing range: NSRange) -> Bool {
        let l = line(at: range.location)
        let text = ns.substring(with: l)
        switch kind {
        case .code:
            let indent = String(text.prefix { $0 == " " || $0 == "\t" })
            put("\n" + indent, in: range)
            return true
        case .markdown:
            guard let mark = listMark(text), range.location >= l.location + mark.length else { return false }
            let rest = (text as NSString).substring(from: mark.length).trimmingCharacters(in: .whitespaces)
            if rest.isEmpty {
                put("", in: l)
            } else {
                put("\n" + mark.next, in: range)
            }
            return true
        }
    }

    /// What ⇥ adds: two spaces in Markdown, the file's own unit in code.
    private var unit: String {
        guard kind == .code else { return "  " }
        var tabs = 0, two = 0, four = 0
        for raw in text.split(separator: "\n", omittingEmptySubsequences: true).prefix(400) {
            if raw.hasPrefix("\t") { tabs += 1 } else if raw.hasPrefix("    ") { four += 1 } else if raw.hasPrefix("  ") { two += 1 }
        }
        if tabs > max(two, four) { return "\t" }
        return two > four ? "  " : "    "
    }

    /// ⇥ indents the selected lines or a list item, and otherwise inserts the unit at the cursor.
    @objc func indent() {
        let r = selectedRange
        let l = line(at: r.location)
        let onList = kind == .markdown && listMark(ns.substring(with: l)) != nil
        if r.length == 0 && !onList {
            put(unit, in: r)
            return
        }
        shiftLines(by: unit)
    }

    /// ⇧⇥ takes one unit of indentation off the selected lines.
    @objc func outdent() { shiftLines(by: nil) }

    private func shiftLines(by add: String?) {
        let r = selectedRange
        let start = line(at: r.location).location
        let last = line(at: r.length > 0 ? NSMaxRange(r) - 1 : r.location)
        let block = NSRange(location: start, length: NSMaxRange(last) - start)
        let old = ns.substring(with: block)
        let u = unit
        var firstDelta = 0
        let out = old.components(separatedBy: "\n").enumerated().map { i, s -> String in
            let new: String
            if let add {
                new = add + s
            } else if s.hasPrefix(u) {
                new = String(s.dropFirst(u.count))
            } else if s.hasPrefix("\t") {
                new = String(s.dropFirst())
            } else {
                new = String(s.drop { $0 == " " })
            }
            if i == 0 { firstDelta = (new as NSString).length - (s as NSString).length }
            return new
        }.joined(separator: "\n")
        guard out != old else { return }
        let total = (out as NSString).length - block.length
        put(out, in: block)
        selectedRange = NSRange(location: max(start, r.location + firstDelta), length: max(0, r.length + total - firstDelta))
    }

    /// Replaces `range` through the text input system, so undo and the delegate see it.
    private func put(_ s: String, in range: NSRange) {
        guard let start = position(from: beginningOfDocument, offset: range.location),
              let end = position(from: start, offset: range.length),
              let tr = textRange(from: start, to: end) else { return }
        replace(tr, withText: s)
    }

    /// A tap on `[ ]` or `[x]` ticks or unticks the item.
    @objc private func tapped(_ g: UITapGestureRecognizer) {
        guard kind == .markdown, ns.length > 0 else { return }
        var p = g.location(in: self)
        p.x -= textContainerInset.left
        p.y -= textContainerInset.top
        let at = layoutManager.characterIndex(for: p, in: textContainer, fractionOfDistanceBetweenInsertionPoints: nil)
        let l = line(at: at)
        let text = ns.substring(with: l) as NSString
        guard let m = try? NSRegularExpression(pattern: #"^[ \t]*[-*+] \[([ xX])\]"#).firstMatch(in: text as String, range: NSRange(location: 0, length: text.length)) else { return }
        let box = l.location + m.range(at: 1).location
        guard abs(at - box) <= 2 else { return }
        let ticked = text.substring(with: m.range(at: 1)) != " "
        put(ticked ? " " : "x", in: NSRange(location: box, length: 1))
        haptic(.light)
    }

    // MARK: Keys

    override var keyCommands: [UIKeyCommand]? {
        let tab = UIKeyCommand(input: "\t", modifierFlags: [], action: #selector(indent))
        tab.wantsPriorityOverSystemBehavior = true
        let back = UIKeyCommand(input: "\t", modifierFlags: .shift, action: #selector(outdent))
        back.wantsPriorityOverSystemBehavior = true
        let save = UIKeyCommand(title: "Save", action: #selector(saveNow), input: "s", modifierFlags: .command)
        return [tab, back, save]
    }

    @objc private func saveNow() { onSave() }

    /// One row of keys above the touch keyboard, drawn as the app's keys.
    private func keyRow() -> UIView {
        let bar = UIView(frame: CGRect(x: 0, y: 0, width: 0, height: 46))
        bar.backgroundColor = UIColor(Ink.panel)
        let scroll = UIScrollView()
        scroll.showsHorizontalScrollIndicator = false
        scroll.translatesAutoresizingMaskIntoConstraints = false
        let stack = UIStackView()
        stack.axis = .horizontal
        stack.spacing = 6
        stack.alignment = .center
        stack.translatesAutoresizingMaskIntoConstraints = false
        scroll.addSubview(stack)
        bar.addSubview(scroll)
        let keys: [(String, Selector)] = [
            ("⇥", #selector(indent)), ("⇧⇥", #selector(outdent)), ("#", #selector(keyHash)), ("-", #selector(keyDash)),
            ("`", #selector(keyTick)), ("[ ]", #selector(keyTask)), ("←", #selector(keyLeft)), ("→", #selector(keyRight)),
        ]
        for (glyph, action) in keys { stack.addArrangedSubview(key(glyph, action)) }
        let done = key("done", #selector(keyDone))
        done.translatesAutoresizingMaskIntoConstraints = false
        bar.addSubview(done)
        NSLayoutConstraint.activate([
            done.trailingAnchor.constraint(equalTo: bar.trailingAnchor, constant: -10),
            done.centerYAnchor.constraint(equalTo: bar.centerYAnchor),
            scroll.leadingAnchor.constraint(equalTo: bar.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: done.leadingAnchor, constant: -6),
            scroll.topAnchor.constraint(equalTo: bar.topAnchor),
            scroll.bottomAnchor.constraint(equalTo: bar.bottomAnchor),
            stack.leadingAnchor.constraint(equalTo: scroll.leadingAnchor, constant: 10),
            stack.trailingAnchor.constraint(equalTo: scroll.trailingAnchor, constant: -6),
            stack.centerYAnchor.constraint(equalTo: scroll.centerYAnchor),
        ])
        return bar
    }

    private func key(_ glyph: String, _ action: Selector) -> UIButton {
        var cfg = UIButton.Configuration.filled()
        cfg.baseBackgroundColor = UIColor(Ink.recessed)
        cfg.baseForegroundColor = UIColor(Ink.fg)
        cfg.cornerStyle = .fixed
        cfg.background.cornerRadius = 2
        cfg.contentInsets = NSDirectionalEdgeInsets(top: 7, leading: 11, bottom: 7, trailing: 11)
        var title = AttributedString(glyph)
        title.font = NativeFont.mono(13.5, weight: .medium)
        cfg.attributedTitle = title
        let b = UIButton(configuration: cfg)
        b.addTarget(self, action: action, for: .touchUpInside)
        b.accessibilityLabel = [
            "⇥": "Indent", "⇧⇥": "Outdent", "[ ]": "Task", "←": "Left", "→": "Right", "done": "Done", "`": "Backtick",
        ][glyph] ?? glyph
        return b
    }

    /// The text before the cursor on its line is only indentation.
    private var atLineStart: Bool {
        let l = line(at: selectedRange.location)
        return ns.substring(with: NSRange(location: l.location, length: selectedRange.location - l.location)).allSatisfy { $0 == " " || $0 == "\t" }
    }

    @objc private func keyHash() {
        if kind == .markdown && atLineStart { insertText("# ") } else { insertText("#") }
    }
    @objc private func keyDash() {
        if kind == .markdown && atLineStart { insertText("- ") } else { insertText("-") }
    }
    @objc private func keyTick() { insertText("`") }
    @objc private func keyTask() {
        guard kind == .markdown else { insertText("[ ]"); return }
        let l = line(at: selectedRange.location)
        let text = ns.substring(with: l)
        let indent = text.prefix { $0 == " " || $0 == "\t" }
        let body = text.dropFirst(indent.count)
        if body.hasPrefix("- [") { return }
        let at = l.location + (indent as Substring).utf16.count
        if body.hasPrefix("- ") || body.hasPrefix("* ") {
            put("[ ] ", in: NSRange(location: at + 2, length: 0))
        } else {
            put("- [ ] ", in: NSRange(location: at, length: 0))
        }
    }
    @objc private func keyLeft() { selectedRange = NSRange(location: max(0, selectedRange.location - 1), length: 0) }
    @objc private func keyRight() { selectedRange = NSRange(location: min(ns.length, NSMaxRange(selectedRange) + (selectedRange.length == 0 ? 1 : 0)), length: 0) }
    @objc private func keyDone() { _ = resignFirstResponder() }

    // MARK: Gutter

    override func layoutSubviews() {
        super.layoutSubviews()
        guard kind == .code else { return }
        gutter.frame = CGRect(x: 0, y: contentOffset.y, width: LineGutter.width, height: bounds.height)
        gutter.setNeedsDisplay()
    }
}

/// Lets a recognizer fire together with the text view's own.
private final class Alongside: NSObject, UIGestureRecognizerDelegate {
    func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
}

/// Line numbers in `faint` beside code, drawn for the lines on screen.
final class LineGutter: UIView {
    static let width: CGFloat = 38
    weak var textView: EditorTextView?

    override init(frame: CGRect) {
        super.init(frame: frame)
        isOpaque = false
        contentMode = .redraw
    }

    required init?(coder: NSCoder) { fatalError() }

    override func draw(_ rect: CGRect) {
        guard let tv = textView else { return }
        let lm = tv.layoutManager, tc = tv.textContainer
        let top = tv.textContainerInset.top
        let shown = CGRect(x: 0, y: tv.contentOffset.y - top, width: tc.size.width, height: bounds.height)
        let glyphs = lm.glyphRange(forBoundingRect: shown, in: tc)
        let text = tv.textStorage.string as NSString
        let attrs: [NSAttributedString.Key: Any] = [.font: NativeFont.mono(11), .foregroundColor: UIColor(Ink.faint)]
        let first = lm.characterIndexForGlyph(at: glyphs.location)
        var number = 1
        if first > 0 {
            text.enumerateSubstrings(in: NSRange(location: 0, length: first), options: [.byLines, .substringNotRequired]) { _, _, _, _ in number += 1 }
            if first < text.length && text.character(at: first - 1) != 10 { number -= 1 }
        }
        func draw(_ n: Int, at y: CGFloat, height: CGFloat) {
            let s = "\(n)" as NSString
            let size = s.size(withAttributes: attrs)
            s.draw(at: CGPoint(x: Self.width - 8 - size.width, y: y + top - tv.contentOffset.y + (height - size.height) / 2 - 1.5), withAttributes: attrs)
        }
        lm.enumerateLineFragments(forGlyphRange: glyphs) { frag, _, _, range, _ in
            let c = lm.characterIndexForGlyph(at: range.location)
            if c == 0 || text.character(at: c - 1) == 10 {
                draw(number, at: frag.minY, height: frag.height)
                number += 1
            }
        }
        if text.length == 0 || text.character(at: text.length - 1) == 10 {
            let extra = lm.extraLineFragmentRect
            if extra.height > 0 { draw(max(number, 1), at: extra.minY, height: extra.height) }
        }
    }
}
