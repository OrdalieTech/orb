import CoreText
import OrbKit
import SwiftUI
import UIKit

typealias NativeColor = UIColor
typealias NativeFont = UIFont
typealias NativeImage = UIImage
typealias Tab = OrbKit.Tab

/// Hardware model identifier (e.g. "iPhone19,4" on iPhone Duo).
private let hardwareModel: String = {
    var sys = utsname()
    uname(&sys)
    return withUnsafePointer(to: &sys.machine) {
        $0.withMemoryRebound(to: CChar.self, capacity: Int(_SYS_NAMELEN)) {
            String(cString: $0)
        }
    }
}()

/// Cached device label resolved once per process; iOS runs a full standalone local Orb instance
/// with embedded ARM64 Alpine Linux (iSH), so local conversations start right here on the iPhone.
@MainActor let device: String = {
    if Orb.demoScene != nil {
        return UIDevice.current.userInterfaceIdiom == .pad ? "iPad Pro" : "iPhone"
    }
    let n = UIDevice.current.name.trimmingCharacters(in: .whitespacesAndNewlines)
    if (n.isEmpty || n == "iPhone") && hardwareModel == "iPhone19,4" {
        return "iPhone Duo"
    }
    return n.isEmpty ? "this iPhone" : n
}()

let local = true

/// The tokens of docs/DESIGN.md. Dark is the default; light is neutral aluminium grey.
enum Ink {
    static let side = tone(0xDADAD8, 0x0A0B0A)
    static let panel = tone(0xE7E7E5, 0x121312)
    static let raised = tone(0xF3F3F2, 0x191A18)
    static let recessed = tone(0xDCDCDA, 0x1F201D)
    static let sunk = tone(0xCDCDCA, 0x2A2B27)
    static let track = tone(0xC2C2BF, 0x34352F)
    static let fg = tone(0x111111, 0xE8E6E0)
    static let mute = tone(0x333333, 0xC9C7BF)
    static let meta = tone(0x4F4F4D, 0xA5A29A)
    static let faint = tone(0x686866, 0x85827B)
    static let rupture = tone(0xEC401A, 0xFF4E26)
    static let ruptureInk = tone(0xB8300F, 0xFF4E26)
    static let crimson = tone(0xA52D12, 0xC73D1E)
    /// Failure text on panes: crimson where it reads at 4.5:1, rupture on the dark panes.
    static let failInk = tone(0xA52D12, 0xFF4E26)
    static let amber = tone(0xB5480C, 0xF9AE77)
    static let onAmber = tone(0xFFFFFF, 0x101110)
    static let active = tone(0x0F6B5C, 0x5ABDAC)
    static let plus = tone(0x1E7E5B, 0x5CC48F)
    static let minus = tone(0xB23A1E, 0xFF7A5C)
    /// What floats over content (composer, running pill, toasts): one fill step brighter than the
    /// pane under it, `raised` in light and `recessed` in dark, with no shadow.
    static let float = tone(0xF3F3F2, 0x1F201D)
    /// Keys and fields drawn on `side`: recessed is too close to side in the light theme.
    static let onSide = tone(0xCDCDCA, 0x1F201D)
    /// Settings: the sheet's own fill, each row a step further (`raised` in light, `recessed` in
    /// dark) and keys on the row a step past that.
    static let settingsPage = tone(0xEDEDEB, 0x1C1D1B)
    static let settingsRow = tone(0xF3F3F2, 0x1F201D)
    static let settingsKey = tone(0xDCDCDA, 0x2A2B27)
    /// The assistant's words: a step darker than the pane in light (`recessed`), a step lighter in
    /// dark (`raised`), never brighter than the pane in light; inline code a step further.
    static let bubble = tone(0xDCDCDA, 0x191A18)
    static let bubbleCode = tone(0xCDCDCA, 0x1F201D)

    /// Older names: the main pane and the faint line under drawn values.
    static let bg = panel
    static let rule = track
    static let blue = tone(0x2563BE, 0x5B9BE6)
    static let paper = Color(rgb: 0xFFFFFF)
    static let black = Color(rgb: 0x111211)

    /// The terminal stays dark in both themes.
    static let termBg = Color(rgb: 0x0A0B0A)
    static let termRaised = Color(rgb: 0x191A18)
    static let termKey = Color(rgb: 0x1F201D)
    static let termFg = Color(rgb: 0xE8E6E0)
    static let termMeta = Color(rgb: 0xA5A29A)
    static let termRule = Color(rgb: 0x34352F)

