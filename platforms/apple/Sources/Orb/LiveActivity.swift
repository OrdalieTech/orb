import OrbKit
import SwiftUI

struct LiveProcess: Identifiable {
    let id: String
    let verb: String
    let target: String
}

struct LiveInput {
    let question: String
}

struct TabActivitySnapshot {
    let input: LiveInput?
    let processes: [LiveProcess]
    let summary: String

    var isEmpty: Bool { input == nil && processes.isEmpty }
}

func collectTabActivity(tab: Tab, rows: [Row]) -> TabActivitySnapshot {
    let input: LiveInput? = tab.ask.map { ask in
        let q = ask.title.isEmpty ? ask.message : ask.title
        return LiveInput(question: q.isEmpty ? "waiting for input" : q)
    }

    var processes: [LiveProcess] = []
    if !tab.processes.isEmpty {
        for proc in tab.processes {
            let detail = proc.target.isEmpty ? proc.detail : proc.target
            processes.append(LiveProcess(id: proc.id, verb: proc.verb.isEmpty ? proc.kind : proc.verb, target: detail))
        }
    } else {
        for (ri, r) in rows.enumerated() {
            if r.kind == "run", r.live {
                for a in r.actions where a.live && a.verb != "thought" {
                    processes.append(LiveProcess(id: "\(r.k)-\(a.k)", verb: a.verb.isEmpty ? "tool" : a.verb, target: a.target))
                }
            } else if r.kind == "peer", let ex = r.exchange, ex.live {
                if !ex.children.isEmpty {
                    for (ci, child) in ex.children.enumerated() where child.state == "running" || child.state.isEmpty {
                        let detail = !child.step.isEmpty ? child.step : child.prompt
                        processes.append(LiveProcess(id: "\(r.k)-c-\(ci)", verb: child.agent.isEmpty ? "subagent" : child.agent, target: detail))
                    }
                } else {
                    let detail = !ex.text.isEmpty ? ex.text : (!ex.steps.isEmpty ? ex.steps : ex.status)
                    processes.append(LiveProcess(id: "\(r.k)-ex-\(ri)", verb: ex.who.isEmpty ? "subagent" : ex.who, target: detail))
                }
            }
        }
    }

    var parts: [String] = []
    if let input {
        parts.append("input")
        if !input.question.isEmpty { parts.append(input.question) }
    }
    for proc in processes.prefix(3) {
        parts.append(proc.target.isEmpty ? proc.verb : "\(proc.verb): \(proc.target)")
    }
    if processes.count > 3 { parts.append("+\(processes.count - 3)") }

    return TabActivitySnapshot(input: input, processes: processes, summary: parts.joined(separator: " · "))
}

struct LiveActivityBar: View {
    let snapshot: TabActivitySnapshot
    @State private var open = false

    var body: some View {
        let snap = snapshot
        if !snap.isEmpty {
            let ink = snap.input == nil ? Ink.fg : Ink.amber
            VStack(alignment: .leading, spacing: 0) {
                Button {
                    withAnimation(.easeInOut(duration: 0.18)) { open.toggle() }
                } label: {
                    HStack(spacing: 7) {
                        Dot(color: ink, size: 6, pulse: true)
                        Text(snap.summary)
                            .font(.mono(12.5, .medium))
                            .foregroundStyle(ink)
                            .lineLimit(1)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        ChevronIcon(dir: open ? .down : .right, color: Ink.mute, size: 11)
                    }
                    .padding(.vertical, 6)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if open {
                    VStack(alignment: .leading, spacing: 5) {
                        if let item = snap.input {
                            HStack(alignment: .top, spacing: 6) {
                                Text("input").font(.mono(11.5, .semibold)).foregroundStyle(Ink.amber).lineLimit(1)
                                Text(item.question).font(.mono(11.5, .medium)).foregroundStyle(Ink.fg).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                            }
                        }
                        ForEach(snap.processes) { proc in
                            HStack(alignment: .top, spacing: 6) {
                                Text(proc.verb).font(.mono(11.5, .medium)).foregroundStyle(Ink.fg).lineLimit(1)
                                if !proc.target.isEmpty {
                                    Text(proc.target).font(.mono(11.5)).foregroundStyle(Ink.mute).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                                }
                            }
                        }
                    }
                    .padding(.leading, 4)
                    .padding(.bottom, 6)
                }
            }
        }
    }
}
