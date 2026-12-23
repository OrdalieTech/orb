import Foundation

// Portable wire models for `orb app` (`mitosis/view`), matching v0.34.7 byte-for-byte.
// Go omits empty fields on the wire, so `@D` supplies their zero values.

public protocol Empty {
    static var zero: Self { get }
}
public extension Empty where Self: Decodable {
    static var zero: Self { Self.blank }
}
extension String: Empty { public static var zero: String { "" } }
extension Bool: Empty { public static var zero: Bool { false } }
extension Int: Empty { public static var zero: Int { 0 } }
extension Int64: Empty { public static var zero: Int64 { 0 } }
extension Double: Empty { public static var zero: Double { 0 } }
extension Array: Empty { public static var zero: [Element] { [] } }
extension Dictionary: Empty { public static var zero: [Key: Value] { [:] } }

@propertyWrapper public struct D<T: Decodable & Empty & Equatable>: Decodable, Equatable {
    public var wrappedValue: T
    public init(wrappedValue: T) { self.wrappedValue = wrappedValue }
    public init(from decoder: Decoder) throws { wrappedValue = try T(from: decoder) }
}

extension D: Encodable where T: Encodable {
    public func encode(to encoder: Encoder) throws { try wrappedValue.encode(to: encoder) }
}

extension D: Sendable where T: Sendable {}
extension D: Hashable where T: Hashable {}

public extension Decodable {
    static var blank: Self { try! JSONDecoder().decode(Self.self, from: Data("{}".utf8)) }
}

public extension KeyedDecodingContainer {
    func decode<T>(_ type: D<T>.Type, forKey key: Key) throws -> D<T> {
        try decodeIfPresent(type, forKey: key) ?? D(wrappedValue: T.zero)
    }
}

public func namedTitle(_ title: String) -> String {
    let raw = title.isEmpty ? "new session" : title
    return raw.prefix(1).uppercased() + raw.dropFirst()
}

public struct Command: Decodable, Equatable, Hashable, Sendable {
    @D public var name: String
    @D public var hint: String
    @D public var now: Bool
}

/// A model a conversation can run on; the view lists them best first within each provider.
public struct Model: Decodable, Equatable, Identifiable, Sendable {
    /// `provider/model`.
    @D public var id: String
    @D public var name: String
    /// Its Artificial Analysis Intelligence Index, 0 until it is measured.
    @D public var score: Double
    /// Listed only by a search or once the older models are unfolded.
    @D public var older: Bool

    public var provider: String { String(id.prefix { $0 != "/" }) }
}

public struct Ask: Decodable, Hashable, Sendable {
    @D public var id: String
    @D public var owner: String
    @D public var title: String
    @D public var message: String
    @D public var choices: [String]
    @D public var free: Bool
    @D public var multi: Bool
    public init(id: String, owner: String, title: String, message: String, choices: [String], free: Bool, multi: Bool) {
        self.id = id; self.owner = owner; self.title = title; self.message = message
        self.choices = choices; self.free = free; self.multi = multi
    }
}

public struct PluginSlot: Decodable, Equatable, Hashable, Sendable {
    @D public var key: String
    @D public var lines: [String]
    @D public var alarm: Bool
}

public struct LiveProc: Decodable, Equatable, Hashable, Identifiable, Sendable {
    @D public var id: String
    @D public var kind: String
    @D public var verb: String
    @D public var target: String
    @D public var detail: String
    @D public var state: String
    /// When it began, Unix ms; 0 when unknown.
    @D public var started: Int64

    public var ended: Bool { state == "completed" || state == "failed" }
}

/// A message sent during a run that has not landed yet: a steer lands after the current step.
public struct Queued: Decodable, Equatable, Hashable, Sendable {
    @D public var text: String
    @D public var steer: Bool
}

public struct Window: Decodable, Equatable, Hashable, Sendable {
    @D public var name: String
    @D public var left: Double
    @D public var resets: Int64
    /// Window length in ms when its name says it (5h, 7d); 0 for rolling or monthly windows.
    @D public var span: Int64
}

