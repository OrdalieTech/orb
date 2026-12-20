import OrbKit
import SwiftUI

// Drawn instruments of docs/DESIGN.md. Every line carries a value the view sent: a missing value
// draws nothing. One stroke weight (1.25), round caps and joins, the value bright over a track.

private let strokeWidth: CGFloat = 1.25

private func lineStyle(_ width: CGFloat = strokeWidth) -> StrokeStyle {
    StrokeStyle(lineWidth: width, lineCap: .round, lineJoin: .round)
}

/// Eases a drawn value to its latest target along the out curve, frame by frame, so Canvas
/// instruments animate without custom animatable shapes. Reduced motion cuts to the target.
struct Eased<Content: View>: View {
    let value: Double
    let duration: Double
    let content: (Double) -> Content
    @Environment(\.accessibilityReduceMotion) private var still
    @State private var from: Double
    @State private var to: Double
    @State private var began: Date
    @State private var wait: Double
    @State private var moving: Bool
    @State private var generation = 0

    /// `initial` draws the value in from there on first appearance, after `delay`.
    init(_ value: Double, from initial: Double? = nil, duration: Double = 0.24, delay: Double = 0, @ViewBuilder content: @escaping (Double) -> Content) {
        self.value = value
        self.duration = duration
        self.content = content
        _from = State(initialValue: initial ?? value)
        _to = State(initialValue: value)
        _began = State(initialValue: Date.now)
        _wait = State(initialValue: initial == nil ? 0 : delay)
        _moving = State(initialValue: initial != nil && initial != value)
    }

    var body: some View {
        TimelineView(.animation(paused: still || !moving)) { tl in
            content(still ? to : at(tl.date))
        }
        .onAppear {
            if moving { settle(after: wait + duration) }
        }
        .onChange(of: value) { _, next in
            let now = Date.now
            from = still ? next : at(now)
            to = next
            began = now
            wait = 0
            if still {
                moving = false
            } else {
                moving = true
                settle(after: duration)
            }
        }
    }

    private func at(_ date: Date) -> Double {
        let t = (date.timeIntervalSince(began) - wait) / max(duration, 0.001)
        if t <= 0 { return from }
        if t >= 1 { return to }
        return from + (to - from) * Motion.outValue(t)
    }

    private func settle(after seconds: Double) {
        generation += 1
        let mine = generation
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(seconds + 0.05))
            if generation == mine { moving = false }
        }
    }
}

/// The point at share `t` of a 270° dial open at the bottom.
private func dialPoint(_ c: CGPoint, _ r: CGFloat, _ t: Double) -> CGPoint {
    let a = (135 + 270 * t) * .pi / 180
    return CGPoint(x: c.x + r * CGFloat(cos(a)), y: c.y + r * CGFloat(sin(a)))
}

private func dialArc(_ c: CGPoint, _ r: CGFloat, from t0: Double, to t1: Double) -> Path {
    var p = Path()
    let steps = max(2, Int(48 * max(t1 - t0, 0.02)))
    for k in 0...steps {
        let pt = dialPoint(c, r, t0 + (t1 - t0) * Double(k) / Double(steps))
        if k == 0 { p.move(to: pt) } else { p.addLine(to: pt) }
    }
    return p
}

/// Context dial. Small (16–18): a thin track arc, the value arc and a needle. Large: 31 ticks,
/// every fifth longer, ticks up to the value in the arc colour, a needle and centre dot.
/// `value` nil (right after a compaction) draws the track alone.
struct ContextDial: View {
    let value: Double?
    var size: CGFloat = 16
    var large = false

    var body: some View {
        Eased(min(max(value ?? 0, 0), 1)) { v in
            Canvas { ctx, s in
                let c = CGPoint(x: s.width / 2, y: s.height / 2)
                if large {
                    drawLarge(&ctx, c: c, size: min(s.width, s.height), v: v)
                } else {
                    drawSmall(&ctx, c: c, size: min(s.width, s.height), v: v)
                }
            }
        }
        .frame(width: size, height: size)
        .accessibilityElement()
        .accessibilityLabel(value.map { "context \(Int(($0 * 100).rounded())) percent" } ?? "context unknown")
    }

