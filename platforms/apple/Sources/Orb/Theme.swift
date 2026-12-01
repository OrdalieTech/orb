import SwiftUI
import UIKit
typealias NativeColor = UIColor
typealias NativeFont = UIFont
typealias NativeImage = UIImage

/// What the app calls the device it runs on, and whether its conversations can run on it: an
/// iPhone runs no Orb of its own yet, and starts them on the machines it is paired with.
let device = "this iPhone", local = false

/// Ordalie tokens, as on Android (ui/Theme.kt), Desktop and Web: pure teenage engineering
/// (OP-1 field aluminum light & OP-XY matte-black dark) × Evangelion NERV.
enum Ink {
    static let bg = tone(0xECEAE3, 0x111211)
    static let fg = tone(0x1C1C19, 0xE5E3DD)
    static let mute = tone(0x575650, 0xA19F98)
    static let meta = tone(0x7F7D76, 0x73726C)
    static let rule = tone(0xD3CFC6, 0x2B2D29)
    static let raised = tone(0xF6F5F0, 0x191A18)
    static let hover = tone(0xDDD9CF, 0x232522)
    static let recessed = tone(0xE3E0D8, 0x0D0E0D)
    static let rupture = tone(0xEB431E, 0xFF4E26)
    static let blue = tone(0x0044CC, 0x2968FF)
    static let paper = Color(rgb: 0xFFFFFF)

    static let hueNames = ["Cobalt", "Emerald", "Amber", "Violet", "Cyan", "Magenta", "Tangerine", "Lime"]

    /// A peer's hue, as the view assigns it (1 to 8; 0 = auto / ink): eight distinct
    /// matte Teenage Engineering encoder-cap tones apart from signal vermilion.
    static func hue(_ n: Int) -> Color {
        let tones: [(UInt32, UInt32)] = [
            (0x2563BE, 0x5B9BE6),
            (0x1E7E5B, 0x3DBB86),
            (0xB27219, 0xDDA43B),
            (0x6D4BB8, 0xA78BE8),
            (0x177B8F, 0x45BED4),
            (0xAD3A72, 0xDC6EA3),
            (0xBF5A2B, 0xE48554),
            (0x657D1E, 0xA5CA42),
        ]
        return n > 0 ? tone(tones[(n - 1) % tones.count].0, tones[(n - 1) % tones.count].1) : fg
    }

    private static func tone(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(rgb: dark) : UIColor(rgb: light) })
    }
}

extension Orb {
    /// The colour a machine's conversations are told apart by.
    func hue(_ machine: String) -> Color { Ink.hue(self.machine(machine)?.hue ?? 0) }
}

extension NativeColor {
    convenience init(rgb: UInt32) {
        self.init(red: CGFloat(rgb >> 16 & 0xFF) / 255, green: CGFloat(rgb >> 8 & 0xFF) / 255, blue: CGFloat(rgb & 0xFF) / 255, alpha: 1)
    }
}

extension Color {
    init(rgb: UInt32) { self.init(.sRGB, red: Double(rgb >> 16 & 0xFF) / 255, green: Double(rgb >> 8 & 0xFF) / 255, blue: Double(rgb & 0xFF) / 255) }
}

extension Image {
    init(native: NativeImage) {
        self.init(uiImage: native)
    }
}

/// One scale: body 16 · small 13 · label 11.
enum Size {
    static let body: CGFloat = 16, small: CGFloat = 13, label: CGFloat = 11
}

extension Font {
    /// Ubuntu Sans Mono, variable, so its weights are real (Orb.app carries it; run from a checkout,
    /// the system's face stands in).
    static func mono(_ size: CGFloat = Size.body, _ weight: Font.Weight = .regular) -> Font {
        .custom("Ubuntu Sans Mono", size: size).weight(weight)
    }
}

extension NativeFont {
    static func mono(_ size: CGFloat) -> NativeFont {
        NativeFont(name: "Ubuntu Sans Mono", size: size) ?? .monospacedSystemFont(ofSize: size, weight: .regular)
    }
}

/// A clean section label in normal case, matching Web and Desktop.
struct Caps: View {
    let text: String
    var color = Ink.meta
    init(_ text: String, color: Color = Ink.meta) { self.text = text; self.color = color }
    var body: some View { Text(text).font(.mono(Size.small, .semibold)).foregroundStyle(color) }
}

/// The EVA title card: Ubuntu Sans Mono Bold stretched 1.9 times as tall. Reserved for events and identities.
struct Stretch: View {
    let text: String
    var height: CGFloat = 28
    var color = Ink.fg
    var body: some View {
        Text(text).font(.mono(height / 1.9 / 0.7, .bold)).tracking(-0.5).foregroundStyle(color)
            .scaleEffect(x: 1, y: 1.9, anchor: .center).frame(height: height).fixedSize()
    }
}