/// Characters per second a conversation streamed, one sample per 10 s period, oldest first; the
/// newest sample ends at `at` (Unix ms, a multiple of 10 000 on this device's clock).
public struct Trace: Decodable, Equatable, Hashable, Sendable {
    @D public var at: Int64
    @D public var cps: [Int]
}

public struct Usage: Decodable, Equatable, Sendable {
    @D public var plan: String
    @D public var at: Int64
    @D public var windows: [Window]
}

public struct Tab: Decodable, Equatable, Identifiable, Sendable {
    @D public var id: String
    @D public var title: String
    @D public var peer: String
    @D public var `where`: String
    @D public var remote: Bool
    @D public var cwd: String
    @D public var busy: Bool
    /// While a run is under way, when it began (Unix ms, Orb clock); 0 when unknown.
    @D public var since: Int64
    public var trace: Trace?
    @D public var acting: Bool
    @D public var online: Bool
    @D public var asleep: Bool
    @D public var loaded: Bool
    @D public var earlier: Bool
    @D public var streaming: Bool
    @D public var status: String
    @D public var sync: String
    @D public var model: String
    @D public var thinking: String
    @D public var levels: [String]
    @D public var context: Double
    @D public var tokens: Int64
    @D public var context_window: Int64
    @D public var cost: Double
    public var usage: Usage?
    public var ask: Ask?
    @D public var slots: [PluginSlot]
    @D public var processes: [LiveProc]
    /// The run has answered, but its turn stays open on background work.
    @D public var waiting: Bool
    @D public var queued: [Queued]
    @D public var unread: Int
    @D public var commands: [Command]
    @D public var models: [Model]
}

public extension Tab {
    var displayName: String { namedTitle(title) }

    /// What runs now: the newest tool under way or, waiting, the newest background task.
    var current: LiveProc? {
        processes.reversed().filter { !$0.ended && (waiting ? $0.kind != "tool" : $0.kind == "tool") }.max { $0.started < $1.started }
    }

    /// What the live line says, in the present: `running go test ./...`, `writing` while the answer
    /// streams, `thinking` before any tool, `waiting on review the diff`.
    var step: String {
        guard let p = current else { return waiting ? "waiting" : streaming ? "writing" : "thinking" }
        return waiting ? "waiting on " + (p.target.isEmpty ? p.verb : p.target) : p.target.isEmpty ? p.verb : p.verb + " " + p.target
    }

    /// The work group under way among `rows`: the last turn's newest one with a step running, else
    /// the one the turn ends on, between two steps. Nil when the live line stands alone.
    func liveGroup(in rows: [Row]) -> String? {
        guard !waiting else { return nil }
        let turn = rows.lastIndex { $0.kind == "you" }.map { rows[($0 + 1)...] } ?? rows[...]
        return (turn.last { $0.kind == "run" && $0.live } ?? turn.last.flatMap { $0.kind == "run" ? $0 : nil })?.k
    }

    /// A step under way as the view words its process: `running go test ./...`.
    func doing(_ a: Action) -> String {
        if a.verb == "thought" { return "thinking" }
        let p = processes.first { $0.id == "tool:" + a.k }
        return [p?.verb ?? a.did, p?.target ?? a.target].filter { !$0.isEmpty }.joined(separator: " ")
    }

    /// Every process that is not already a step of `rows`: subagents, jobs, peers. The view keeps
    /// what ended: only this run's is listed, before what still runs.
    func beside(_ rows: [Row]) -> [LiveProc] {
        let steps = Set(rows.flatMap(\.actions).map { "tool:" + $0.k })
        let others = processes.filter { !steps.contains($0.id) }
        return others.filter { $0.ended && since > 0 && $0.started >= since } + others.filter { !$0.ended }
    }

    var emptyLabel: String {
        if asleep { return "asleep · a message wakes it" }
        return loaded ? "ready" : "loading…"
    }

    /// The model in use as people say it, or its short id while the list doesn't hold it.
    var modelName: String {
        if let name = models.first(where: { $0.id == model })?.name, !name.isEmpty { return name }
        if let slash = model.firstIndex(of: "/") { return String(model[model.index(after: slash)...]) }
        return model
    }

    var providerID: String {
        guard let slash = model.firstIndex(of: "/") else { return "" }
        return String(model[..<slash])
    }