    static let hueNames = ["Cobalt", "Emerald", "Amber", "Violet", "Cyan", "Magenta", "Tangerine", "Lime"]

    private static let huePalette: [Color] = [
        tone(0x2563BE, 0x5B9BE6),
        tone(0x1E7E5B, 0x3DBB86),
        tone(0xB27219, 0xDDA43B),
        tone(0x6D4BB8, 0xA78BE8),
        tone(0x177B8F, 0x45BED4),
        tone(0xAD3A72, 0xDC6EA3),
        tone(0xBF5A2B, 0xE48554),
        tone(0x657D1E, 0xA5CA42),
    ]

    /// A peer's hue, as the view assigns it (1 to 8; 0 = this device, drawn in fg).
    static func hue(_ n: Int, fallback: Color = fg) -> Color {
        n > 0 ? huePalette[(n - 1) % huePalette.count] : fallback
    }

    /// Dial arcs: fg below 50%, amber from 50%, rupture from 70%.
    static func dial(_ share: Double) -> Color {
        share >= 0.7 ? rupture : (share >= 0.5 ? amber : fg)
    }

    /// Plan orbits: fg below 50% used, amber from 50%, rupture from 90%.
    static func plan(_ used: Double) -> Color {
        used >= 0.9 ? rupture : (used >= 0.5 ? amber : fg)
    }

    private static func tone(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(rgb: dark) : UIColor(rgb: light) })
    }
}

extension Orb {
    /// The colour a machine's conversations are told apart by.
    func hue(_ machine: String, fallback: Color = Ink.fg) -> Color {
        Ink.hue(self.machine(machine)?.hue ?? 0, fallback: fallback)
    }

    func hueIndex(_ machine: String) -> Int {
        self.machine(machine)?.hue ?? 0
    }
}

extension NativeColor {
    convenience init(rgb: UInt32) {
        self.init(red: CGFloat(rgb >> 16 & 0xFF) / 255, green: CGFloat(rgb >> 8 & 0xFF) / 255, blue: CGFloat(rgb & 0xFF) / 255, alpha: 1)
    }
}

extension Color {
    init(rgb: UInt32) {
        self.init(.sRGB, red: Double(rgb >> 16 & 0xFF) / 255, green: Double(rgb >> 8 & 0xFF) / 255, blue: Double(rgb & 0xFF) / 255)
    }
}

extension Image {
    init(native: NativeImage) {
        self.init(uiImage: native)
    }
}

/// Phone sizes (DESIGN: desktop sizes plus 1 to 2 for reading and UI text); wide layouts read
/// `duo.bodySize`, `duo.uiSize` and friends instead.
enum Size {
    static let body: CGFloat = 14, small: CGFloat = 12.5, label: CGFloat = 12, title: CGFloat = 15
}

enum Metric {
    static let margin: CGFloat = 16
    static let duoMargin: CGFloat = 24
    /// Stamps and keys.
    static let radius: CGFloat = 2
    /// Rows, chips, code, buttons, the running pill and the send button.
    static let row: CGFloat = 4
    /// Message bubbles and choices.
    static let bubble: CGFloat = 6
    /// The composer.
    static let composer: CGFloat = 6
    static let paneRadius: CGFloat = 4
    /// Grouped settings rows and cards, rounded as iOS rounds its grouped lists.
    static let group: CGFloat = 12
    static let cardRadius: CGFloat = 6
    static let softRadius: CGFloat = 4
    static let promptRadius: CGFloat = 6
    /// Filled rows stack with this gap; the pane colour showing through it is the separator.
    static let gap: CGFloat = 2
    static let sidebarWidth: CGFloat = 272
    /// The centred reading column.
    static let column: CGFloat = 740
}

/// Easing curves of the motion spec. No bounce, no overshoot.
enum Motion {
    static func out(_ seconds: Double) -> Animation { .timingCurve(0.23, 1, 0.32, 1, duration: seconds) }
    static func inOut(_ seconds: Double) -> Animation { .timingCurve(0.77, 0, 0.175, 1, duration: seconds) }
    static func drawer(_ seconds: Double) -> Animation { .timingCurve(0.32, 0.72, 0, 1, duration: seconds) }
    static func easeIn(_ seconds: Double) -> Animation { .timingCurve(0.55, 0, 1, 0.45, duration: seconds) }

