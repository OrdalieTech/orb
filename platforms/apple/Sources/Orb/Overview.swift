import OrbKit
import SwiftUI

/// Restrained monochrome Overview Grid View matching Android's Overview.kt:
/// - No loud colored stripes or nested boxes: crisp `Ink.raised` instrument tiles with 1px borders
/// - Asleep conversations softly dim (`0.62`) so active sessions stand out quietly
/// - ~80% of each tile shows the live bottom-aligned transcript tail fading softly at the top
/// - Ultra-minimal footer only when asking or reporting tokens/context gauge
/// - Swipe a card horizontally to close it, or long-press for rename/reorder/close
struct OverviewGridView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    let close: () -> Void

    var body: some View {
        let tabs = orb.state.tabs

        GeometryReader { geo in
            let wide = geo.size.width >= 520
            let columns: [GridItem] = {
                if wide { return [GridItem(.adaptive(minimum: 196), spacing: 8)] }
                if tabs.count <= 2 { return [GridItem(.flexible(), spacing: 8)] }
                return [GridItem(.flexible(), spacing: 8), GridItem(.flexible(), spacing: 8)]
            }()
            let tileHeight: CGFloat = {
                if wide { return tabs.count <= 4 ? 224 : 168 }
                if tabs.count <= 2 {
                    return min(max((geo.size.height - 36) / CGFloat(max(tabs.count, 1)), 210), 340)
                }
                if tabs.count <= 4 {
                    return min(max((geo.size.height - 36) / 2, 180), 270)
                }
                if tabs.count <= 6 {
                    return min(max((geo.size.height - 44) / 3, 140), 196)
                }
                return 152
            }()
            let compact = tileHeight < 160

            if tabs.isEmpty {
                VStack(spacing: 12) {
                    OrdalieMark(size: 24, color: Ink.rule)
                    Text("No open conversations")
                        .font(.mono(Size.small))
                        .foregroundStyle(Ink.meta)
                    OrbButton(label: "new conversation", inverted: true) {
                        nav.showHome()
                        close()
                        nav.requestFocus(for: "")
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Ink.bg)
            } else {
                ScrollView {
                    LazyVGrid(columns: columns, spacing: 8) {
                        ForEach(Array(tabs.enumerated()), id: \.element.id) { idx, t in
                            OverviewTile(
                                t: t,
                                index: idx,
                                total: tabs.count,
                                tileHeight: tileHeight,
                                compact: compact
                            ) {
                                nav.selectTab(t.id)
                                close()
                            }
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.top, 10)
                    .padding(.bottom, 24)
                }
                .background(Ink.bg)
            }
        }
        .background(Ink.bg)
    }
}

private struct OverviewTile: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.displayScale) private var displayScale
    let t: Tab
    let index: Int
    let total: Int
    let tileHeight: CGFloat
    let compact: Bool
    let open: () -> Void

    @State private var swipeX: CGFloat = 0
    @State private var cardWidth: CGFloat = 180

    private var transcriptTail: String {
        if let ask = t.ask {
            let q = ask.title.isEmpty ? ask.message : ask.title
            if !q.isEmpty { return q }
        }
        let tail = orb.feed(t.id).tailLines
        return tail.isEmpty ? t.emptyLabel : tail
    }

    var body: some View {
        let active = nav.tab == t.id
        let dismissProgress = min(abs(swipeX) / max(cardWidth, 1), 1)
        let strokeWidth: CGFloat = active ? 1.5 : (1 / max(displayScale, 1))
        let statusPipColor: Color = t.ask != nil ? Ink.amber : (active ? Ink.fg : Ink.meta)

        Button {
            selectionHaptic()
            open()
        } label: {
            VStack(alignment: .leading, spacing: 0) {
                // Slim monochrome 1-line header
                HStack(spacing: 6) {
                    if t.ask != nil {
                        Dot(color: Ink.amber, size: 6, square: true)
                    } else if t.busy {
                        MatrixPulse(color: Ink.fg, size: 7)
                    } else {
                        Dot(color: statusPipColor, size: 5.5, square: true)
                    }
                    Text(t.displayName)
                        .font(.mono(13, .semibold))
                        .foregroundStyle(Ink.fg)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    if t.busy && t.ask == nil {
                        TelemetryLoader(color: Ink.mute, width: 11, height: 9)
                    }
                    if t.unread > 0 {
                        Text("\(t.unread)")
                            .font(.mono(11, .bold))
                            .foregroundStyle(Ink.fg)
                            .lineLimit(1)
                    }
                }
                .padding(.bottom, 5)

                // Live multi-line transcript tail directly on card ground, softly fading at the top.
                // Hosted in an overlay on Color.clear so unbounded text height never pushes header/footer.
                Color.clear
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .overlay(alignment: .bottomLeading) {
                        Text(transcriptTail)
                            .font(.mono(compact ? 10.5 : 11.5))
                            .foregroundStyle(t.ask != nil ? Ink.amber : Ink.mute)
                            .multilineTextAlignment(.leading)
                            .lineSpacing(2)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .clipped()
                    .overlay(alignment: .top) {
                        LinearGradient(
                            colors: [Ink.raised, Ink.raised.opacity(0)],
                            startPoint: .top,
                            endPoint: .bottom
                        )
                        .frame(height: max(22, tileHeight * 0.24))
                        .allowsHitTesting(false)
                    }
                    .padding(.vertical, 3)

                // Ultra-minimal 1-line monochrome telemetry footer only when relevant
                if t.ask != nil || t.tokens > 0 || t.context >= 0.01 {
                    HStack(spacing: 6) {
                        if t.ask != nil {
                            Text("asks")
                                .font(.mono(10.5, .medium))
                                .foregroundStyle(Ink.amber)
                                .lineLimit(1)
                        }
                        Spacer(minLength: 0)
                        let stats = [
                            t.tokens > 0 ? formatCompactTokens(t.tokens) : "",
                            t.context >= 0.01 ? "\(Int((t.context * 100).rounded()))%" : "",
                        ].filter { !$0.isEmpty }.joined(separator: " · ")
                        if !stats.isEmpty {
                            Text(stats)
                                .font(.mono(10.5))
                                .foregroundStyle(Ink.meta)
                                .lineLimit(1)
                        }
                        if t.context >= 0.01 {
                            ContextGauge(fraction: t.context, width: 24)
                        }
                    }
                    .padding(.top, 4)
                }
            }
            .padding(.horizontal, compact ? 9 : 11)
            .padding(.vertical, compact ? 7 : 9)
            .frame(height: tileHeight)
            .background(Ink.raised, in: RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
            .clipShape(RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous)
                    .stroke(active ? Ink.fg : Ink.rule, lineWidth: strokeWidth)
            )
            .opacity((t.asleep ? 0.64 : 1.0) * (1.0 - 0.65 * dismissProgress))
            .offset(x: swipeX)
            .background(
                GeometryReader { g in
                    Color.clear.onAppear { cardWidth = max(g.size.width, 120) }
                }
            )
            .contentShape(RoundedRectangle(cornerRadius: Metric.paneRadius, style: .continuous))
        }
        .buttonStyle(.plain)
        .simultaneousGesture(
            DragGesture(minimumDistance: 24)
                .onChanged { val in
                    // Engage only for clearly horizontal swipes so vertical grid scrolling stays native.
                    guard abs(val.translation.width) > abs(val.translation.height) * 1.4 else { return }
                    swipeX = val.translation.width
                }
                .onEnded { val in
                    if abs(swipeX) > cardWidth * 0.36 {
                        let dir: CGFloat = swipeX >= 0 ? 1 : -1
                        haptic(.medium)
                        withAnimation(.easeOut(duration: 0.16)) { swipeX = dir * cardWidth * 1.25 }
                        DispatchQueue.main.asyncAfter(deadline: .now() + 0.14) {
                            nav.closeTab(t, orb: orb)
                            swipeX = 0
                        }
                    } else {
                        withAnimation(.spring(response: 0.28, dampingFraction: 0.78)) { swipeX = 0 }
                    }
                }
        )
        .contextMenu {
            Button("Rename…") {
                nav.renaming = RenamePrompt(title: t.title) { newName in
                    orb.send("rename", ["tab": t.id, "name": newName])
                }
            }
            if index > 0 {
                Button("Move earlier") { orb.send("move", ["tab": t.id, "to": index - 1]) }
            }
            if index < total - 1 {
                Button("Move later") { orb.send("move", ["tab": t.id, "to": index + 1]) }
            }
            Divider()
            Button("Close conversation", role: .destructive) { nav.closeTab(t, orb: orb) }
        }
    }
}