    /// The model list by provider: the current models, the one in use and the `fallback` one new
    /// conversations start on; with `older`, all of them.
    func catalog(fallback: String = "", older: Bool = false) -> [(provider: String, models: [Model])] {
        var order: [String] = []
        var grouped: [String: [Model]] = [:]
        for m in models where older || !m.older || m.id == model || m.id == fallback {
            if grouped[m.provider] == nil { order.append(m.provider) }
            grouped[m.provider, default: []].append(m)
        }
        return order.map { ($0, grouped[$0] ?? []) }
    }

    static func defaultModel(peer: String, whereName: String, reply: ModelsReply) -> Tab {
        var t = Tab.blank
        t.peer = peer
        t.where = whereName
        t.model = reply.default
        t.thinking = reply.thinking
        t.levels = reply.levels
        t.models = reply.models
        t.loaded = true
        return t
    }
}

public struct ModelsReply: Decodable, Equatable, Empty, Sendable {
    @D public var models: [Model]
    @D public var `default`: String
    @D public var thinking: String
    @D public var levels: [String]
}

public struct Claim: Decodable, Equatable, Sendable {
    @D public var invitation: String
    @D public var claimant: String
    public var id: String { invitation }
}

public struct Invitation: Decodable, Equatable, Sendable {
    @D public var code: String
    @D public var expires: Int64
    @D public var browser_code: String
    @D public var browser_url: String
    @D public var browser_remote: Bool
}

public struct Option: Decodable, Equatable, Hashable, Sendable {
    @D public var id: String
    @D public var label: String
}

public struct Prompt: Decodable, Equatable, Sendable {
    @D public var kind: String
    @D public var message: String
    @D public var placeholder: String
    @D public var options: [Option]
    @D public var allow_empty: Bool
}

public struct Login: Decodable, Equatable, Sendable {
    @D public var machine: String
    @D public var provider: String
    @D public var state: String
    @D public var url: String
    @D public var instructions: String
    @D public var code: String
    @D public var detail: String
    public var prompt: Prompt?
}

public struct ClientPrefs: Decodable, Equatable, Empty, Sendable {
    @D public var theme: String
}

public struct ViewState: Decodable, Equatable, Sendable {
    @D public var `self`: String
    @D public var up: Bool
    @D public var tabs: [Tab]
    public var claim: Claim?
    public var invitation: Invitation?
    @D public var joining: String
    @D public var launching: String
    public var login: Login?
    @D public var acting: Bool
    @D public var summary: String
    @D public var latest: String
    @D public var commands: [Command]
    @D public var prefs: ClientPrefs
}

public extension ViewState {
    var here: String { self.`self` }
    func behind(_ version: String) -> Bool {
        !version.isEmpty && !latest.isEmpty && latest.compare(version, options: .numeric) == .orderedDescending
    }
}

public struct Running: Decodable, Equatable, Hashable, Sendable {
    @D public var instance: String
    @D public var label: String
    @D public var busy: Bool
}

public struct Folder: Decodable, Equatable, Hashable, Sendable {
    @D public var cwd: String
    @D public var threads: Int
    @D public var modified: Int64
    @D public var live: Bool
}

public struct Machine: Decodable, Equatable, Identifiable, Sendable {
    @D public var id: String
    @D public var name: String
    @D public var `self`: Bool
    @D public var connected: Bool
    @D public var reading: Bool
    @D public var stale: Bool
    @D public var version: String
    @D public var launch: Bool
    @D public var outdated: Bool
    @D public var hue: Int
    @D public var running: [Running]
    @D public var folders: [Folder]
    /// Each provider's plan windows on this device, as its conversations read them last.
    @D public var plans: [String: Usage]
    public var spend: Spend?
}

public extension Machine {
    var here: Bool { self.`self` }

    /// Providers paid by API key that no account of `accounts` lists, the dearest first.
    func spendOnly(_ accounts: [Account]) -> [(provider: String, spent: Double)] {
        (spend?.providers ?? [:])
            .filter { p, n in n > 0 && plans[p]?.windows.isEmpty != false && !accounts.contains { $0.provider == p } }
            .sorted { ($0.value, $1.key) > ($1.value, $0.key) }
            .map { ($0.key, $0.value) }
    }
}

