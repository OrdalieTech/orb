import OrbKit
import SwiftUI

/// What runs in a conversation right now, for the running pill's list.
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
                    processes.append(LiveProcess(id: "\(r.k)-\(a.k)", verb: a.did, target: a.target))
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
