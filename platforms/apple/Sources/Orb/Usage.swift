import OrbKit
import SwiftUI

extension Orb {
    /// The conversation whose plan limits Usage shows: the open one when its Orb read them, else
    /// the first conversation that did.
    func usageTab(_ current: String?) -> Tab? {
        if let t = tab(current), t.usage != nil { return t }
        return state.tabs.first { $0.usage != nil }
    }
}

/// Usage (活動限界): the plan orbits on the left, a Thin numeral for each window's used percent
/// with plain sentences beside it, and the context dial of the current conversation. A pane on wide
/// layouts, a sheet on phones, a page of Settings. The orbits draw in once per opening.
struct UsageView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo
    /// Inside Settings, whose page header carries the title.
    @Environment(\.settingsChrome) private var chrome
    var sheet = false

    var body: some View {
        // Big orbits beside the numerals need about 860 points; from 640 the phone-size orbits sit
        // beside them (tabletop's upper page); narrower panes stack them (book's trailing page).
        let phone = sheet || duo.mode.isCompact || duo.stageWidth < 860
        let beside = !sheet && !duo.mode.isCompact && duo.stageWidth >= 640 && duo.stageWidth < 860
        let source = orb.usageTab(nav.tab)
        let usage = source?.usage
        let orbits = Orbit.windows(usage)
        let current = orb.tab(nav.tab)
        ScrollView {
            VStack(alignment: .leading, spacing: phone ? 24 : 36) {
                header(usage, phone: phone)
                if orbits.isEmpty && current == nil {
                    Text("No plan limits read yet")
                        .font(.sans(14))
                        .foregroundStyle(Ink.faint)
                } else if beside {
                    HStack(alignment: .center, spacing: 28) {
                        if !orbits.isEmpty {
                            PlanOrbits(orbits: orbits, big: true, width: 300, height: 190)
                        }
                        numerals(orbits, current: current, phone: true)
                    }
                } else if phone {
                    VStack(alignment: .leading, spacing: 24) {
                        if !orbits.isEmpty {
                            PlanOrbits(orbits: orbits, big: true, width: 300, height: 190)
                                .frame(maxWidth: .infinity)
                        }
                        numerals(orbits, current: current, phone: true)
                    }
                } else {
                    HStack(alignment: .center, spacing: 48) {
                        if !orbits.isEmpty {
                            PlanOrbits(orbits: orbits, big: true, width: 440, height: 270)
                        }
                        numerals(orbits, current: current, phone: false)
                    }
                }
            }
            .padding(.horizontal, chrome != nil ? Metric.margin : (phone ? 20 : 40))
            .padding(.top, chrome != nil ? 0 : (duo.isUnfoldedDuo ? 22 : (phone ? 24 : 28)))
            .padding(.bottom, 32)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollBounceBehavior(.basedOnSize)
        .background(chrome != nil ? .clear : Ink.panel)
    }

    private func header(_ usage: Usage?, phone: Bool) -> some View {
        // A narrow pane or phone sheet has no room for the plan line beside the title: it goes under.
        let closes = !sheet && !duo.mode.isCompact
        let under = phone
        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .lastTextBaseline, spacing: 16) {
                if chrome == nil {
                    TitleCard(kanji: "活動限界", word: "Usage", size: phone ? 30 : 34, wordSize: 16)
                }
                if let usage, !under {
                    planLine(usage)
                }
                Spacer(minLength: 0)
                if closes {
                    Button { nav.usage = false } label: {
                        CloseIcon(color: Ink.meta, size: 12)
                            .frame(width: 32, height: 32)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.press)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityLabel("Close usage")
                }
            }
            if let usage, under {
                planLine(usage)
            }
        }
    }

    private func planLine(_ usage: Usage) -> some View {
        Text(dotted(usage.plan.isEmpty ? "" : namedTitle(usage.plan), usage.at.readAgo))
            .font(.sans(13))
            .foregroundStyle(Ink.meta)
            .lineLimit(1)
    }

    private func numerals(_ orbits: [Orbit], current: Tab?, phone: Bool) -> some View {
        VStack(alignment: .leading, spacing: phone ? 16 : 22) {
            ForEach(Array(orbits.enumerated()), id: \.offset) { _, o in
                HStack(alignment: .lastTextBaseline, spacing: 14) {
                    Text("\(Int((o.used * 100).rounded()))")
                        .font(.mono(phone ? 52 : 70, .thin))
                                                .foregroundStyle(Ink.fg)
                        .monospacedDigit()
                        .fixedSize()
                    VStack(alignment: .leading, spacing: 3) {
                        Text("% of the \(o.phrase) window used")
                            .font(.sans(phone ? 14 : 14.5))
                            .foregroundStyle(Ink.fg)
                        if o.resets > 0 {
                            Text(o.resets.resetSentence)
                                .font(.sans(phone ? 13 : 13))
                                .foregroundStyle(Ink.meta)
                        }
                    }
                }
            }
            if let t = current {
                HStack(alignment: .center, spacing: 20) {
                    ContextDial(value: t.context > 0 ? t.context : nil, size: phone ? 84 : 110, large: true)
                    HStack(alignment: .lastTextBaseline, spacing: 12) {
                        if t.context > 0 {
                            Text("\(Int((t.context * 100).rounded()))")
                                .font(.mono(phone ? 32 : 40, .thin))
                                                                .foregroundStyle(Ink.fg)
                                .fixedSize()
                        }
                        VStack(alignment: .leading, spacing: 3) {
                            Text(t.context > 0 ? "% context, this conversation" : "Context, this conversation")
                                .font(.sans(phone ? 14 : 14.5))
                                .foregroundStyle(Ink.fg)
                            if t.tokens > 0 && t.context_window > 0 {
                                Text("\(formatCompactTokens(t.tokens)) of \(formatCompactTokens(t.context_window)) tokens")
                                    .font(.mono(phone ? 12.5 : 13))
                                    .foregroundStyle(Ink.meta)
                            }
                        }
                    }
                }
                .padding(.top, 8)
            }
        }
    }
}
