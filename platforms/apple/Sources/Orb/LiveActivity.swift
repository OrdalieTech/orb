import SwiftUI

struct LiveProcess: Identifiable {
    let id: String
    let verb: String
    let target: String
}

struct LiveInput: Identifiable {
    var id: String { tabId }
    let tabId, title, question, whereLabel: String
}

struct LiveAgent: Identifiable {
    var id: String { tabId }
    let tabId, title, whereLabel: String
    let hue: Color
    let processes: [LiveProcess]
}

struct LiveUnopened: Identifiable {
    var id: String { instance }
    let instance, label, whereLabel: String
    let hue: Color
}

struct LiveActivitySnapshot {
    let inputs: [LiveInput]
    let agents: [LiveAgent]
    let unopened: [LiveUnopened]
    let summary: String

    var isEmpty: Bool { inputs.isEmpty && agents.isEmpty && unopened.isEmpty }
}

@MainActor
func collectLiveActivity(orb: Orb) -> LiveActivitySnapshot {
    let tabTitle: (Tab) -> String = { $0.title.isEmpty ? "New session" : $0.title }
    let tabWhere: (Tab) -> String = { t in
        t.where.isEmpty ? (t.remote ? (orb.machine(t.peer)?.name ?? "") : device) : t.where
    }

    let inputs: [LiveInput] = orb.state.tabs.compactMap { t in
        guard let ask = t.ask else { return nil }
        return LiveInput(
            tabId: t.id,
            title: tabTitle(t),
            question: ask.title.isEmpty ? ask.message : ask.title,
            whereLabel: tabWhere(t)
        )
    }

    let agents: [LiveAgent] = orb.state.tabs.filter { $0.busy || $0.streaming }.map { t in
        var processes: [LiveProcess] = []
        for (ri, r) in orb.feed(t.id).rows.enumerated() {
            if r.kind == "run", r.live {
                let liveActions = r.actions.filter(\.live)
                let chosen = liveActions.isEmpty ? (r.actions.last.map { [$0] } ?? []) : liveActions
                if !chosen.isEmpty {
                    for a in chosen {
                        processes.append(LiveProcess(id: "\(r.k)-\(a.k)", verb: a.verb.isEmpty ? "tool" : a.verb, target: a.target))
                    }
                } else if !r.now.isEmpty || !r.what.isEmpty {
                    processes.append(LiveProcess(id: "\(r.k)-\(ri)", verb: r.what.isEmpty ? "working" : r.what, target: r.now))
                }
            } else if r.kind == "peer", let ex = r.exchange, ex.live {
                let detail = !ex.text.isEmpty ? ex.text : (!ex.steps.isEmpty ? ex.steps : ex.status)
                processes.append(LiveProcess(id: "\(r.k)-ex-\(ri)", verb: ex.who.isEmpty ? "subagent" : ex.who, target: detail))
            }
        }
        if processes.isEmpty {
            let verb = t.streaming ? "streaming" : "working"
            let detail = t.status.isEmpty ? (t.streaming ? "writing reply…" : "working…") : t.status
            processes.append(LiveProcess(id: "\(t.id)-idle", verb: verb, target: detail))
        }
        return LiveAgent(tabId: t.id, title: tabTitle(t), whereLabel: tabWhere(t), hue: orb.hue(t.peer), processes: processes)
    }

    let unopened: [LiveUnopened] = orb.home.machines.flatMap { m in
        m.running.filter { $0.busy && !$0.open }.map { r in
            LiveUnopened(
                instance: r.instance,
                label: r.label.isEmpty ? "running agent" : r.label,
                whereLabel: m.here ? device : m.name,
                hue: orb.hue(m.id)
            )
        }
    }

    let totalRunning = agents.count + unopened.count
    var parts: [String] = []
    if totalRunning > 0 { parts.append("\(totalRunning) running") }
    if !inputs.isEmpty { parts.append("\(inputs.count) \(inputs.count == 1 ? "input" : "inputs")") }
    if let first = agents.first?.processes.first {
        parts.append(first.target.isEmpty ? first.verb : "\(first.verb): \(first.target)")
    } else if let q = inputs.first?.question, !q.isEmpty {
        parts.append(q)
    } else if let u = unopened.first {
        parts.append(u.label)
    }

    return LiveActivitySnapshot(inputs: inputs, agents: agents, unopened: unopened, summary: parts.joined(separator: " · "))
}