    /// Cubic-bezier evaluation for instruments that ease values frame by frame.
    static func outValue(_ t: Double) -> Double { bezier(t, 0.23, 1, 0.32, 1) }

    private static func bezier(_ x: Double, _ x1: Double, _ y1: Double, _ x2: Double, _ y2: Double) -> Double {
        if x <= 0 { return 0 }
        if x >= 1 { return 1 }
        func sample(_ t: Double, _ a1: Double, _ a2: Double) -> Double {
            let u = 1 - t
            return 3 * u * u * t * a1 + 3 * u * t * t * a2 + t * t * t
        }
        var lo = 0.0, hi = 1.0, t = x
        for _ in 0..<24 {
            let v = sample(t, x1, x2)
            if abs(v - x) < 1e-5 { break }
            if v < x { lo = t } else { hi = t }
            t = (lo + hi) / 2
        }
        return sample(t, y1, y2)
    }
}

/// Registers the faces build.sh copies into the bundle but does not list under UIAppFonts:
/// Term Curly Light and Thin, and the three Orb Sans weights. Registering one twice is harmless.
enum Fonts {
    static func register() {
        for name in ["iosevka_light", "iosevka_thin", "orb_sans_regular", "orb_sans_medium", "orb_sans_semibold"] {
            guard let url = Bundle.main.url(forResource: name, withExtension: "ttf") else { continue }
            _ = CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        }
    }
}

extension Font {
    /// The machine voice, Iosevka Term Curly: code, commands, paths, step lines, numbers, keys.
    static func mono(_ size: CGFloat = Size.body, _ weight: Font.Weight = .regular) -> Font {
        .custom(monoName(weight), size: max(size, 12))
    }

    /// The human voice, Orb Sans: prose, titles, messages, labels, buttons.
    static func sans(_ size: CGFloat = Size.body, _ weight: Font.Weight = .regular) -> Font {
        .custom(sansName(weight), size: max(size, 12))
    }

    /// Term Curly Light, for numerals in headers, rows and pills.
    static func numerals(_ size: CGFloat) -> Font { .mono(size, .light) }

    /// The platform's serif CJK face at its heaviest weight, for kanji.
    static func kanji(_ size: CGFloat) -> Font {
        .custom("HiraMinProN-W6", fixedSize: size)
    }
}

private func monoName(_ weight: Font.Weight) -> String {
    switch weight {
    case .ultraLight, .thin: return "Iosevka-Term-Curly-Thin"
    case .light: return "Iosevka-Term-Curly-Light"
    case .medium: return "Iosevka-Term-Curly-Medium"
    case .semibold: return "Iosevka-Term-Curly-Semibold"
    case .bold, .heavy, .black: return "Iosevka-Term-Curly-Bold"
    default: return "Iosevka-Term-Curly"
    }
}

private func sansName(_ weight: Font.Weight) -> String {
    switch weight {
    case .medium: return "Orb-Sans-Medium"
    case .semibold, .bold, .heavy, .black: return "Orb-Sans-Semibold"
    default: return "Orb-Sans"
    }
}

extension NativeFont {
    static func mono(_ size: CGFloat, weight: Font.Weight = .regular) -> NativeFont {
        NativeFont(name: monoName(weight), size: size) ?? .monospacedSystemFont(ofSize: size, weight: .regular)
    }

    static func sans(_ size: CGFloat, weight: Font.Weight = .regular) -> NativeFont {
        NativeFont(name: sansName(weight), size: size) ?? .systemFont(ofSize: size)
    }
}

/// Kanji squeezed horizontally to 80%, its layout width squeezed with it.
struct Kanji: View {
    let text: String
    var size: CGFloat = 34
    var color: Color = Ink.fg

    var body: some View {
        Text(text)
            .font(.kanji(size))
            .foregroundStyle(color)
            .lineLimit(1)
            .fixedSize()
            .scaleEffect(x: 0.8, y: 1, anchor: .leading)
            .padding(.trailing, -0.2 * size * CGFloat(text.count))
            .accessibilityHidden(true)
    }
}

