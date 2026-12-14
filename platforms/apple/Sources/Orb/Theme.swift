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

/// Orb paper and matte black with inks from Steph Ango's Flexoki (https://stephango.com/flexoki).
enum Ink {
    static let bg = tone(0xECEAE3, 0x111211)
    static let fg = tone(0x1C1C19, 0xE5E3DD)
    static let mute = tone(0x403E3C, 0xCECDC3)
    static let meta = tone(0x575653, 0xA9A69E)
    static let rule = tone(0xD3CFC6, 0x403E3C)
    static let raised = tone(0xF6F5F0, 0x191A18)
    static let hover = tone(0xDDD9CF, 0x343331)
    static let recessed = tone(0xE3E0D8, 0x282726)
    static let active = tone(0x126558, 0x5ABDAC)
    static let rupture = tone(0xEB431E, 0xFF4E26)
    static let blue = tone(0x0044CC, 0x2968FF)
    /// Pending: something waits on you (a question, a sign-in, a plan running low).
    static let amber = tone(0x9D4310, 0xF9AE77)
    static let paper = Color(rgb: 0xFFFFFF)
    /// Lettering on the rupture red, in either mode.
    static let black = Color(rgb: 0x111211)

    /// Fixed dark terminal palette matching Android/Desktop.
    static let termBg = Color(rgb: 0x111211)
    static let termRaised = Color(rgb: 0x191A18)
    static let termFg = Color(rgb: 0xE5E3DD)
    static let termMeta = Color(rgb: 0xA9A69E)
    static let termRule = Color(rgb: 0x403E3C)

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

    /// A peer's hue, as the view assigns it (1 to 8; 0 = auto / ink): eight distinct
    /// matte Teenage Engineering encoder-cap tones apart from signal vermilion.
    static func hue(_ n: Int, fallback: Color = fg) -> Color {
        n > 0 ? huePalette[(n - 1) % huePalette.count] : fallback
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

enum Size {
    static let body: CGFloat = 15, small: CGFloat = 13, label: CGFloat = 12, title: CGFloat = 19
}

enum Metric {
    static let margin: CGFloat = 18
    static let duoMargin: CGFloat = 24
    static let paneRadius: CGFloat = 14
    static let cardRadius: CGFloat = 16
    static let softRadius: CGFloat = 8
    static let promptRadius: CGFloat = 22
}

extension Font {
    static func mono(_ size: CGFloat = Size.body, _ weight: Font.Weight = .regular) -> Font {
        .custom(monoName(weight), size: size)
    }
}

private func monoName(_ weight: Font.Weight) -> String {
    switch weight {
    case .medium: return "Iosevka-Term-Curly-Medium"
    case .semibold: return "Iosevka-Term-Curly-Semibold"
    case .bold: return "Iosevka-Term-Curly-Bold"
    default: return "Iosevka-Term-Curly"
    }
}

extension NativeFont {
    static func mono(_ size: CGFloat, weight: Font.Weight = .regular) -> NativeFont {
        NativeFont(name: monoName(weight), size: size) ?? .monospacedSystemFont(ofSize: size, weight: .regular)
    }
}

/// Clean section label in normal sentence case (never all-caps).
struct Caps: View {
    let text: String
    var color = Ink.meta
    init(_ text: String, color: Color = Ink.meta) { self.text = text; self.color = color }
    var body: some View { Text(text).font(.mono(Size.label, .semibold)).foregroundStyle(color) }
}

/// Live is a pulsing dot; waiting on someone is a solid amber one.
struct Dot: View {
    var color = Ink.amber
    var size: CGFloat = 7
    var pulse = false
    var square = false
    @State private var dim = false
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase

    private var animate: Bool { pulse && !still && phase == .active }

    var body: some View {
        Group {
            if square {
                Rectangle().fill(color)
            } else {
                Circle().fill(color)
            }
        }
        .frame(width: size, height: size)
        .opacity(animate && dim ? 0.28 : 1)
        .task(id: animate) {
            if animate {
                withAnimation(.easeInOut(duration: 0.75).repeatForever(autoreverses: true)) {
                    dim = true
                }
            } else {
                withAnimation(.linear(duration: 0.05)) {
                    dim = false
                }
            }
        }
    }
}

/// Compact 2x2 micro-matrix stepping clockwise in soft opacity phases (capped at 15 fps and paused
/// whenever the scene is inactive or Reduce Motion is enabled).
struct MatrixPulse: View {
    var color: Color
    var size: CGFloat = 8
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 15.0, paused: still || phase != .active)) { timeline in
            let step = (timeline.date.timeIntervalSinceReferenceDate * 3.33).truncatingRemainder(dividingBy: 4)
            Canvas { ctx, s in
                let gap = s.width * 0.14
                let cell = (s.width - gap) / 2
                let coords: [CGPoint] = [
                    CGPoint(x: 0, y: 0),
                    CGPoint(x: cell + gap, y: 0),
                    CGPoint(x: cell + gap, y: cell + gap),
                    CGPoint(x: 0, y: cell + gap),
                ]
                for (idx, pos) in coords.enumerated() {
                    let d = ((step - Double(idx)).truncatingRemainder(dividingBy: 4) + 4).truncatingRemainder(dividingBy: 4)
                    let alpha: Double = d < 1 ? (1 - 0.35 * d) : d < 2 ? (0.65 - 0.35 * (d - 1)) : 0.28
                    ctx.fill(Path(CGRect(origin: pos, size: CGSize(width: cell, height: cell))), with: .color(color.opacity(alpha)))
                }
            }
        }
        .frame(width: size, height: size)
    }
}