struct LiveActivityBar: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.go) private var go
    var currentTabId: String? = nil
    @State private var open = false

    @ViewBuilder
    private func activityRow(dotColor: Color, title: String, whereLabel: String, tag: String? = nil, trailing: String? = nil) -> some View {
        HStack(spacing: 6) {
            Rectangle().fill(dotColor).frame(width: 6, height: 6)
            if let tag { Text(tag).font(.mono(11.5, .semibold)).foregroundStyle(Ink.rupture) }
            Text(title).font(.mono(12.5, .medium)).foregroundStyle(Ink.fg).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
            if !whereLabel.isEmpty { Text(whereLabel).font(.mono(11)).foregroundStyle(Ink.meta).lineLimit(1) }
            if let trailing { Text(trailing).font(.mono(11.5, .medium)).foregroundStyle(Ink.mute) }
        }
    }

    private func jump(_ tabId: String) {
        if tabId != currentTabId { nav.tab = tabId } else { open = false }
    }

    var body: some View {
        let snap = collectLiveActivity(orb: orb)
        if !snap.isEmpty {
            let ink = snap.inputs.isEmpty ? Ink.fg : Ink.rupture
            VStack(alignment: .leading, spacing: 0) {
                Button { withAnimation(.easeInOut(duration: 0.18)) { open.toggle() } } label: {
                    HStack(spacing: 7) {
                        Dot(color: ink, size: 6, pulse: true)
                        Text(snap.summary).font(.mono(12.5, .medium)).foregroundStyle(ink).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                        Text(open ? "⌄" : "›").font(.mono(14)).foregroundStyle(Ink.mute)
                    }
                    .padding(.vertical, 5)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if open {
                    HStack(alignment: .top, spacing: 10) {
                        Rectangle().fill(Ink.rule).frame(width: 1)
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(snap.inputs) { item in
                                Button { jump(item.tabId) } label: {
                                    activityRow(dotColor: Ink.rupture, title: item.question.isEmpty ? item.title : item.question, whereLabel: item.whereLabel, tag: "input")
                                        .padding(.vertical, 2)
                                        .contentShape(Rectangle())
                                }.buttonStyle(.plain)
                            }

                            ForEach(snap.agents) { agent in
                                Button { jump(agent.tabId) } label: {
                                    VStack(alignment: .leading, spacing: 3) {
                                        activityRow(dotColor: agent.hue, title: agent.title, whereLabel: agent.whereLabel)
                                        HStack(alignment: .top, spacing: 9) {
                                            Rectangle().fill(Ink.rule).frame(width: 1)
                                            VStack(alignment: .leading, spacing: 2) {
                                                ForEach(agent.processes) { proc in
                                                    HStack(alignment: .top, spacing: 6) {
                                                        Text(proc.verb).font(.mono(11.5, .medium)).foregroundStyle(Ink.fg).lineLimit(1)
                                                        if !proc.target.isEmpty {
                                                            Text(proc.target).font(.mono(11.5)).foregroundStyle(Ink.mute).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                                                        }
                                                    }
                                                }
                                            }
                                        }.padding(.leading, 3)
                                    }.contentShape(Rectangle())
                                }.buttonStyle(.plain)
                            }

                            ForEach(snap.unopened) { u in
                                Button {
                                    Task { if let out = try? await orb.ask("open", ["key": "i:" + u.instance], as: Outcome.self) { go(out) } }
                                } label: {
                                    activityRow(dotColor: u.hue, title: u.label, whereLabel: u.whereLabel, trailing: "open ›")
                                        .padding(.vertical, 2)
                                        .contentShape(Rectangle())
                                }.buttonStyle(.plain)
                            }
                        }
                    }
                    .padding(.leading, 3)
                    .padding(.bottom, 6)
                }
            }
        }
    }
}