    private func drawSmall(_ ctx: inout GraphicsContext, c: CGPoint, size: CGFloat, v: Double) {
        let r = size / 2 - 1.2
        ctx.stroke(dialArc(c, r, from: 0, to: 1), with: .color(Ink.track), style: lineStyle())
        guard value != nil else { return }
        ctx.stroke(dialArc(c, r, from: 0, to: max(v, 0.001)), with: .color(Ink.dial(value ?? 0)), style: lineStyle())
        var needle = Path()
        needle.move(to: c)
        needle.addLine(to: dialPoint(c, r - 1, v))
        ctx.stroke(needle, with: .color(Ink.fg), style: lineStyle())
    }

    private func drawLarge(_ ctx: inout GraphicsContext, c: CGPoint, size: CGFloat, v: Double) {
        let r1 = size / 2 - 1
        let r2 = size / 2 - size * 0.13
        let warm = Ink.dial(value ?? 0)
        for i in 0..<31 {
            let t = Double(i) / 30
            let on = value != nil && t <= v + 1e-6
            let r0 = i % 5 == 0 ? r2 - 4 : r2
            var tick = Path()
            tick.move(to: dialPoint(c, r0, t))
            tick.addLine(to: dialPoint(c, r1, t))
            ctx.stroke(tick, with: .color(on ? warm : Ink.track), style: lineStyle())
        }
        guard value != nil else { return }
        var needle = Path()
        needle.move(to: c)
        needle.addLine(to: dialPoint(c, r2 - 10, v))
        ctx.stroke(needle, with: .color(Ink.fg), style: lineStyle())
        ctx.fill(Path(ellipseIn: CGRect(x: c.x - 2.5, y: c.y - 2.5, width: 5, height: 5)), with: .color(Ink.fg))
    }
}

/// How a trace is coloured: amber while working, fg while it waits on you, faint at rest.
enum TraceTone: Equatable {
    case working, asking, rest

    init(_ kind: StampKind) {
        switch kind {
        case .working: self = .working
        case .asking: self = .asking
        default: self = .rest
        }
    }

    var color: Color {
        switch self {
        case .working: return Ink.amber
        case .asking: return Ink.fg
        case .rest: return Ink.faint
        }
    }
}

/// Characters per second streamed over the last ten minutes, newest on the right, sliding left one
/// sample width per 10 s period. Paused off screen, when the app is hidden, and under reduced
/// motion (where it moves only when a new sample arrives).
struct TraceLine: View {
    let trace: Trace?
    var tone: TraceTone = .rest
    var width: CGFloat = 136
    var height: CGFloat = 24
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase
    @State private var onScreen = false

    var body: some View {
        Group {
            if let trace, !trace.cps.isEmpty {
                TimelineView(.animation(minimumInterval: 0.25, paused: still || !onScreen || phase != .active)) { tl in
                    Canvas { ctx, s in
                        draw(&ctx, s, trace, now: Int64(tl.date.timeIntervalSince1970 * 1000))
                    }
                }
                .clipped()
            } else {
                Color.clear
            }
        }
        .frame(width: width, height: height)
        .onAppear { onScreen = true }
        .onDisappear { onScreen = false }
        .accessibilityHidden(true)
    }

    private func draw(_ ctx: inout GraphicsContext, _ s: CGSize, _ trace: Trace, now: Int64) {
        let cps = trace.cps
        let n = cps.count
        let peak = Double(max(cps.max() ?? 1, 1))
        let sw = (s.width - 6) / 59
        let right = s.width - 3
        let late = Double(now - trace.at) / 10_000
        let shift = still ? 0 : CGFloat(min(max(late, 0), 1)) * sw
        var base = Path()
        base.move(to: CGPoint(x: 1, y: s.height - 1.5))
        base.addLine(to: CGPoint(x: s.width - 3, y: s.height - 1.5))
        ctx.stroke(base, with: .color(Ink.track), style: lineStyle(1))
        let pts: [CGPoint] = cps.enumerated().map { i, v in
            CGPoint(
                x: right - CGFloat(n - 1 - i) * sw - shift,
                y: s.height - 2 - CGFloat(Double(v) / peak) * (s.height - 5)
            )
        }
        var line = Path()
        line.move(to: pts[0])
        for i in pts.indices.dropFirst() {
            let a = pts[i - 1], b = pts[i]
            let mx = (a.x + b.x) / 2
            line.addCurve(to: b, control1: CGPoint(x: mx, y: a.y), control2: CGPoint(x: mx, y: b.y))
        }
        ctx.stroke(line, with: .color(tone.color), style: lineStyle())
        if tone == .working, let last = pts.last {
            ctx.fill(Path(ellipseIn: CGRect(x: last.x - 2.4, y: last.y - 2.4, width: 4.8, height: 4.8)), with: .color(tone.color))
        }
    }
}