/// Title card: kanji with its plain sentence-case word beside it, baseline aligned.
struct TitleCard: View {
    let kanji: String
    let word: String
    var size: CGFloat = 34
    var wordSize: CGFloat = 16
    var wordColor: Color = Ink.fg
    var wordWeight: Font.Weight = .semibold
    var kanjiColor: Color = Ink.fg

    var body: some View {
        HStack(alignment: .lastTextBaseline, spacing: 14) {
            Kanji(text: kanji, size: size, color: kanjiColor)
            Text(word).font(.sans(wordSize, wordWeight)).foregroundStyle(wordColor).lineLimit(1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(word)
    }
}

/// How a conversation stands, as the view says it (home.entries[].state), plus 承認.
enum StampKind: String, Hashable {
    case asking, working, failed, done, idle, approved

    init(state: String) {
        self = StampKind(rawValue: state) ?? .idle
    }

    var word: String {
        switch self {
        case .asking: return "needs you"
        case .working: return "working"
        case .failed: return "failed"
        case .done: return "done"
        case .idle: return "idle"
        case .approved: return "approved"
        }
    }
}

/// Kanji on a filled 2px-radius block, 20 tall: 作業中 amber, 問 rupture, 失敗 crimson, 承認
/// active, 完了 and 待機 quiet on sunk. Stamps live in the running pill, an opened step list (承認
/// on a passing test run, 失敗 on a failed step) and the question takeover; never in a collapsed
/// work line, and never in front of a conversation in any list or chip.
struct Stamp: View {
    let kind: StampKind
    var height: CGFloat = 20

    private var label: String {
        switch kind {
        case .asking: return "問"
        case .working: return "作業中"
        case .failed: return "失敗"
        case .done: return "完了"
        case .idle: return "待機"
        case .approved: return "承認"
        }
    }

    private var fill: Color {
        switch kind {
        case .asking: return Ink.rupture
        case .working: return Ink.amber
        case .failed: return Ink.crimson
        case .approved: return Ink.active
        case .done, .idle: return Ink.sunk
        }
    }

    private var ink: Color {
        switch kind {
        case .asking, .failed: return .white
        case .working: return Ink.onAmber
        case .approved: return Ink.panel
        case .done, .idle: return Ink.meta
        }
    }

    var body: some View {
        Text(label)
            .font(.kanji(height * 0.6))
            .foregroundStyle(ink)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 4)
            .frame(minWidth: height, minHeight: height)
            .background(fill, in: RoundedRectangle(cornerRadius: Metric.radius))
            .accessibilityLabel(kind.word)
    }
}

/// A device: an 8px square turned 45°, filled with its hue; this device draws in fg. No number.
struct Diamond: View {
    var color: Color = Ink.fg
    var size: CGFloat = 8

    var body: some View {
        Rectangle()
            .fill(color)
            .frame(width: size / 1.4142, height: size / 1.4142)
            .rotationEffect(.degrees(45))
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

/// A key glyph in Term Curly on a 20px radius-2 block.
struct KeyCap: View {
    let glyph: String
    var onSide = false
    var fill: Color? = nil
    var ink: Color = Ink.meta

    var body: some View {
        Text(glyph)
            .font(.mono(12, .semibold))
            .foregroundStyle(ink)
            .lineLimit(1)
            .fixedSize()
            .padding(.horizontal, 5)
            .frame(minWidth: 20, minHeight: 20)
            .background(fill ?? (onSide ? Ink.onSide : Ink.recessed), in: RoundedRectangle(cornerRadius: Metric.radius))
    }
}

/// A key and what it does: `⏎ open`.
struct KeyHint: View {
    let glyph: String
    let label: String
    var onSide = false

    var body: some View {
        HStack(spacing: 7) {
            KeyCap(glyph: glyph, onSide: onSide)
            Text(label).font(.sans(12.5)).foregroundStyle(Ink.faint).lineLimit(1)
        }
    }
}

/// Presses scale to 0.97 for 100 ms; reduced motion keeps them still.
struct PressStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var still

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed && !still ? 0.97 : 1)
            .animation(still ? nil : Motion.out(0.1), value: configuration.isPressed)
    }
}

extension ButtonStyle where Self == PressStyle {
    static var press: PressStyle { PressStyle() }
}

/// A plain lowercase label in the human voice: never uppercase, never letter-spaced, never under 12.
struct Caps: View {
    let text: String
    var color = Ink.meta
    init(_ text: String, color: Color = Ink.meta) { self.text = text; self.color = color }
    var body: some View { Text(text).font(.sans(12.5)).foregroundStyle(color) }
}