/// Where a session runs, as a square pip: ink for this iPhone, a paired device's hue, amber while
/// asking; steps as a 2x2 micro-matrix while working. Tabs, sidebar, rows, and prompt box share it.
struct WherePip: View {
    var hue: Int
    var live: Bool = false
    var asks: Bool = false
    var fallback: Color = Ink.mute
    var size: CGFloat = 7

    var body: some View {
        let color = asks ? Ink.amber : Ink.hue(hue, fallback: fallback)
        if live && !asks {
            MatrixPulse(color: color, size: size + 1)
        } else {
            Dot(color: color, size: size, square: true)
        }
    }
}

/// 4 staggered vertical micro-bars animating in a smooth harmonic wave (capped at 20 fps and
/// paused whenever inactive or Reduce Motion is enabled).
struct TelemetryLoader: View {
    var color: Color = Ink.fg
    var width: CGFloat = 14
    var height: CGFloat = 11

    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 20.0, paused: still || phase != .active)) { timeline in
            let t = timeline.date.timeIntervalSinceReferenceDate
            Canvas { ctx, size in
                let bars = 4
                let gap = max(size.width * 0.12, 1.25)
                let bw = max((size.width - gap * CGFloat(bars - 1)) / CGFloat(bars), 1)
                let rad = min(bw / 2, 1)
                for i in 0..<bars {
                    let phase = t * 4.2 - Double(i) * 0.75
                    let norm = 0.22 + 0.78 * (0.5 + 0.5 * sin(phase))
                    let bh = max(size.height * CGFloat(norm), 2)
                    let rect = CGRect(x: CGFloat(i) * (bw + gap), y: size.height - bh, width: bw, height: bh)
                    ctx.fill(Path(roundedRect: rect, cornerRadius: rad), with: .color(color.opacity(0.45 + 0.55 * norm)))
                }
            }
        }
        .frame(width: width, height: height)
    }
}

/// Quiet inline indicator while an agent works before text or tool rows stream in.
struct WorkingCue: View {
    var text: String = "working…"

    var body: some View {
        HStack(spacing: 8) {
            TelemetryLoader(color: Ink.fg, width: 14, height: 11)
            Text(text).font(.mono(Size.small)).foregroundStyle(Ink.mute).lineLimit(1)
        }
    }
}

/// Compact pill / chip matching Android Teenage Engineering styling.
struct OrbChip: View {
    enum Kind { case inverted, outline, quiet }
    let label: String
    var kind: Kind = .outline
    var warn = false

    var body: some View {
        let fg: Color = warn ? Ink.rupture : (kind == .inverted ? Ink.bg : (kind == .quiet ? Ink.mute : Ink.fg))
        let bg: Color = kind == .inverted ? Ink.fg : .clear
        let edge: Color = kind == .inverted ? Ink.fg : Ink.rule
        Text(label)
            .font(.mono(Size.label, kind == .inverted ? .semibold : .medium))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(bg, in: RoundedRectangle(cornerRadius: Metric.softRadius))
            .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(edge, lineWidth: 1))
    }
}

/// Crisp rectangular button matching Android's `Btn`.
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
                .font(.mono(Size.small, .semibold))
                .foregroundStyle(inverted ? onColor : color)
                .lineLimit(1)
                .padding(.horizontal, 13)
                .padding(.vertical, 7)
                .background(inverted ? color : .clear, in: RoundedRectangle(cornerRadius: Metric.softRadius))
                .overlay(RoundedRectangle(cornerRadius: Metric.softRadius).stroke(color, lineWidth: 1))
        }
        .buttonStyle(.plain)
    }
}