/// Overview's activity field: the last ten minutes of output from every open conversation on one
/// time axis, over a grid of registration crosses, one per minute and quarter of the scale. Traces
/// take their conversation's tone (amber working, `fg` waiting on you, faint at rest) and share one
/// scale, so their heights compare. A ruler underneath ticks every 10 s and labels every other
/// minute. Everything drawn is a measurement; nothing is ornament.
struct ActivityField: View {
    let traces: [(trace: Trace, tone: TraceTone)]
    var height: CGFloat = 128
    @Environment(\.accessibilityReduceMotion) private var still
    @Environment(\.scenePhase) private var phase

    var body: some View {
        TimelineView(.animation(minimumInterval: 0.25, paused: still || phase != .active)) { tl in
            Canvas { ctx, s in
                draw(&ctx, s, now: Int64(tl.date.timeIntervalSince1970 * 1000))
            }
        }
        .frame(height: height)
        .accessibilityHidden(true)
    }

    private func draw(_ ctx: inout GraphicsContext, _ s: CGSize, now: Int64) {
        let ruler: CGFloat = 26, top: CGFloat = 16
        let plot = CGRect(x: 4, y: top, width: s.width - 8, height: s.height - top - ruler)
        let peak = Double(max(traces.flatMap(\.trace.cps).max() ?? 1, 1))

        // Registration crosses: a column per minute, a row per quarter of the scale.
        for c in 0...10 {
            for r in 0...4 {
                let p = CGPoint(x: plot.minX + plot.width * CGFloat(c) / 10, y: plot.minY + plot.height * CGFloat(r) / 4)
                var cross = Path()
                cross.move(to: CGPoint(x: p.x - 3, y: p.y))
                cross.addLine(to: CGPoint(x: p.x + 3, y: p.y))
                cross.move(to: CGPoint(x: p.x, y: p.y - 3))
                cross.addLine(to: CGPoint(x: p.x, y: p.y + 3))
                ctx.stroke(cross, with: .color(Ink.track), style: lineStyle(1))
            }
        }
        ctx.draw(Text("\(Int(peak)) c/s").font(.mono(12)).foregroundStyle(Ink.faint), at: CGPoint(x: plot.minX, y: 0), anchor: .topLeading)

        // The ruler: a tick per 10 s, longer each minute, numerals every other minute.
        var base = Path()
        base.move(to: CGPoint(x: plot.minX, y: plot.maxY))
        base.addLine(to: CGPoint(x: plot.maxX, y: plot.maxY))
        ctx.stroke(base, with: .color(Ink.track), style: lineStyle(1))
        for t in 0...60 {
            let x = plot.minX + plot.width * CGFloat(t) / 60
            var tick = Path()
            tick.move(to: CGPoint(x: x, y: plot.maxY))
            tick.addLine(to: CGPoint(x: x, y: plot.maxY + (t % 6 == 0 ? 6 : 3)))
            ctx.stroke(tick, with: .color(t % 6 == 0 ? Ink.faint : Ink.track), style: lineStyle(1))
            if t % 12 == 0 {
                let label = t == 60 ? "now" : "-\(10 - t / 6)"
                ctx.draw(Text(label).font(.mono(12)).foregroundStyle(Ink.faint), at: CGPoint(x: x, y: s.height), anchor: t == 0 ? .bottomLeading : t == 60 ? .bottomTrailing : .bottom)
            }
        }

        // The traces, quiet ones first so the live ones draw on top.
        let order = traces.sorted { rank($0.tone) < rank($1.tone) }
        let sw = plot.width / 59
        for (trace, tone) in order where !trace.cps.isEmpty {
            let n = trace.cps.count
            let late = Double(now - trace.at) / 10_000
            let shift = still ? 0 : CGFloat(min(max(late, 0), 1)) * sw
            let pts: [CGPoint] = trace.cps.enumerated().map { i, v in
                CGPoint(x: plot.maxX - CGFloat(n - 1 - i) * sw - shift, y: plot.maxY - CGFloat(Double(v) / peak) * plot.height)
            }
            var line = Path()
            line.move(to: pts[0])
            for i in pts.indices.dropFirst() {
                let a = pts[i - 1], b = pts[i], mx = (a.x + b.x) / 2
                line.addCurve(to: b, control1: CGPoint(x: mx, y: a.y), control2: CGPoint(x: mx, y: b.y))
            }
            ctx.stroke(line, with: .color(tone.color), style: lineStyle(tone == .rest ? 1 : 1.4))
            if tone == .working, let last = pts.last {
                ctx.fill(Path(ellipseIn: CGRect(x: last.x - 2.4, y: last.y - 2.4, width: 4.8, height: 4.8)), with: .color(tone.color))
            }
        }
    }