/// A small mark. `pulse` is kept for callers but no longer animates: a mark is still.
struct Dot: View {
    var color = Ink.amber
    var size: CGFloat = 7
    var pulse = false
    var square = false

    var body: some View {
        Group {
            if square {
                Rectangle().fill(color)
            } else {
                Circle().fill(color)
            }
        }
        .frame(width: size, height: size)
    }
}

/// Where a session runs, as a device diamond; asking and working show as text elsewhere.
struct WherePip: View {
    var hue: Int
    var live: Bool = false
    var asks: Bool = false
    var fallback: Color = Ink.fg
    var size: CGFloat = 8

    var body: some View {
        Diamond(color: Ink.hue(hue, fallback: fallback), size: size)
    }
}

/// Loading, as plain text: a drawn loader would be a line without a value.
struct TelemetryLoader: View {
    var color: Color = Ink.faint
    var width: CGFloat = 14
    var height: CGFloat = 11

    var body: some View {
        Text("…").font(.mono(12)).foregroundStyle(Ink.faint).frame(minWidth: width, minHeight: height)
    }
}

/// Quiet inline note while an agent works before text or steps stream in.
struct WorkingCue: View {
    var text: String = "Working…"

    var body: some View {
        Text(text).font(.sans(13.5)).foregroundStyle(Ink.meta).lineLimit(1)
    }
}

/// A choice among a few: the chosen one on sunk, the others on raised. No outlines.
struct OrbChip: View {
    enum Kind { case inverted, outline, quiet }
    let label: String
    var kind: Kind = .outline
    var warn = false

    var body: some View {
        let fg: Color = warn ? Ink.ruptureInk : (kind == .inverted ? Ink.fg : Ink.mute)
        let bg: Color = kind == .inverted ? Ink.sunk : (kind == .outline ? Ink.raised : .clear)
        Text(label)
            .font(.sans(13, kind == .inverted ? .semibold : .regular))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, 10)
            .frame(minHeight: 30)
            .background(bg, in: RoundedRectangle(cornerRadius: Metric.row))
    }
}

/// A filled button: primary on sunk with fg text, others on raised. No outlines, no slabs.
struct OrbButton: View {
    let label: String
    var inverted = false
    var color = Ink.fg
    var onColor = Ink.bg
    let action: () -> Void

    var body: some View {
        Button {
            haptic(.light)
            action()
        } label: {
            Text(label)
                .font(.sans(14, inverted ? .semibold : .medium))
                .foregroundStyle(color == Ink.fg ? (inverted ? Ink.fg : Ink.mute) : (color == Ink.rupture ? Ink.ruptureInk : color))
                .lineLimit(1)
                .padding(.horizontal, 12)
                .frame(minHeight: 36)
                .background(inverted ? Ink.sunk : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
                .contentShape(Rectangle())
        }
        .buttonStyle(.press)
    }
}

/// Share of the context window in use, as the small dial.
struct ContextGauge: View {
    let fraction: Double
    var warnAt: Double = 0.8
    var width: CGFloat = 16

    var body: some View {
        ContextDial(value: fraction > 0 ? fraction : nil, size: max(15, min(width, 18)))
    }
}

/// A peer is driving a turn on this device: a raised row with the peer colour as a touch.
struct PatternBlue: View {
    let stop: () -> Void
    var dismiss: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 10) {
            Diamond(color: Ink.blue, size: 8)
            Text("A peer is acting on this device")
                .font(.sans(13.5))
                .foregroundStyle(Ink.mute)
                .lineLimit(1)
            Spacer(minLength: 0)
            Button(action: stop) {
                HStack(spacing: 7) {
                    KeyCap(glyph: "esc")
                    Text("stop").font(.sans(12.5)).foregroundStyle(Ink.faint)
                }
                .frame(minHeight: 36)
                .contentShape(Rectangle())
            }
            .buttonStyle(.press)
            if let dismiss {
                Button(action: dismiss) {
                    CloseIcon(color: Ink.meta, size: 11)
                        .frame(width: 32, height: 32)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.press)
                .accessibilityLabel("Hide")
            }
        }
        .padding(.horizontal, 12)
        .frame(minHeight: 40)
        .background(Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
    }
}

