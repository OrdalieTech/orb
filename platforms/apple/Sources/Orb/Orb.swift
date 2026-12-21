import Foundation
import Observation
import OrbCore
import OrbKit
import UIKit

struct Failure: LocalizedError { let errorDescription: String? }

/// The app's side of `orb app` (`mitosis/view`): holds the synced view state, machines, default
/// models per machine, async-hydrated per-tab feeds backed by a coalesced `FeedStore`, embedded
/// Linux boot status, and typed intent helpers.
/// A machine's provider accounts as they were read, at a time (Unix ms).
struct AccountsRead {
    let at: Int64
    let accounts: [Account]
}

@MainActor @Observable final class Orb {
    /// Non-nil only when launched with `--demo <scene>` for automated App Store / docs screenshots.
    static let demoScene: DemoScene? = {
        let args = ProcessInfo.processInfo.arguments
        if let idx = args.firstIndex(of: "--demo"), idx + 1 < args.count {
            return DemoScene(rawValue: args[idx + 1].lowercased())
        }
        if let raw = ProcessInfo.processInfo.environment["ORB_DEMO_SCENE"], !raw.isEmpty {
            return DemoScene(rawValue: raw.lowercased())
        }
        return nil
    }()

    private(set) var state = ViewState.blank
    private(set) var home = Home.blank
    private(set) var defaults: [String: Tab] = [:]
    /// Each machine's provider accounts as last read, and when: Usage opens on them at once.
    var accountsRead: [String: AccountsRead] = [:]
    private(set) var linuxStatus: String = ""
    @ObservationIgnored private var demoBundle: DemoBundle? = nil
    @ObservationIgnored private var demoTermReadOnce = false
    @ObservationIgnored private var feeds: [String: Feed] = [:]
    @ObservationIgnored private var tabByID: [String: Tab] = [:]
    @ObservationIgnored private var machineByID: [String: Machine] = [:]
    @ObservationIgnored private var entryByTab: [String: Entry] = [:]
    @ObservationIgnored private var loadingDefaults: Set<String> = []
    @ObservationIgnored private let store = FeedStore()
    @ObservationIgnored private let writeQueue = DispatchQueue(label: "tech.ordalie.orb.pipe-write", qos: .userInitiated)
    @ObservationIgnored var alert: (_ tab: String, _ title: String, _ text: String) -> Void = { _, _, _ in }
    @ObservationIgnored private var input: FileHandle?
    @ObservationIgnored private var replies: [String: CheckedContinuation<Data, Error>] = [:]
    @ObservationIgnored private var asked = 0
    @ObservationIgnored private var visible = false
    @ObservationIgnored private var hasSentVisible = false
    @ObservationIgnored private var shown: [String] = []
    @ObservationIgnored private var previewed: [String] = []

    init() {
        signal(SIGPIPE, SIG_IGN)
        if Self.demoScene != nil {
            let bundle = DemoBundle.make(selfName: device)
            demoBundle = bundle
            state = bundle.state
            home = bundle.home
            tabByID = Dictionary(uniqueKeysWithValues: bundle.state.tabs.map { ($0.id, $0) })
            machineByID = Dictionary(uniqueKeysWithValues: bundle.home.machines.map { ($0.id, $0) })
            entryByTab = Self.index(bundle.home.entries)
            for (tabID, rows) in bundle.rowsByTab {
                let f = Feed()
                f.applyPatch(at: 0, new: rows, preserveOnTransientEmpty: false)
                feeds[tabID] = f
            }
            for m in bundle.home.machines {
                defaults[m.id] = Tab.defaultModel(peer: m.id, whereName: m.name, reply: bundle.modelsReply)
            }
            return
        }
        Task { await run() }
        Task { await pollLinuxStatus() }
    }