    private func rank(_ t: TraceTone) -> Int {
        switch t {
        case .rest: return 0
        case .asking: return 1
        case .working: return 2
        }
    }
}

/// One plan window as the orbits draw it.
struct Orbit: Equatable {
    let name: String
    let used: Double
    /// Where now sits in the window, nil when its length or reset is unknown.
    let now: Double?
    let resets: Int64

    /// The usage windows, inner (shortest) first; windows of unknown length go outside.
    static func windows(_ usage: Usage?, at nowMs: Int64 = nowMillis()) -> [Orbit] {
        windows(usage?.windows ?? [], at: nowMs)
    }

    static func windows(_ windows: [Window], at nowMs: Int64 = nowMillis()) -> [Orbit] {
        let sorted = windows.sorted { a, b in
            let sa = a.span > 0 ? a.span : Int64.max, sb = b.span > 0 ? b.span : Int64.max
            return sa < sb
        }
        return sorted.map { w in
            var at: Double? = nil
            if w.span > 0, w.resets > 0 {
                let start = w.resets - w.span
                at = min(max(Double(nowMs - start) / Double(w.span), 0), 1)
            }
            return Orbit(name: w.name, used: min(max((100 - w.left) / 100, 0), 1), now: at, resets: w.resets)
        }
    }

    /// The window as a sentence: "5-hour", "weekly", "Opus weekly", "rolling".
    var phrase: String {
        let words = name.split(separator: " ").map(String.init)
        guard let last = words.last else { return name }
        let lead = words.dropLast().joined(separator: " ")
        let unit: String
        if last.hasSuffix("d"), let n = Int(last.dropLast()) {
            unit = n == 7 ? "weekly" : (n == 1 ? "daily" : "\(n)-day")
        } else if last.hasSuffix("h"), let n = Int(last.dropLast()) {
            unit = "\(n)-hour"
        } else if last == "month" {
            unit = "monthly"
        } else {
            unit = last
        }
        return lead.isEmpty ? unit : "\(lead) \(unit)"
    }
}

private func orbitPoint(_ c: CGPoint, _ rx: CGFloat, _ ry: CGFloat, _ t: Double) -> CGPoint {
    let a = (-90 + 360 * t) * .pi / 180
    return CGPoint(x: c.x + rx * CGFloat(cos(a)), y: c.y + ry * CGFloat(sin(a)))
}

private func orbitRadii(_ i: Int, _ n: Int, _ s: CGSize, big: Bool) -> (CGFloat, CGFloat) {
    let f = n <= 1 ? 1.0 : Double(i) / Double(n - 1)
    if big {
        let rx = s.width * CGFloat(0.288 + (0.442 - 0.288) * f)
        let ry = s.height * CGFloat(0.172 + (0.367 - 0.172) * f)
        return (rx, ry)
    }
    let rx = s.width * CGFloat(0.27 + (0.45 - 0.27) * f)
    let ry = s.height * CGFloat(0.22 + (0.41 - 0.22) * f)
    return (rx, ry)
}