/// What a device's conversations of the last 7 days cost, in US dollars by provider.
public struct Spend: Decodable, Equatable, Sendable {
    @D public var providers: [String: Double]
}

/// The usage of the provider a model runs on, never another's (docs/DESIGN.md, Plan or spend): the
/// conversation's own windows, else that provider's plan on the device, else what the device spent
/// on it this week; nil with none of them.
public struct Meter: Equatable, Sendable {
    public let provider: String
    public var plan: Usage?
    public var spent = 0.0

    public init?(_ tab: Tab?, on machine: Machine?) {
        guard let tab else { return nil }
        provider = tab.providerID
        if let own = tab.usage, !own.windows.isEmpty {
            plan = own
        } else if let known = machine?.plans[provider], !known.windows.isEmpty {
            plan = known
        } else {
            spent = machine?.spend?.providers[provider] ?? 0
            if spent <= 0 { return nil }
        }
    }
}

/// `$4.21` under $100, `$128` from there, `<$0.01` below a cent.
public func dollars(_ n: Double) -> String {
    if n < 0.01 { return "<$0.01" }
    let cents = (n * 100).rounded() / 100
    return cents < 100 ? String(format: "$%.2f", cents) : "$\(Int(n.rounded()))"
}

public struct Entry: Decodable, Equatable, Identifiable, Sendable {
    @D public var key: String
    @D public var title: String
    @D public var machine: String
    /// The device's name as this app shows it.
    @D public var `where`: String
    /// The device's hue 1...8; 0 is this device without a pinned hue.
    @D public var hue: Int
    @D public var cwd: String
    /// Last element of `cwd`.
    @D public var folder: String
    /// Latest activity, Unix ms; 0 when none is known.
    @D public var modified: Int64
    /// asking, working, failed, done or idle.
    @D public var state: String
    /// While working, when the run began (Unix ms); 0 when unknown.
    @D public var since: Int64
    /// The question, the running step, the error or the first line of the last answer.
    @D public var detail: String
    @D public var live: Bool
    @D public var asks: Bool
    /// The loaded tab's id; empty while the view has it unloaded.
    @D public var tab: String
    /// Answers that finished out of sight since it was last shown.
    @D public var unread: Int
    @D public var unstored: Bool
    @D public var deletable: Bool
    /// The conversation whose agent started this one; nil when a person started it.
    public var from: Origin?
    public var id: String { key }
}

/// The conversation that started another: its entry key when known, and who it is
/// ("MacBook Pro · Better-orb").
public struct Origin: Decodable, Equatable, Hashable, Sendable {
    @D public var key: String
    @D public var who: String
}

public struct Home: Decodable, Equatable, Sendable {
    @D public var machines: [Machine]
    @D public var entries: [Entry]
    /// How many conversations past Home's month are not listed; `older` asks for the next ones.
    @D public var older: Int
}

public struct ArchivedReply: Decodable, Equatable, Empty, Sendable {
    @D public var entries: [Entry]
}

public struct Span: Codable, Equatable, Hashable, Sendable {
    @D public var t: String
    @D public var b: Bool
    @D public var i: Bool
    @D public var c: Bool
    @D public var s: Bool
    @D public var h: String
}

public struct Block: Codable, Equatable, Sendable {
    @D public var type: String
    @D public var level: Int
    @D public var mark: String
    @D public var depth: Int
    @D public var spans: [Span]
    @D public var lang: String
    @D public var text: String
    @D public var blocks: [Block]
    @D public var rows: [[[Span]]]
    /// An image block's path or web address, as the Markdown wrote it.
    @D public var src: String
}

public struct Action: Codable, Equatable, Identifiable, Sendable {
    @D public var k: String
    @D public var verb: String
    /// The step as its list and timeline say it: read, edited, ran…
    @D public var did: String
    @D public var target: String
    @D public var result: String
    @D public var live: Bool
    @D public var failed: Bool
    /// How long a finished tool step ran, as its Orb timed it; nil when unknown (0 is real).
    public var ms: Int64?
    /// While live, when the step started (Unix ms, this device's clock); 0 when unknown.
    @D public var started: Int64
    public var id: String { k }
}