extension View {
    /// A raised fill: depth from tone, never from a line.
    func surface(_ radius: CGFloat = Metric.row) -> some View {
        background(Ink.raised, in: RoundedRectangle(cornerRadius: radius, style: .continuous))
    }

    /// A filled row in a stack of filled rows.
    func filledRow(_ selected: Bool = false) -> some View {
        background(selected ? Ink.sunk : Ink.raised, in: RoundedRectangle(cornerRadius: Metric.row))
    }

    /// Something that floats over content: one fill step up from the pane, flat, no shadow.
    func floating(_ radius: CGFloat = Metric.composer) -> some View {
        background(Ink.float, in: RoundedRectangle(cornerRadius: radius))
    }

    /// Floating controls take their own shape, on the floating fill.
    func glassSurface<S: Shape>(in shape: S) -> some View {
        background(Ink.float, in: shape)
    }
}

/// Regions are separated by tone and a 2px gap, never by a line: a rule is that gap.
struct Rule: View {
    var color: Color = .clear
    var body: some View { Color.clear.frame(height: Metric.gap) }
}

/// Panes sit side by side without a seam.
struct VerticalRule: View {
    var color: Color = .clear
    var body: some View { Color.clear.frame(width: 0) }
}

@MainActor private let lightImpact = UIImpactFeedbackGenerator(style: .light)
@MainActor private let mediumImpact = UIImpactFeedbackGenerator(style: .medium)
@MainActor private let selectionFeedback = UISelectionFeedbackGenerator()

@MainActor func haptic(_ style: UIImpactFeedbackGenerator.FeedbackStyle = .light) {
    switch style {
    case .medium: mediumImpact.impactOccurred()
    case .light: lightImpact.impactOccurred()
    default: UIImpactFeedbackGenerator(style: style).impactOccurred()
    }
}

@MainActor func selectionHaptic() {
    selectionFeedback.selectionChanged()
}

@MainActor func copy(_ text: String) {
    UIPasteboard.general.string = text
}

@MainActor func paste() -> String {
    UIPasteboard.general.string ?? ""
}

/// Parts of a line that are non-empty, joined by middle dots: "mac · orb · 3h".
func dotted(_ parts: String...) -> String { parts.filter { !$0.isEmpty }.joined(separator: " · ") }

/// A folder's last component, "" for none.
func base(_ path: String) -> String { (path as NSString).lastPathComponent }