/// Plan orbits: one ellipse per usage window, inner shortest. A bright arc from the top clockwise
/// for the share used, ending in a dot; a tick at the top for the window start, its name beside
/// it; a hollow ring where now sits. The mini form (30×16) has no labels. On first appearance the
/// arcs draw in over 420 ms, inner first, the next 60 ms later.
struct PlanOrbits: View {
    let orbits: [Orbit]
    var big = false
    var width: CGFloat = 30
    var height: CGFloat = 16

    var body: some View {
        ZStack {
            ForEach(Array(orbits.enumerated()), id: \.offset) { i, orbit in
                if big {
                    Eased(orbit.used, from: 0, duration: 0.42, delay: 0.06 * Double(i)) { u in
                        Canvas { ctx, s in
                            draw(&ctx, s, i: i, orbit: orbit, used: u)
                        }
                    }
                } else {
                    Canvas { ctx, s in
                        draw(&ctx, s, i: i, orbit: orbit, used: orbit.used)
                    }
                }
            }
        }
        .frame(width: width, height: height)
        .accessibilityElement()
        .accessibilityLabel(orbits.map { "\($0.name) \(Int(($0.used * 100).rounded())) percent used" }.joined(separator: ", "))
    }

    private func draw(_ ctx: inout GraphicsContext, _ s: CGSize, i: Int, orbit: Orbit, used: Double) {
        let c = CGPoint(x: s.width / 2, y: s.height / 2)
        let (rx, ry) = orbitRadii(i, orbits.count, s, big: big)
        let warm = Ink.plan(orbit.used)
        ctx.stroke(Path(ellipseIn: CGRect(x: c.x - rx, y: c.y - ry, width: rx * 2, height: ry * 2)), with: .color(Ink.track), style: lineStyle())
        var arc = Path()
        let steps = max(2, Int(96 * used))
        for k in 0...steps {
            let pt = orbitPoint(c, rx, ry, used * Double(k) / Double(steps))
            if k == 0 { arc.move(to: pt) } else { arc.addLine(to: pt) }
        }
        if used > 0.001 {
            ctx.stroke(arc, with: .color(warm), style: lineStyle(big ? 2 : strokeWidth))
        }
        if big {
            let end = orbitPoint(c, rx, ry, used)
            ctx.fill(Path(ellipseIn: CGRect(x: end.x - 3, y: end.y - 3, width: 6, height: 6)), with: .color(warm))
            var tick = Path()
            tick.move(to: CGPoint(x: c.x, y: c.y - ry - 6))
            tick.addLine(to: CGPoint(x: c.x, y: c.y - ry + 6))
            ctx.stroke(tick, with: .color(Ink.fg), style: lineStyle())
            ctx.draw(
                Text(orbit.name).font(.sans(12.5)).foregroundStyle(Ink.meta),
                at: CGPoint(x: c.x - 10, y: c.y - ry - 8),
                anchor: .bottomTrailing
            )
            if let now = orbit.now {
                let p = orbitPoint(c, rx, ry, now)
                let ring = Path(ellipseIn: CGRect(x: p.x - 4.5, y: p.y - 4.5, width: 9, height: 9))
                ctx.fill(ring, with: .color(Ink.panel))
                ctx.stroke(ring, with: .color(Ink.fg), style: lineStyle())
            }
        } else if let now = orbit.now {
            let p = orbitPoint(c, rx, ry, now)
            ctx.fill(Path(ellipseIn: CGRect(x: p.x - 1.6, y: p.y - 1.6, width: 3.2, height: 3.2)), with: .color(Ink.fg))
        }
    }
}

/// Reasoning level as rising bars: one per level above "off", lit up to the current one.
struct LevelBars: View {
    let levels: [String]
    let current: String