public struct ExchangeChild: Codable, Equatable, Hashable, Sendable {
    @D public var agent: String
    @D public var prompt: String
    @D public var step: String
    @D public var state: String
    @D public var error: Bool
}

public struct Exchange: Codable, Equatable, Sendable {
    @D public var dir: String
    @D public var scope: String
    @D public var who: String
    @D public var peer: String
    @D public var session: String
    @D public var text: String
    @D public var status: String
    @D public var reply: String
    @D public var steps: String
    @D public var live: Bool
    @D public var failed: Bool
    @D public var children: [ExchangeChild]
}

public struct Row: Codable, Equatable, Identifiable, Sendable {
    @D public var k: String
    @D public var kind: String
    @D public var text: String
    @D public var via: String
    @D public var alarm: Bool
    @D public var images: [String]
    public var block: Block?
    public var exchange: Exchange?
    @D public var live: Bool
    /// A run's finished steps as one sentence the view wrote ("Read 3 files, edited `bucket.go`"):
    /// spans with `c` set name a file, command, pattern, page or tool. Empty until a step is done.
    @D public var say: [Span]
    /// Tests the group's last test run reported passing.
    @D public var passed: Int
    /// Tests that run reported failing; with no counts reported, the steps that failed.
    @D public var failed: Int
    /// A step failed: the step list opens by itself.
    @D public var open: Bool
    /// The finished steps' durations added up; nil when a finished tool call was not timed.
    public var ms: Int64?
    @D public var now: String
    @D public var actions: [Action]
    @D public var entry_id: String
    @D public var branch: Int
    @D public var branches: [String]
    public var id: String { k }
}

/// A run row as its work line draws it. The words come from the view; nothing here composes them.
public extension Row {
    /// The sentence as plain text.
    var sayText: String { say.map(\.t).joined() }

    /// 承認: the group is done and its last test run reported passes and no failures.
    var approved: Bool { !live && passed > 0 && failed == 0 }

    /// The collapsed line has something to say: the finished steps, or once done, an outcome.
    var hasWorkLine: Bool { !say.isEmpty || (!live && (passed > 0 || failed > 0)) }

    /// Whether the step list shows: the person's own choice once they made one, else while the group
    /// is `live`, where a step failed (the view's `open`), or while it is `held` open.
    func stepsOpen(chosen: Bool?, live: Bool, held: Bool = false) -> Bool { chosen ?? (open || live || held) }

    /// The last `n` steps, those under way at the end and never left out. One step alone is never
    /// left out: its row takes the room of the words that would hide it.
    func lastSteps(_ n: Int) -> [Action] {
        guard actions.count > n + 1 else { return actions.filter { !$0.live } + actions.filter(\.live) }
        let running = actions.filter(\.live)
        return actions.filter { !$0.live }.suffix(max(0, n - running.count)) + running
    }
}

public struct Method: Decodable, Equatable, Hashable, Sendable {
    @D public var auth: String
    @D public var label: String
    @D public var about: String
    @D public var account: Bool
}

public struct Provider: Decodable, Equatable, Identifiable, Sendable {
    @D public var id: String
    @D public var name: String
    @D public var methods: [Method]
    @D public var models: Int
    @D public var ready: Bool
    @D public var holds: String
    @D public var status: String
    @D public var source: String
    public init(id: String, name: String, methods: [Method], models: Int, ready: Bool, holds: String, status: String, source: String) {
        self.id = id; self.name = name; self.methods = methods; self.models = models
        self.ready = ready; self.holds = holds; self.status = status; self.source = source
    }
}

public struct Account: Decodable, Equatable, Sendable {
    @D public var provider: String
    @D public var provider_name: String
    @D public var id: String
    @D public var name: String
    @D public var active: Bool
    @D public var plan: String
    @D public var windows: [Window]
    /// `refused` or `limit` while Orb leaves it out, when it tries it again, and what its provider said.
    @D public var paused: String
    @D public var due: Int64
    @D public var refusal: String