/// Live is a pulsing dot; asking for someone is a solid one.
struct Dot: View {
    var color = Ink.rupture
    var size: CGFloat = 7
    var pulse = false
    @State private var dim = false
    var body: some View {
        Circle().fill(color).frame(width: size, height: size).opacity(pulse && dim ? 0.25 : 1)
            .onAppear { if pulse { withAnimation(.easeInOut(duration: 0.7).repeatForever()) { dim = true } } }
    }
}

/// A razor-thin 1.5pt hairline that stays invisible at rest and sweeps a quiet sheen while active.
struct ActivityRail: View {
    var active: Bool
    var color: Color = Ink.fg

    var body: some View {
        if active {
            TimelineView(.animation) { timeline in
                let t = timeline.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: 1.6) / 1.6
                let eased = t < 0.5 ? 2 * t * t : 1 - pow(-2 * t + 2, 2) / 2
                let pos = -0.35 + 1.7 * eased
                Canvas { ctx, size in
                    ctx.fill(Path(CGRect(origin: .zero, size: size)), with: .color(color.opacity(0.10)))
                    let span = size.width * 0.35
                    let center = pos * size.width
                    let gradient = Gradient(colors: [.clear, color.opacity(0.48), .clear])
                    ctx.fill(
                        Path(CGRect(origin: .zero, size: size)),
                        with: .linearGradient(gradient, startPoint: CGPoint(x: center - span, y: 0), endPoint: CGPoint(x: center + span, y: 0))
                    )
                }
            }
            .frame(maxWidth: .infinity).frame(height: 1.5)
        } else {
            Color.clear.frame(maxWidth: .infinity).frame(height: 1.5)
        }
    }
}

/// 4 staggered vertical micro-bars animating in a smooth harmonic wave.
struct TelemetryLoader: View {
    var color: Color = Ink.fg
    var width: CGFloat = 14
    var height: CGFloat = 11

    var body: some View {
        TimelineView(.animation) { timeline in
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
                    let path = Path(roundedRect: rect, cornerRadius: rad)
                    ctx.fill(path, with: .color(color.opacity(0.45 + 0.55 * norm)))
                }
            }
        }
        .frame(width: width, height: height)
    }
}

/// A quiet inline indicator for when an agent is working before text streams or tool rows appear.
struct WorkingCue: View {
    var text: String = "working…"

    var body: some View {
        HStack(spacing: 8) {
            TelemetryLoader(color: Ink.fg, width: 14, height: 11)
            Text(text).font(.mono(Size.small)).foregroundStyle(Ink.mute).lineLimit(1)
        }
    }
}

extension View {
    /// The surface a box floats on over the conversation: Liquid Glass where iOS has it (built
    /// with its SDK), the raised ink with a hairline before; [accent] edges it either way.
    @ViewBuilder func surface(_ radius: CGFloat, accent: Color? = nil) -> some View {
        let shape = RoundedRectangle(cornerRadius: radius)
        #if compiler(>=6.2)
        if #available(macOS 26, iOS 26, *) {
            // Tinted with the page, so what scrolls under it never competes with what is typed.
            glassEffect(.regular.tint(Ink.bg.opacity(0.65)), in: shape).overlay(shape.stroke(accent ?? .clear))
        } else {
            background(Ink.raised, in: shape).overlay(shape.stroke(accent ?? Ink.rule.opacity(0.7)))
        }
        #else
        background(Ink.raised, in: shape).overlay(shape.stroke(accent ?? Ink.rule.opacity(0.7)))
        #endif
    }
}

/// A hairline separates regions, never words.
struct Rule: View {
    var body: some View { Rectangle().fill(Ink.rule.opacity(0.6)).frame(height: 1) }
}

/// Puts [text] on the clipboard.
@MainActor func copy(_ text: String) {
    UIPasteboard.general.string = text
}

/// Parts of a line that are there, between dots: "mac · orb · 3h".
func dotted(_ parts: String...) -> String { parts.filter { !$0.isEmpty }.joined(separator: " · ") }

/// A folder's last component, "" for none.
func base(_ path: String) -> String { (path as NSString).lastPathComponent }

extension Int64 {
    /// A time in milliseconds, as a reader wants it: "now", "12m", "3h", "Tue", "4 Oct".
    var ago: String {
        let s = Date.now.timeIntervalSince(Date(timeIntervalSince1970: Double(self) / 1000))
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(Int(s / 60))m"
        case ..<86400: return "\(Int(s / 3600))h"
        case ..<(6 * 86400): return Date(timeIntervalSince1970: Double(self) / 1000).formatted(.dateTime.weekday())
        default: return Date(timeIntervalSince1970: Double(self) / 1000).formatted(.dateTime.day().month())
        }
    }
}