    var body: some View {
        let bars = levels.filter { $0 != "off" }
        let lit = (bars.firstIndex(of: current) ?? -1) + 1
        HStack(alignment: .bottom, spacing: 2) {
            ForEach(bars.indices, id: \.self) { i in
                Rectangle()
                    .fill(i < lit ? Ink.fg : Ink.track)
                    .frame(width: 3, height: 4 + 3 * CGFloat(min(i, 3)))
            }
        }
        .frame(height: 13, alignment: .bottom)
        .accessibilityHidden(true)
    }
}

/// A timed step of a run, as the timeline spaces it.
private struct TimedStep: Identifiable {
    let id: String
    let verb: String
    let ms: Int64
    let live: Bool

    var label: String { "\(verb) \(seconds(ms))" }
}

/// Where a run timeline puts its nodes, and which segments have room for their label.
private struct TimelineLayout {
    let xs: [CGFloat]
    let shown: [Bool]
    var end: CGFloat { xs.last ?? 0 }

    /// Segments are spaced by duration over a minimum gap, in 420 or, when their labels need more,
    /// up to `room`. Every segment carries its label when they all fit; a run too long for that
    /// keeps a small gap and labels only the segments wide enough for theirs.
    init(_ steps: [TimedStep], room: CGFloat, offset: CGFloat = 0) {
        let x0: CGFloat = 4, charW: CGFloat = 6.1, pad: CGFloat = 14
        let wants = steps.map { CGFloat($0.label.count) * charW + pad }
        let need = wants.max() ?? 0
        let n = CGFloat(max(steps.count, 1))
        let width = max(x0 + 8, min(room, max(420, need * n + x0 + 4)))
        let avail = width - x0 - 4
        let floor = need * n <= avail ? need : min(10, avail / n)
        let total = steps.reduce(Int64(0)) { $0 + $1.ms }
        let span = max(0, avail - floor * n)
        var xs: [CGFloat] = [x0]
        var acc = x0
        for s in steps {
            acc += floor + (total > 0 ? span * CGFloat(Double(s.ms) / Double(total)) : span / n)
            xs.append(acc)
        }
        self.xs = xs.map { $0 + offset }
        shown = steps.indices.map { i in xs[i + 1] - xs[i] >= wants[i] - 2 }
    }
}

/// The run timeline across the top of an opened step list: one line, a node per step boundary
/// spaced by duration with a minimum gap, `verb 0.2s` under each segment that has room, as wide as
/// it needs within `room`. The end node is filled active once the group finished, crimson when one
/// of its steps failed; while it runs the last segment grows in amber and ends in an amber dot.
/// Steps the Orb did not time are left out. The collapsed work line carries no timeline.
struct RunTimeline: View {
    let actions: [Action]
    let live: Bool
    let room: CGFloat
    @Environment(\.accessibilityReduceMotion) private var still

    static let height: CGFloat = 34
    /// The line sits low enough for a climbing step and its dot to stay inside.
    private static let y: CGFloat = 11
    /// The most steps the line draws. A longer run shows only its last ones, the line arriving
    /// dashed from the left, so it stays legible instead of a chain of dots.
    static let cap = 10
    /// The dashed run-in standing for the earlier steps.
    private static let lead: CGFloat = 28

    var body: some View {
        let running = live && actions.contains { $0.live && $0.started > 0 }
        TimelineView(.animation(minimumInterval: still ? 1 : 0.1, paused: !running)) { tl in
            content(now: Int64(tl.date.timeIntervalSince1970 * 1000), room: room)
        }
        .accessibilityElement()
        .accessibilityLabel(label)
    }

    private var label: String {
        let list = steps(now: nowMillis())
        return "\(list.count) steps, \(seconds(list.reduce(Int64(0)) { $0 + $1.ms }))"
    }

    private func steps(now: Int64) -> [TimedStep] {
        actions.compactMap { a in
            if let ms = a.ms { return TimedStep(id: a.k, verb: a.did, ms: ms, live: false) }
            if a.live && a.started > 0 { return TimedStep(id: a.k, verb: a.did, ms: max(0, now - a.started), live: true) }
            return nil
        }
    }