    /// A refused login signs in again here; the machine's own is renewed where it was made.
    public var reconnects: Bool { paused == "refused" && id != "ambient" }
    /// The windows worth drawing: the last ones read say nothing about a login that no longer works.
    public var drawn: [Window] { paused == "refused" ? [] : windows }
}

public struct Plugin: Decodable, Equatable, Identifiable, Sendable {
    @D public var name: String
    @D public var on: Bool
    @D public var about: String
    @D public var choices: [Choice]
    public var id: String { name }
}

public struct Choice: Decodable, Equatable, Hashable, Sendable {
    @D public var key: String
    @D public var values: [String]
    @D public var value: String
}

public struct Completion: Decodable, Equatable, Hashable, Sendable {
    @D public var text: String
    @D public var label: String
    @D public var detail: String
}

public struct MCPServer: Decodable, Identifiable, Equatable, Sendable {
    @D public var name: String
    @D public var transport: String
    @D public var target: String
    @D public var url: String
    @D public var command: String
    @D public var args: [String]
    @D public var enabled: Bool
    @D public var oauth: Bool
    @D public var signed_in: Bool
    @D public var synced: Bool
    @D public var description: String
    public var id: String { name }
}

public struct MCPListReply: Decodable, Equatable, Empty, Sendable {
    @D public var servers: [MCPServer]
    @D public var errors: [String]
}

public struct FsEntry: Decodable, Equatable, Identifiable, Sendable {
    @D public var name: String
    @D public var dir: Bool
    @D public var size: Int64
    @D public var mod_time: Int64
    @D public var git: Bool
    public var id: String { (dir ? "d:" : "f:") + name }
}

public struct FsList: Decodable, Equatable, Empty, Sendable {
    @D public var path: String
    @D public var parent: String
    @D public var entries: [FsEntry]
}

public extension Block {
    /// Lightweight plain-text projection without UIKit or NSAttributedString allocations.
    var plainText: String {
        switch type {
        case "code", "art":
            return text
        case "quote":
            return blocks.map(\.plainText).filter { !$0.isEmpty }.joined(separator: "\n")
        case "table":
            return rows.map { $0.map { $0.map(\.t).joined() }.joined(separator: " · ") }.joined(separator: "\n")
        case "rule":
            return ""
        default:
            if !spans.isEmpty { return spans.map(\.t).joined() }
            return text
        }
    }
}

public struct FsFile: Decodable, Equatable, Empty, Sendable {
    @D public var path: String
    @D public var name: String
    @D public var size: Int64
    @D public var mod_time: Int64
    @D public var binary: Bool
    @D public var mime: String
    @D public var content: String
}

public struct FsWriteReply: Decodable, Equatable, Empty, Sendable {
    @D public var path: String
    @D public var size: Int64
    @D public var mod_time: Int64
}

public struct FsMatch: Decodable, Equatable, Identifiable, Sendable {
    @D public var path: String
    @D public var rel: String
    @D public var name: String
    @D public var dir: Bool
    @D public var size: Int64
    @D public var mod_time: Int64
    public var id: String { (dir ? "d:" : "f:") + path }
}

public struct FsFindReply: Decodable, Equatable, Empty, Sendable {
    @D public var matches: [FsMatch]
}

public struct AttachReply: Decodable, Equatable, Empty, Sendable {
    @D public var path: String
}

public struct ImageReply: Decodable, Equatable, Empty, Sendable {
    @D public var data: String
}

public struct TerminalOpenReply: Decodable, Equatable, Empty, Sendable {
    @D public var terminal_id: String
}

public struct TerminalReadReply: Decodable, Equatable, Empty, Sendable {
    @D public var data: String
    @D public var offset: Int64
    @D public var done: Bool
}

public struct SpreadHost: Decodable, Equatable, Identifiable, Sendable {
    @D public var alias: String
    @D public var hostname: String
    @D public var user: String
    @D public var port: Int
    public var id: String { alias }
}

public struct SpreadInfoReply: Decodable, Equatable, Empty, Sendable {
    @D public var machine: String
    @D public var machine_name: String
    @D public var ssh_hosts: [SpreadHost]
}

public struct Outcome: Decodable, Empty, Sendable {
    @D public var tab: String
    @D public var nav: String
    @D public var copy: String
}
