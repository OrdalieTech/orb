import OrbKit
import SwiftUI
import UIKit

/// Consecutive paragraphs, headings, list items, quotes and rules of an answer as one native text:
/// selection runs across them, copies with formatting, and opens links natively.
struct Prose: Equatable {
    let blocks: [Block]
    var fontSize: CGFloat = Size.body

    static func holds(_ b: Block) -> Bool { ["p", "h", "li", "quote", "rule"].contains(b.type) }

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
        style.lineSpacing = fontSize >= 15 ? 4.5 : 3.5
        style.paragraphSpacing = fontSize >= 15 ? 10 : 8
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
        case "rule":
            out.append(NSAttributedString(string: String(repeating: "─", count: 14), attributes: [.paragraphStyle: style, .font: UIFont.mono(fontSize - 2), .foregroundColor: UIColor(Ink.rule)]))
            return
        case "h":
            style.paragraphSpacingBefore = max(before, 6)
            out.append(runs(b.spans, size: b.level <= 2 ? fontSize + 3 : fontSize + 1.5, weight: .bold, ink: ink, style: style))
        case "li":
            let width: CGFloat = b.mark == "·" ? 16 : 24
            style.headIndent = indent + width
            style.tabStops = [NSTextTab(textAlignment: .left, location: indent + width)]
            style.paragraphSpacing = 4.5
            let item = NSMutableAttributedString(string: b.mark + "\t", attributes: [.font: NativeFont.mono(fontSize, weight: .semibold), .foregroundColor: NativeColor(Ink.meta), .paragraphStyle: style])
            item.append(runs(b.spans, size: fontSize, weight: .regular, ink: ink, style: style))
            out.append(item)
        default:
            out.append(runs(b.spans, size: fontSize, weight: .regular, ink: ink, style: style))
        }
    }

    private static func runs(_ spans: [Span], size: CGFloat, weight: Font.Weight, ink: NativeColor, style: NSParagraphStyle) -> NSAttributedString {
        let out = NSMutableAttributedString()
        for s in spans {
            var a: [NSAttributedString.Key: Any] = [.font: NativeFont.mono(size, weight: s.b ? .semibold : weight), .foregroundColor: ink, .paragraphStyle: style]
            if s.i { a[.obliqueness] = 0.15 }
            if s.c { a[.foregroundColor] = NativeColor(Ink.mute); a[.backgroundColor] = NativeColor(Ink.raised) }
            if s.s { a[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
            if !s.h.isEmpty, let url = URL(string: s.h) { a[.link] = url }
            out.append(NSAttributedString(string: s.t, attributes: a))
        }
        return out
    }
}

extension Prose: UIViewRepresentable {
    final class Coordinator {
        var lastBlocks: [Block] = []
        var lastFontSize: CGFloat = 0
        var lastDark: Bool? = nil
        var cachedWidth: CGFloat = 0
        var cachedHeight: CGFloat = 0
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.isEditable = false
        view.isSelectable = true
        view.isScrollEnabled = false
        view.backgroundColor = .clear
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.linkTextAttributes = [.foregroundColor: UIColor(Ink.fg), .underlineStyle: NSUnderlineStyle.single.rawValue]
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        let c = context.coordinator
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
        if c.cachedWidth > 0 && abs(c.cachedWidth - width) < 0.5 {
            return CGSize(width: width, height: c.cachedHeight)
        }
        let h = ceil(view.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height)
        c.cachedWidth = width
        c.cachedHeight = h
        return CGSize(width: width, height: h)
    }
}