    private func content(now: Int64, room: CGFloat) -> some View {
        let all = steps(now: now)
        let cut = max(0, all.count - Self.cap)
        let list = Array(all.suffix(all.count - cut))
        let shift: CGFloat = cut > 0 ? Self.lead : 0
        let lay = TimelineLayout(list, room: max(0, room - shift), offset: shift)
        let y = Self.y
        let running = live || list.contains(where: \.live)
        let failed = !live && actions.contains(where: \.failed)
        let rise = Self.overrun(list)
        return ZStack(alignment: .topLeading) {
            Canvas { ctx, _ in
                for (i, step) in list.enumerated() {
                    var seg = Path()
                    seg.move(to: CGPoint(x: lay.xs[i], y: y))
                    if step.live && rise > 0 {
                        // The running step climbs as it outlasts its neighbours.
                        seg.addQuadCurve(to: CGPoint(x: lay.xs[i + 1], y: y - rise), control: CGPoint(x: lay.xs[i + 1] - (lay.xs[i + 1] - lay.xs[i]) * 0.35, y: y))
                    } else {
                        seg.addLine(to: CGPoint(x: lay.xs[i + 1], y: y))
                    }
                    ctx.stroke(seg, with: .color(step.live ? Ink.amber : Ink.meta), style: lineStyle())
                    if lay.shown[i] {
                        ctx.draw(
                            Text(step.label).font(.mono(12)).foregroundStyle(step.live ? Ink.amber : Ink.faint),
                            at: CGPoint(x: (lay.xs[i] + lay.xs[i + 1]) / 2, y: Self.height - 2),
                            anchor: .bottom
                        )
                    }
                }
                if running {
                    ctx.fill(Path(ellipseIn: CGRect(x: lay.end - 2.6, y: y - rise - 2.6, width: 5.2, height: 5.2)), with: .color(Ink.amber))
                }
                if cut > 0, let first = lay.xs.first {
                    var runIn = Path()
                    runIn.move(to: CGPoint(x: 0, y: y))
                    runIn.addLine(to: CGPoint(x: first, y: y))
                    ctx.stroke(runIn, with: .color(Ink.meta), style: StrokeStyle(lineWidth: lineStyle().lineWidth, dash: [2, 3]))
                }
            }
            ForEach(Array(lay.xs.enumerated()), id: \.offset) { i, x in
                let end = i == lay.xs.count - 1
                if !(end && running) {
                    node(end: end, failed: failed)
                        .position(x: x, y: y)
                        .transition(.opacity.combined(with: .scale(scale: 0.6)))
                }
            }
        }
        .frame(width: max(lay.end + 4, 0), height: Self.height, alignment: .topLeading)
        .animation(still ? nil : Motion.out(0.12), value: lay.xs.count)
    }

    /// How high the running step's segment has climbed: nothing until it has taken twice the
    /// median of the finished steps, then up to 8 pt by eight times.
    private static func overrun(_ list: [TimedStep]) -> CGFloat {
        guard let live = list.last(where: \.live) else { return 0 }
        let done = list.filter { !$0.live }.map(\.ms).sorted()
        guard !done.isEmpty else { return 0 }
        let median = max(Double(done[done.count / 2]), 1)
        let times = Double(live.ms) / median
        return times <= 2 ? 0 : CGFloat(min(1, (times - 2) / 6)) * 8
    }

    @ViewBuilder private func node(end: Bool, failed: Bool) -> some View {
        if end {
            Circle().fill(failed ? Ink.crimson : Ink.active).frame(width: 6, height: 6)
        } else {
            // Hollow nodes take the step list's own fill.
            Circle()
                .fill(Ink.float)
                .overlay(Circle().stroke(Ink.fg, lineWidth: strokeWidth))
                .frame(width: 4.8, height: 4.8)
        }
    }
}

/// A trace line's newest samples for the given tab, coloured by how its conversation stands.
struct TabTrace: View {
    let tab: Tab?
    let kind: StampKind
    var width: CGFloat = 136
    var height: CGFloat = 22

    var body: some View {
        TraceLine(trace: tab?.trace, tone: TraceTone(kind), width: width, height: height)
    }
}