    private func pollLinuxStatus() async {
        var buf = [UInt8](repeating: 0, count: 256)
        for _ in 0..<180 {
            if !visible && state.up {
                try? await Task.sleep(for: .seconds(1))
                continue
            }
            let n = buf.withUnsafeMutableBytes { ptr -> CInt in
                guard let base = ptr.baseAddress?.assumingMemoryBound(to: CChar.self) else { return 0 }
                return OrbCore.OrbLinuxStatus(base, CInt(ptr.count))
            }
            let text = n > 0 ? String(decoding: buf.prefix(Int(n)), as: UTF8.self) : ""
            if text != linuxStatus { linuxStatus = text }
            let terminal = text.isEmpty && state.up
            let failed = text.localizedCaseInsensitiveContains("failed")
                || text.localizedCaseInsensitiveContains("unavailable")
                || text.localizedCaseInsensitiveContains("timed out")
            if terminal || failed { break }
            try? await Task.sleep(for: .milliseconds(450))
        }
    }

    private func run() async {
        var backoffSeconds: UInt64 = 1
        while !Task.isCancelled {
            let into = Pipe(), out = Pipe()
            let stop: () -> Void
            do { stop = try await Orb.start(into, out) } catch {
                state.summary = "orb did not start: \(error.localizedDescription)"
                try? await Task.sleep(for: .seconds(min(backoffSeconds, 10)))
                backoffSeconds = min(backoffSeconds * 2, 10)
                continue
            }
            backoffSeconds = 1
            input = into.fileHandleForWriting
            // Keep up to 4 open tabs warm (active + neighbors) to balance instant switching & battery.
            send("hello", ["budget": 4])
            send("visible", ["on": visible])
            hasSentVisible = true
            send("show", ["tabs": shown, "preview": previewed])
            for await m in Orb.messages(out.fileHandleForReading) { heard(m) }
            input = nil
            let pending = replies
            replies = [:]
            for (_, r) in pending { r.resume(throwing: Failure(errorDescription: "Orb restarted")) }
            stop()
            try? await Task.sleep(for: .seconds(1))
        }
    }

    private static func start(_ into: Pipe, _ out: Pipe) async throws -> () -> Void {
        let inputFD = dup(into.fileHandleForReading.fileDescriptor)
        let outputFD = dup(out.fileHandleForWriting.fileDescriptor)
        try into.fileHandleForReading.close()
        try out.fileHandleForWriting.close()
        let home = NSHomeDirectory()
        let name = device
        let bundle = Bundle.main.resourcePath ?? Bundle.main.bundlePath
        Thread.detachNewThread {
            _ = OrbCore.OrbApp(home, name, bundle, inputFD, outputFD)
        }
        return { try? into.fileHandleForWriting.close() }
    }

    private nonisolated static func messages(_ from: FileHandle) -> AsyncStream<Message> {
        AsyncStream { sink in
            Thread.detachNewThread {
                var buffer = Data()
                var scanOffset = 0
                var chunk = [UInt8](repeating: 0, count: 1 << 16)
                while true {
                    let n = read(from.fileDescriptor, &chunk, chunk.count)
                    if n < 0 {
                        if errno == EINTR { continue }
                        break
                    }
                    if n == 0 { break }
                    buffer.append(contentsOf: chunk[..<n])
                    var lineStart = 0
                    while let nl = buffer[scanOffset...].firstIndex(of: 10) {
                        if nl > lineStart, let m = Message(Data(buffer[lineStart..<nl])) {
                            sink.yield(m)
                        }
                        lineStart = nl + 1
                        scanOffset = lineStart
                    }
                    if lineStart > 0 {
                        if lineStart == buffer.count {
                            buffer.removeAll(keepingCapacity: true)
                        } else {
                            buffer = Data(buffer[lineStart...])
                        }
                        scanOffset = buffer.count
                    } else {
                        scanOffset = buffer.count
                    }
                }
                sink.finish()
            }
        }
    }