/// Friendly path display with home shortened to ~.
func tidyPath(_ path: String) -> String {
    if path.isEmpty { return "" }
    if let range = path.range(of: #"/Documents/workspace"#, options: .regularExpression) {
        let rest = String(path[range.upperBound...])
        return rest.isEmpty ? "/workspace" : "/workspace" + rest
    }
    return path.replacingOccurrences(of: #"^/(Users|home)/[^/]+"#, with: "~", options: .regularExpression)
}

/// Two digits.
func pad2(_ n: Int) -> String { n < 10 ? "0\(n)" : "\(n)" }

/// A duration in ms as `mm:ss` under an hour and `h:mm:ss` above.
func clock(_ ms: Int64) -> String {
    let s = Int(max(0, ms) / 1000)
    let h = s / 3600, m = (s % 3600) / 60, sec = s % 60
    return h > 0 ? "\(h):\(pad2(m)):\(pad2(sec))" : "\(pad2(m)):\(pad2(sec))"
}

/// A step's duration in ms: seconds under a minute ("0.2s", "11.4s"), else `mm:ss` or `h:mm:ss`.
func seconds(_ ms: Int64) -> String {
    ms < 60_000 ? String(format: "%.1fs", Double(max(0, ms)) / 1000) : clock(ms)
}

/// Dollars with cents: "$1.84".
func dollars(_ cost: Double) -> String {
    String(format: "$%.2f", cost)
}

/// A share 0...1 as a whole percent: "42%".
func percent(_ share: Double) -> String {
    "\(Int((min(max(share, 0), 1) * 100).rounded()))%"
}

/// Now in Unix ms.
func nowMillis() -> Int64 { Int64(Date.now.timeIntervalSince1970 * 1000) }

/// The sentence-case time label a row of the activity list falls under.
/// A row's date label in the lists, by its latest activity in local time: `Today` (where a working
/// conversation always falls), `Yesterday`, `Last 7 days`, `Last 30 days`, then the month
/// (`November`, with the year when it is not this one).
func timeGroup(_ ms: Int64, live: Bool, now: Date = .now) -> String {
    if live { return "Today" }
    guard ms > 0 else { return "Earlier" }
    let cal = Calendar.current
    let d = Date(timeIntervalSince1970: Double(ms) / 1000)
    if cal.isDate(d, inSameDayAs: now) { return "Today" }
    let days = cal.dateComponents([.day], from: cal.startOfDay(for: d), to: cal.startOfDay(for: now)).day ?? 0
    if days == 1 { return "Yesterday" }
    if days < 7 { return "Last 7 days" }
    if days < 30 { return "Last 30 days" }
    let month = monthNames[cal.component(.month, from: d) - 1]
    let year = cal.component(.year, from: d)
    return year == cal.component(.year, from: now) ? month : "\(month) \(year)"
}

/// Month names in English, as the rest of the interface speaks.
private let monthNames = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"]

/// Consecutive rows under one date label; a label starts wherever the label changes.
func dateSections(_ rows: [Entry]) -> [(label: String, rows: [Entry])] {
    var out: [(label: String, rows: [Entry])] = []
    for e in rows {
        let label = timeGroup(e.modified, live: e.state == "working" || e.state == "asking")
        if let last = out.last, last.label == label {
            out[out.count - 1].rows.append(e)
        } else {
            out.append((label, [e]))
        }
    }
    return out
}

/// A date label over its rows: caption size, `faint`, no line or fill, 14 above each but the first.
struct DateLabel: View {
    let text: String
    let first: Bool

    var body: some View {
        Text(text)
            .font(.sans(12.5))
            .foregroundStyle(Ink.faint)
            .padding(.horizontal, 8)
            .padding(.top, first ? 2 : 14)
            .padding(.bottom, 4)
            .accessibilityAddTraits(.isHeader)
    }
}

extension Int64 {
    /// A time in ms as an age: "now", "2m", "1h", "6h", "2d"; "" when unknown (0).
    var ago: String {
        guard self > 0 else { return "" }
        let s = Date.now.timeIntervalSince(Date(timeIntervalSince1970: Double(self) / 1000))
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(Int(s / 60))m"
        case ..<86400: return "\(Int(s / 3600))h"
        default: return "\(Int(s / 86400))d"
        }
    }

    /// Time left until a reset as `hh:mm`, "" when unknown.
    var countdown: String {
        guard self > 0 else { return "" }
        let left = Int(Swift.max(0, Double(self) / 1000 - Date.now.timeIntervalSince1970))
        return "\(pad2(left / 3600)):\(pad2((left % 3600) / 60))"
    }

    /// Compact reset clock for quota windows.
    var resetClock: String {
        guard self > 0 else { return "" }
        let d = Date(timeIntervalSince1970: Double(self) / 1000)
        let hours = d.timeIntervalSinceNow / 3600
        if hours < 20 { return d.formatted(.dateTime.hour().minute()) }
        if hours < 6 * 24 { return d.formatted(.dateTime.weekday().hour().minute()) }
        return d.formatted(.dateTime.day().month())
    }

    /// When a window resets, as a plain sentence: "resets in 3 h 42 min, at 22:24" or
    /// "resets Thursday at 09:00".
    var resetSentence: String {
        guard self > 0 else { return "" }
        let d = Date(timeIntervalSince1970: Double(self) / 1000)
        let left = Swift.max(0, Int(d.timeIntervalSinceNow))
        let parts = Calendar.current.dateComponents([.hour, .minute], from: d)
        let at = "\(pad2(parts.hour ?? 0)):\(pad2(parts.minute ?? 0))"
        if left < 86400 {
            let h = left / 3600, m = (left % 3600) / 60
            let span = h > 0 ? "\(h) h \(m) min" : "\(m) min"
            return "resets in \(span), at \(at)"
        }
        return "resets \(d.formatted(.dateTime.weekday(.wide))) at \(at)"
    }

    /// "read 2 min ago", "" when unknown.
    var readAgo: String {
        guard self > 0 else { return "" }
        let s = Int(Swift.max(0, Date.now.timeIntervalSince1970 - Double(self) / 1000))
        if s < 60 { return "read just now" }
        if s < 3600 { return "read \(s / 60) min ago" }
        if s < 86400 { return "read \(s / 3600) h ago" }
        return "read \(s / 86400) d ago"
    }
}