/// Subtle horizontal context gauge bar.
struct ContextGauge: View {
    let fraction: Double
    var warnAt: Double = 0.8
    var width: CGFloat = 34

    var body: some View {
        let clamped = min(max(fraction, 0), 1)
        let tint = clamped > warnAt ? Ink.rupture : Ink.fg
        ZStack(alignment: .leading) {
            RoundedRectangle(cornerRadius: 2).fill(Ink.rule)
            RoundedRectangle(cornerRadius: 2).fill(tint).frame(width: width * CGFloat(clamped))
        }
        .frame(width: width, height: 4)
    }
}

/// Banner shown when a remote peer is actively driving a turn on this iPhone.
struct PatternBlue: View {
    let stop: () -> Void
    var dismiss: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 10) {
            Dot(color: Ink.paper, size: 6, pulse: true)
            Text("peer acting on this device")
                .font(.mono(Size.small, .semibold))
                .foregroundStyle(Ink.paper)
                .lineLimit(1)
            Spacer(minLength: 0)
            Button("stop", action: stop)
                .font(.mono(Size.label, .bold))
                .foregroundStyle(Ink.blue)
                .padding(.horizontal, 10).padding(.vertical, 4)
                .background(Ink.paper, in: RoundedRectangle(cornerRadius: 4))
                .buttonStyle(.plain)
            if let dismiss {
                Button(action: dismiss) {
                    CloseIcon(color: Ink.paper.opacity(0.85), size: 12)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 8)
        .background(Ink.blue)
    }
}

extension View {
    /// Machined raised surface with hairline border, matching Android & Desktop.
    @ViewBuilder func surface(_ radius: CGFloat) -> some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        background(Ink.raised, in: shape)
            .overlay(shape.stroke(Ink.rule.opacity(0.8), lineWidth: 1))
    }

    /// Native iOS 26/27 Liquid Glass pill/circle surface for floating controls, with crisp opaque
    /// fallback under Reduce Transparency.
    @ViewBuilder func glassSurface<S: Shape>(in shape: S, interactive: Bool = true) -> some View {
        modifier(GlassSurfaceModifier(shape: shape, interactive: interactive))
    }
}

private struct GlassSurfaceModifier<S: Shape>: ViewModifier {
    @Environment(\.accessibilityReduceTransparency) private var opaque
    let shape: S
    let interactive: Bool

    func body(content: Content) -> some View {
        #if compiler(>=6.2)
        if #available(iOS 26, *), !opaque {
            if interactive {
                content.glassEffect(.regular.tint(Ink.raised.opacity(0.45)).interactive(), in: shape)
            } else {
                content.glassEffect(.regular.tint(Ink.raised.opacity(0.45)), in: shape)
            }
        } else {
            content
                .background(Ink.raised.opacity(0.96), in: shape)
                .overlay(shape.stroke(Ink.rule.opacity(0.85), lineWidth: 1))
                .shadow(color: .black.opacity(0.08), radius: 8, y: 2)
        }
        #else
        content
            .background(Ink.raised.opacity(0.96), in: shape)
            .overlay(shape.stroke(Ink.rule.opacity(0.85), lineWidth: 1))
            .shadow(color: .black.opacity(0.08), radius: 8, y: 2)
        #endif
    }
}

/// A crisp 1-physical-pixel hairline separates regions, never words.
struct Rule: View {
    @Environment(\.displayScale) private var scale
    var color: Color = Ink.rule.opacity(0.75)
    var body: some View { Rectangle().fill(color).frame(height: 1 / max(scale, 1)) }
}

/// Vertical 1-physical-pixel hairline between split panes.
struct VerticalRule: View {
    @Environment(\.displayScale) private var scale
    var color: Color = Ink.rule.opacity(0.75)
    var body: some View { Rectangle().fill(color).frame(width: 1 / max(scale, 1)) }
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

/// Clean path helper without duplicating `namedTitle` (lives in OrbKit).

extension Int64 {
    /// A time in milliseconds as compact relative age: "now", "12m", "3h", "Tue", "4 Oct".
    var ago: String {
        guard self > 0 else { return "" }
        let s = Date.now.timeIntervalSince(Date(timeIntervalSince1970: Double(self) / 1000))
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(Int(s / 60))m"
        case ..<86400: return "\(Int(s / 3600))h"
        case ..<(6 * 86400): return Date(timeIntervalSince1970: Double(self) / 1000).formatted(.dateTime.weekday())
        default: return Date(timeIntervalSince1970: Double(self) / 1000).formatted(.dateTime.day().month())
        }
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
}