    private func heard(_ m: Message) {
        switch m {
        case .state(let s):
            if s != state {
                state = s
                tabByID = Dictionary(uniqueKeysWithValues: s.tabs.map { ($0.id, $0) })
            }
            if s.up {
                let activeIDs = Set(s.tabs.map(\.id))
                let stale = feeds.keys.filter { !activeIDs.contains($0) }
                for removed in stale {
                    feeds.removeValue(forKey: removed)
                    Task { await store.remove(tabID: removed) }
                }
                if !stale.isEmpty {
                    Task { await store.prune(keeping: activeIDs) }
                }
            }
        case .home(let h):
            if h != home {
                home = h
                machineByID = Dictionary(uniqueKeysWithValues: h.machines.map { ($0.id, $0) })
                entryByTab = Self.index(h.entries)
            }
        case .rows(let tabID, let at, let new):
            let f = feed(tabID)
            let t = tab(tabID)
            let transient = t == nil || !t!.loaded || !t!.sync.isEmpty || t!.asleep || t!.status.hasPrefix("opening")
            let changed = f.applyPatch(at: at, new: new, preserveOnTransientEmpty: transient)
            if changed {
                let snapshot = f.rows
                let streaming = t?.streaming == true || t?.busy == true
                Task { await store.scheduleSave(tabID: tabID, rows: snapshot, immediate: !streaming && snapshot.isEmpty) }
            }
        case .reply(let id, let line):
            replies.removeValue(forKey: id)?.resume(returning: line)
        case .alert(let tab, let title, let text):
            alert(tab, title, text)
        }
    }

    private func write(_ intent: [String: Any]) {
        guard let handle = input else { return }
        guard var data = try? JSONSerialization.data(withJSONObject: intent) else { return }
        data.append(10)
        let frame = data
        writeQueue.async {
            try? handle.write(contentsOf: frame)
        }
    }

    func send(_ name: String, _ args: [String: Any] = [:]) {
        guard demoBundle == nil else { return }
        write(args.merging(["do": name]) { a, _ in a })
    }

    func ask<T: Decodable & Sendable>(_ name: String, _ args: [String: Any] = [:], as: T.Type = Ignored.self) async throws -> T {
        if let demo = demoBundle {
            return try demoReply(name, demo: demo, as: T.self)
        }
        guard let handle = input else { throw Failure(errorDescription: "Orb is not running yet") }
        asked += 1
        let id = String(asked)
        let payload = args.merging(["do": name, "id": id]) { a, _ in a }
        guard var rawFrame = try? JSONSerialization.data(withJSONObject: payload) else {
            throw Failure(errorDescription: "failed to encode request")
        }
        rawFrame.append(10)
        let frame = rawFrame
        // Guard against oversized single-frame messages exceeding Go's 1 MiB scanner limit.
        if frame.count > (1 << 20) {
            throw Failure(errorDescription: "request exceeds 1 MB limit")
        }

        let line: Data = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { cont in
                replies[id] = cont
                writeQueue.async { [weak self] in
                    do {
                        try handle.write(contentsOf: frame)
                    } catch {
                        Task { @MainActor in
                            self?.replies.removeValue(forKey: id)?.resume(throwing: error)
                        }
                    }
                }
            }
        } onCancel: {
            Task { @MainActor [weak self] in
                self?.replies.removeValue(forKey: id)?.resume(throwing: CancellationError())
            }
        }

