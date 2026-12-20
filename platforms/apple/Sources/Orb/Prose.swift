import OrbKit
import SwiftUI
import UIKit

/// The words of one message (paragraphs, headings, list items, quotes) as one native text in the
/// human voice (Orb Sans at 15.5, line height about 1.7), inline code in Term Curly a step off the
/// bubble. Holding it is left to the bubble's menu; its links open with a tap. After Select text it
/// is selectable, all of it selected, until the selection is let go (`deselected`). It is as wide
/// as its longest line, so the bubble around it fits the words.
struct Prose: Equatable {
    /// Answers read a touch tighter than the UI: -0.017 em on top of the font's own tracking
    /// (-0.25 at 15). Code inside them keeps Term Curly's fixed advance.
    static let tracking: CGFloat = -0.017

    let blocks: [Block]
    var fontSize: CGFloat = Size.body
    var selecting = false
    var deselected: () -> Void = {}

    static func == (a: Prose, b: Prose) -> Bool {
        a.blocks == b.blocks && a.fontSize == b.fontSize && a.selecting == b.selecting
    }

    static func holds(_ b: Block) -> Bool { ["p", "h", "li", "quote"].contains(b.type) }

    static func text(_ blocks: [Block], fontSize: CGFloat = Size.body) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for (i, b) in blocks.enumerated() {
            if i > 0 { out.append(NSAttributedString(string: "\n")) }
            let after = i > 0 && blocks[i - 1].type == "li" && b.type != "li" ? 6.0 : 0
            append(b, to: out, indent: CGFloat(b.depth) * 16, ink: NativeColor(Ink.fg), fontSize: fontSize, before: after)
        }
        return out
    }

    private static func append(_ b: Block, to out: NSMutableAttributedString, indent: CGFloat, ink: NativeColor, fontSize: CGFloat, before: CGFloat = 0) {
        let style = NSMutableParagraphStyle()
        style.lineSpacing = (fontSize * 0.30).rounded()
        style.paragraphSpacing = 12
        style.paragraphSpacingBefore = before
        style.firstLineHeadIndent = indent
        style.headIndent = indent
        switch b.type {
        case "quote":
            for (j, inner) in b.blocks.enumerated() {
                if j > 0 { out.append(NSAttributedString(string: "\n")) }
                append(inner, to: out, indent: indent + 14, ink: NativeColor(Ink.mute), fontSize: fontSize)
            }
            return
        case "h":
            style.paragraphSpacingBefore = max(before, 6)
            out.append(runs(b.spans, size: b.level <= 2 ? fontSize + 2.5 : fontSize + 1, weight: .semibold, ink: ink, style: style))
        case "li":
            let width: CGFloat = b.mark == "·" ? 16 : 24
            style.headIndent = indent + width
            style.tabStops = [NSTextTab(textAlignment: .left, location: indent + width)]
            style.paragraphSpacing = 6
            let item = NSMutableAttributedString(string: b.mark + "\t", attributes: [.font: NativeFont.sans(fontSize, weight: .medium), .foregroundColor: NativeColor(Ink.meta), .paragraphStyle: style])
            item.append(runs(b.spans, size: fontSize, weight: .regular, ink: ink, style: style))
            out.append(item)
        default:
            out.append(runs(b.spans, size: fontSize, weight: .regular, ink: ink, style: style))
        }
    }

    private static func runs(_ spans: [Span], size: CGFloat, weight: Font.Weight, ink: NativeColor, style: NSParagraphStyle) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for s in spans {
            var a: [NSAttributedString.Key: Any] = [.font: NativeFont.sans(size, weight: s.b ? .semibold : weight), .foregroundColor: ink, .paragraphStyle: style, .kern: size * Prose.tracking]
            if s.i { a[.obliqueness] = 0.15 }
            if s.c {
                a[.font] = NativeFont.mono(size - 2)
                a[.foregroundColor] = NativeColor(Ink.fg)
                a[.backgroundColor] = NativeColor(Ink.bubbleCode)
                a[.kern] = 0
            }
            if s.s { a[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
            if !s.h.isEmpty, let url = URL(string: s.h) { a[.link] = url }
            out.append(NSAttributedString(string: s.t, attributes: a))
        }
        return out
    }
}

extension Prose: UIViewRepresentable {
    final class Coordinator: NSObject, UITextViewDelegate {
        var deselected: () -> Void = {}
        /// Set once the selection Select text made shows, so letting it go ends selecting.
        var armed = false
        var lastBlocks: [Block] = []
        var lastFontSize: CGFloat = 0
        var lastDark: Bool? = nil
        var cachedWidth: CGFloat = 0
        var cachedHeight: CGFloat = 0
        var cachedUsed: CGFloat = 0

        func textViewDidChangeSelection(_ view: UITextView) {
            guard view.isSelectable else { return }
            if view.selectedRange.length > 0 {
                armed = true
            } else if armed {
                armed = false
                DispatchQueue.main.async { self.deselected() }
            }
        }

        /// A tap on a link opens it, as a selectable text view would.
        @objc func tapped(_ g: UITapGestureRecognizer) {
            guard let view = g.view as? UITextView, !view.isSelectable,
                  let at = view.closestPosition(to: g.location(in: view)) else { return }
            let i = view.offset(from: view.beginningOfDocument, to: at)
            guard i >= 0, i < view.attributedText.length else { return }
            let link = view.attributedText.attribute(.link, at: i, effectiveRange: nil)
            if let url = link as? URL ?? (link as? String).flatMap(URL.init(string:)) {
                UIApplication.shared.open(url)
            }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.isEditable = false
        view.isSelectable = false
        view.delegate = context.coordinator
        view.addGestureRecognizer(UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:))))
        view.isScrollEnabled = false
        view.backgroundColor = .clear
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.linkTextAttributes = [.foregroundColor: UIColor(Ink.fg), .underlineStyle: NSUnderlineStyle.single.rawValue]
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        let c = context.coordinator
        c.deselected = deselected
        if view.isSelectable != selecting {
            view.isSelectable = selecting
            c.armed = false
            if selecting {
                view.becomeFirstResponder()
                view.selectAll(nil)
            } else {
                view.selectedRange = NSRange(location: 0, length: 0)
            }
        }
        let isDark = context.environment.colorScheme == .dark
        guard c.lastBlocks != blocks || c.lastFontSize != fontSize || c.lastDark != isDark else { return }
        c.lastBlocks = blocks
        c.lastFontSize = fontSize
        c.lastDark = isDark
        c.cachedWidth = 0
        let text = Self.text(blocks, fontSize: fontSize)
        let selected = view.selectedRange
        view.attributedText = text
        if selected.length > 0 && NSMaxRange(selected) <= text.length {
            view.selectedRange = selected
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView view: UITextView, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        let c = context.coordinator
        // Offered anything from the width the lines use up to the width they were set at, the
        // lines break the same: answer the same, so the narrower offer never re-wraps.
        if c.cachedWidth > 0 && width >= c.cachedUsed - 0.5 && width <= c.cachedWidth + 0.5 {
            return CGSize(width: c.cachedUsed, height: c.cachedHeight)
        }
        let h = ceil(view.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height)
        let lines = view.attributedText.boundingRect(with: CGSize(width: width, height: .greatestFiniteMagnitude), options: [.usesLineFragmentOrigin, .usesFontLeading], context: nil)
        c.cachedWidth = width
        c.cachedHeight = h
        c.cachedUsed = min(width, ceil(lines.width) + 2)
        return CGSize(width: c.cachedUsed, height: h)
    }
}