        let reply: Reply<T>
        if line.count > 16_384 {
            reply = try await Task.detached(priority: .userInitiated) {
                try JSONDecoder().decode(Reply<T>.self, from: line)
            }.value
        } else {
            reply = try JSONDecoder().decode(Reply<T>.self, from: line)
        }
        if let error = reply.error { throw Failure(errorDescription: error) }
        guard let result = reply.result ?? ((T.self as? Empty.Type)?.zero as? T) else {
            throw Failure(errorDescription: "no answer")
        }
        return result
    }

    func visible(_ on: Bool) {
        if hasSentVisible && visible == on { return }
        visible = on
        hasSentVisible = true
        send("visible", ["on": on])
        if !on {
            Task { await store.flushAll() }
        }
    }

    func show(_ tabs: [String], preview: [String] = []) {
        if tabs != shown || preview != previewed {
            shown = tabs
            previewed = preview
            send("show", ["tabs": tabs, "preview": preview])
        }
    }

    func tab(_ id: String?) -> Tab? {
        guard let id, !id.isEmpty else { return nil }
        _ = state // observe the state, which tabByID mirrors
        return tabByID[id]
    }

    func feed(_ tab: String) -> Feed {
        if let existing = feeds[tab] { return existing }
        let created = Feed()
        feeds[tab] = created
        // Hydrate cached transcript asynchronously off the main thread; live patches always win.
        Task { [weak created, store] in
            let cached = await store.load(tabID: tab)
            if !cached.isEmpty {
                created?.hydrateFromCache(cached)
            }
        }
        return created
    }

    /// The Home row a tab follows: its state, detail, device name and folder.
    func entry(tab id: String) -> Entry? {
        _ = home // observe Home, which entryByTab mirrors
        return id.isEmpty ? nil : entryByTab[id]
    }

    /// How a tab's conversation stands, as Home says it, or from the tab alone without a row.
    func kind(_ t: Tab) -> StampKind {
        if let e = entry(tab: t.id) { return StampKind(state: e.state) }
        if t.ask != nil { return .asking }
        return t.busy ? .working : .idle
    }

    private static func index(_ entries: [Entry]) -> [String: Entry] {
        var out: [String: Entry] = [:]
        for e in entries where !e.tab.isEmpty && out[e.tab] == nil { out[e.tab] = e }
        return out
    }

    func machine(_ id: String) -> Machine? {
        if id.isEmpty { return home.machines.first(where: \.here) }
        return machineByID[id]
    }

    func readDefault(peer: String, force: Bool = false) async {
        let target = peer.isEmpty ? state.here : peer
        guard !target.isEmpty else { return }
        if !force, defaults[target] != nil { return }
        guard loadingDefaults.insert(target).inserted else { return }
        defer { loadingDefaults.remove(target) }
        if let reply = try? await ask("models", ["machine": target], as: ModelsReply.self) {
            let whereName = machine(target)?.name ?? (target == state.here ? device : "device")
            defaults[target] = Tab.defaultModel(peer: target, whereName: whereName, reply: reply)
        }
    }

    func makeDefault(peer: String, model: String, level: String = "") async throws {
        let target = peer.isEmpty ? state.here : peer
        var args: [String: Any] = ["machine": target, "name": model]
        if !level.isEmpty { args["level"] = level }
        _ = try await ask("default", args)
        await readDefault(peer: target, force: true)
    }

    func word(_ t: Tab) -> String {
        if t.ask != nil { return "asks" }
        if t.busy { return "working" }
        if t.status.localizedCaseInsensitiveContains("stopped") || t.status.localizedCaseInsensitiveContains("aborted") { return "stopped" }
        if !t.online { return "offline" }
        if t.asleep { return "asleep" }
        return ""
    }

    func attach(machine: String, name: String, data: Data) async throws -> String {
        let target = machine.isEmpty ? state.here : machine
        let b64 = await Task.detached(priority: .userInitiated) {
            data.base64EncodedString()
        }.value
        let r = try await ask("attach", [
            "machine": target,
            "name": name,
            "data": b64,
        ], as: AttachReply.self)
        return r.path
    }

    private func demoReply<T: Decodable>(_ name: String, demo: DemoBundle, as: T.Type) throws -> T {
        switch name {
        case "models":
            if let r = demo.modelsReply as? T { return r }
        case "accounts":
            if let r = demo.accounts as? T { return r }
        case "providers":
            if let r = demo.providers as? T { return r }
        case "plugins":
            if let r = demo.plugins as? T { return r }
        case "mcp":
            if let r = demo.mcp as? T { return r }
        case "fs.list":
            if let r = demo.fsList as? T { return r }
        case "fs.read":
            if let r = demo.fsFile as? T { return r }
        case "terminal.open":
            demoTermReadOnce = false
            if let r = try JSONDecoder().decode(TerminalOpenReply.self, from: Data(#"{"terminal_id":"demo-term-1"}"#.utf8)) as? T { return r }
        case "terminal.read":
            let payload: String
            if !demoTermReadOnce {
                demoTermReadOnce = true
                let b64 = Data(demo.terminalOutput.utf8).base64EncodedString()
                payload = #"{"data":"\#(b64)","offset":\#(demo.terminalOutput.utf8.count),"done":true}"#
            } else {
                payload = #"{"data":"","offset":\#(demo.terminalOutput.utf8.count),"done":true}"#
            }
            if let r = try JSONDecoder().decode(TerminalReadReply.self, from: Data(payload.utf8)) as? T { return r }
        default:
            break
        }
        if let zero = (T.self as? Empty.Type)?.zero as? T { return zero }
        throw Failure(errorDescription: "unavailable in demo mode")
    }
}
