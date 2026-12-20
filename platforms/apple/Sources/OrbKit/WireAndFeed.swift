import Foundation
import Observation

/// Envelope for `{"t":"reply","id":"...","result":...,"error":...}` frames from `orb app`.
public struct Reply<T: Decodable & Sendable>: Decodable, Sendable {
    public let result: T?
    public let error: String?
}

/// Sentinel reply type for intents that carry no structured result payload.
public struct Ignored: Decodable, Empty, Sendable {
    public static let zero = Ignored()
    public init() {}
    public init(from _: Decoder) {}
}

/// A wire message from `orb app`, decoded cleanly via per-type payload structs.
public enum Message: Sendable {
    case state(ViewState)
    case home(Home)
    case rows(tab: String, at: Int, rows: [Row])
    case reply(id: String, line: Data)
    case alert(tab: String, title: String, text: String)

    private struct TypeTag: Decodable { let t: String }
    private struct RowsPayload: Decodable {
        @D var tab: String
        @D var at: Int
        @D var rows: [Row]
    }
    private struct ReplyTag: Decodable { @D var id: String }
    private struct AlertPayload: Decodable {
        @D var tab: String
        @D var title: String
        @D var text: String
    }

    public init?(_ line: Data) {
        let json = JSONDecoder()
        guard let tag = try? json.decode(TypeTag.self, from: line) else { return nil }
        do {
            switch tag.t {
            case "state":
                self = .state(try json.decode(ViewState.self, from: line))
            case "home":
                self = .home(try json.decode(Home.self, from: line))
            case "rows":
                let p = try json.decode(RowsPayload.self, from: line)
                self = .rows(tab: p.tab, at: p.at, rows: p.rows)
            case "reply":
                let p = try json.decode(ReplyTag.self, from: line)
                self = .reply(id: p.id, line: line)
            case "alert":
                let p = try json.decode(AlertPayload.self, from: line)
                self = .alert(tab: p.tab, title: p.title, text: p.text)
            default:
                return nil
            }
        } catch {
            fputs("orb-ios: decode \(tag.t) failed: \(error)\n", stderr)
            return nil
        }
    }
}

/// A followed conversation's rows, observed on their own, with optimistic `pendingSend` support,
/// incremental suffix patching, precomputed plain preview, and protection against blanking cached
/// transcripts during transient remote reopens.
@MainActor @Observable public final class Feed {
    public var rows: [Row] = []
    public var pendingSend: String? = nil
    /// While `pendingSend` waits behind a run: the view's note saying so (`queued · sends when this
    /// run ends`, `steering · lands after the current step`) and its row's key.
    public private(set) var pendingNote: String? = nil
    public private(set) var pendingNoteKey: String? = nil
    public private(set) var plainPreview: String = ""
    public private(set) var tailLines: String = ""
    public private(set) var revision: Int = 0
    @ObservationIgnored public private(set) var hasAuthoritativeData = false
    /// The rows there were when the message was sent: only a row not among them can be its echo.
    @ObservationIgnored private var pendingKnown: Set<String> = []
    /// The view took the message (`send` answered): any new user row is then its echo, even one
    /// the view could not tell from a peer's.
    @ObservationIgnored private var pendingAccepted = false

    public init() {}

    /// Marks an optimistic local user message. Only a user row that was not there when it was sent
    /// clears it: one with its text and not via `"mitosis"`, or, once the view took it, any. So
    /// repeating `"yes"` never clears from an older message, wherever the view's window starts.
    public func markPendingSend(_ text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        pendingKnown = Set(rows.map(\.k))
        pendingAccepted = false
        pendingSend = text
        pendingNote = nil
        pendingNoteKey = nil
        revision &+= 1
    }

    /// The view answered `send`: the message is its now.
    public func acceptPendingSend(_ text: String) {
        guard pendingSend == text else { return }
        pendingAccepted = true
        settlePending()
    }

    public func clearPendingSend(matching text: String? = nil) {
        if let text, pendingSend != text { return }
        if pendingSend != nil {
            pendingSend = nil
            pendingNote = nil
            pendingNoteKey = nil
            revision &+= 1
        }
    }

    private func settlePending() {
        guard let pending = pendingSend else { return }
        let normalized = pending.trimmingCharacters(in: .whitespacesAndNewlines)
        let fresh = rows.filter { !pendingKnown.contains($0.k) }
        let echoed = fresh.contains {
            $0.kind == "you" && (pendingAccepted || $0.via.isEmpty && $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == normalized)
        }
        if echoed {
            clearPendingSend()
            return
        }
        let waiting = fresh.last { $0.kind == "note" && ($0.text.hasPrefix("queued") || $0.text.hasPrefix("steering")) }
        if waiting?.k != pendingNoteKey {
            pendingNote = waiting?.text
            pendingNoteKey = waiting?.k
            revision &+= 1
        }
    }

    /// Hydrates cached rows asynchronously; never overwrites rows once an authoritative wire patch
    /// has arrived.
    public func hydrateFromCache(_ cached: [Row]) {
        guard !hasAuthoritativeData, rows.isEmpty, !cached.isEmpty else { return }
        rows = cached
        plainPreview = Self.computePreview(cached)
        tailLines = Self.computeTailLines(cached)
        revision &+= 1
    }

    /// Applies an incremental suffix patch from `orb app`. Returns `true` when rows changed.
    @discardableResult
    public func applyPatch(at: Int, new: [Row], preserveOnTransientEmpty: Bool) -> Bool {
        guard at >= 0 else { return false }
        if at == 0 && new.isEmpty && !rows.isEmpty && preserveOnTransientEmpty {
            return false
        }
        // First authoritative full snapshot replaces provisional cached rows cleanly.
        let keep: Int
        if !hasAuthoritativeData && at == 0 {
            keep = 0
        } else {
            keep = min(at, rows.count)
        }
        hasAuthoritativeData = true

        // Skip identical no-op replacement (avoids invalidating Conversation on duplicate snapshots).
        if keep + new.count == rows.count && Array(rows[keep...]) == new {
            return false
        }

        if keep == 0 {
            rows = new
        } else {
            rows.replaceSubrange(keep..., with: new)
        }
        plainPreview = Self.computePreview(rows)
        tailLines = Self.computeTailLines(rows)
        revision &+= 1

        settlePending()
        return true
    }

    private static func computeTailLines(_ rows: [Row]) -> String {
        let chunks: [String] = rows.suffix(8).compactMap { r in
            let raw: String
            switch r.kind {
            case "you":
                raw = "› " + r.text
            case "md":
                raw = r.block?.plainText ?? ""
            case "run":
                let label = r.now.isEmpty ? r.sayText : r.now
                raw = label.isEmpty ? "" : "· " + label
            case "peer":
                if let ex = r.exchange {
                    let s = !ex.text.isEmpty ? ex.text : (!ex.steps.isEmpty ? ex.steps : ex.status)
                    raw = s.isEmpty ? "" : "· " + s
                } else {
                    raw = ""
                }
            case "note":
                raw = r.text
            default:
                raw = ""
            }
            let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? nil : trimmed
        }
        let allLines = chunks.joined(separator: "\n").split(separator: "\n", omittingEmptySubsequences: false)
        return allLines.suffix(14).joined(separator: "\n")
    }

    private static func computePreview(_ rows: [Row]) -> String {
        for r in rows.reversed() {
            if let b = r.block {
                let trimmed = b.plainText.trimmingCharacters(in: .whitespacesAndNewlines)
                if !trimmed.isEmpty { return String(trimmed.prefix(240)) }
            } else if r.kind == "peer", let ex = r.exchange {
                let s = !ex.text.isEmpty ? ex.text : (!ex.steps.isEmpty ? ex.steps : ex.status)
                let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
                if !trimmed.isEmpty { return String(trimmed.prefix(240)) }
            } else if r.kind == "you", !r.text.isEmpty {
                return "› " + String(r.text.prefix(238))
            } else if r.kind == "run", !r.now.isEmpty {
                return String(r.now.prefix(240))
            } else if r.kind == "run", !r.say.isEmpty {
                return String(r.sayText.prefix(240))
            }
        }
        return ""
    }
}

/// Serialized, coalesced disk cache for conversation feeds: debounces rapid streaming saves so
/// disk I/O stays quiet at 120 Hz, flushes dirty feeds on backgrounding, and guarantees deletes
/// cancel any pending save so closed tabs are never resurrected on disk.
public actor FeedStore {
    private let dir: URL
    private let maxRows: Int
    private let debounceNanos: UInt64
    private var pendingRows: [String: [Row]] = [:]
    private var pendingTasks: [String: Task<Void, Never>] = [:]
    private var generations: [String: UInt64] = [:]

    public init(directory: URL? = nil, maxRows: Int = 120, debounceMilliseconds: UInt64 = 1200) {
        if let directory {
            self.dir = directory
        } else {
            let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
                ?? URL(fileURLWithPath: NSTemporaryDirectory())
            self.dir = base.appendingPathComponent("orb-feeds", isDirectory: true)
        }
        self.maxRows = maxRows
        self.debounceNanos = debounceMilliseconds * 1_000_000
        try? FileManager.default.createDirectory(at: self.dir, withIntermediateDirectories: true)
    }

    private func fileURL(for tabID: String) -> URL {
        let safe = tabID.replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "..", with: "_")
        return dir.appendingPathComponent(safe + ".json")
    }

    public func load(tabID: String) -> [Row] {
        guard let data = try? Data(contentsOf: fileURL(for: tabID)),
              let rows = try? JSONDecoder().decode([Row].self, from: data) else { return [] }
        return rows
    }

    /// Coalesces rapid streaming updates into one serialized write per tab.
    public func scheduleSave(tabID: String, rows: [Row], immediate: Bool = false) {
        guard !rows.isEmpty else {
            remove(tabID: tabID)
            return
        }
        let gen = (generations[tabID] ?? 0) &+ 1
        generations[tabID] = gen
        pendingRows[tabID] = Array(rows.suffix(maxRows))
        pendingTasks[tabID]?.cancel()
        if immediate || debounceNanos == 0 {
            pendingTasks[tabID] = nil
            writeIfCurrent(tabID: tabID, generation: gen)
            return
        }
        let delay = debounceNanos
        pendingTasks[tabID] = Task { [weak self] in
            try? await Task.sleep(nanoseconds: delay)
            guard !Task.isCancelled else { return }
            await self?.writeIfCurrent(tabID: tabID, generation: gen)
        }
    }

    /// Flushes every pending dirty tab immediately (e.g. when entering background).
    public func flushAll() {
        let dirty = pendingRows
        for (tabID, _) in dirty {
            pendingTasks[tabID]?.cancel()
            pendingTasks[tabID] = nil
            if let gen = generations[tabID] {
                writeIfCurrent(tabID: tabID, generation: gen)
            }
        }
    }

    public func remove(tabID: String) {
        generations[tabID] = (generations[tabID] ?? 0) &+ 1
        pendingTasks[tabID]?.cancel()
        pendingTasks[tabID] = nil
        pendingRows[tabID] = nil
        try? FileManager.default.removeItem(at: fileURL(for: tabID))
    }

    /// Removes orphaned cache files for tabs that are no longer open.
    public func prune(keeping activeIDs: Set<String>) {
        guard let urls = try? FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: nil) else { return }
        for url in urls where url.pathExtension == "json" {
            let name = url.deletingPathExtension().lastPathComponent
            if !activeIDs.contains(name) {
                try? FileManager.default.removeItem(at: url)
            }
        }
    }

    private func writeIfCurrent(tabID: String, generation: UInt64) {
        guard generations[tabID] == generation, let snapshot = pendingRows.removeValue(forKey: tabID) else { return }
        pendingTasks[tabID] = nil
        if let data = try? JSONEncoder().encode(snapshot) {
            try? data.write(to: fileURL(for: tabID), options: .atomic)
        }
    }
}

/// Pure state machine for Android-parity bottom-overscroll pull-up into Overview Grid View.
/// Arms only when a drag begins while already resting at the bottom so normal scrolling/flinging
/// to the bottom of a long conversation never triggers Grid View accidentally.
public struct BottomPullOverviewState: Equatable, Sendable {
    public let deadzone: CGFloat
    public let commit: CGFloat
    public private(set) var overscroll: CGFloat = 0
    public private(set) var armed: Bool = false
    public private(set) var eligible: Bool = false

    public init(deadzone: CGFloat = 18, commit: CGFloat = 86) {
        self.deadzone = deadzone
        self.commit = commit
    }

    public mutating func beginInteraction(atBottom: Bool) {
        eligible = atBottom
        if !atBottom {
            overscroll = 0
            armed = false
        }
    }

    /// Updates live bottom overscroll distance (in points). Returns `true` on the frame the pull
    /// crosses the commit detent (for tactile haptic feedback).
    public mutating func update(overscroll next: CGFloat, enabled: Bool) -> Bool {
        guard enabled, eligible else {
            overscroll = 0
            armed = false
            return false
        }
        let clamped = max(0, min(next, commit * 2.2))
        overscroll = clamped
        if !armed && clamped >= commit {
            armed = true
            return true
        }
        if armed && clamped < commit * 0.84 {
            armed = false
        }
        return false
    }

    /// Smooth rubber-band progress in `[0, 1]`, staying `0` inside the deadzone.
    public var dampedProgress: CGFloat {
        guard overscroll > deadzone, commit > deadzone else { return 0 }
        let effective = (overscroll - deadzone) / (commit - deadzone)
        let p: CGFloat
        if effective <= 1 {
            p = effective * 0.85
        } else {
            p = 0.85 + 0.15 * (1 - exp(-(effective - 1) * 1.8))
        }
        return min(max(p, 0), 1)
    }

    public mutating func finish() -> Bool {
        let shouldCommit = armed
        overscroll = 0
        armed = false
        eligible = false
        return shouldCommit
    }
}

/// Formats a token count compactly for instrument readouts (e.g. 42000 -> "42k", 42100 -> "42.1k").
public func formatCompactTokens(_ tokens: Int64) -> String {
    if tokens < 1_000 { return "\(tokens)" }
    if tokens < 1_000_000 {
        let tenths = tokens / 100
        if tenths % 10 == 0 { return "\(tenths / 10)k" }
        return String(format: "%.1fk", Double(tenths) / 10.0)
    }
    return String(format: "%.1fM", Double(tokens) / 1_000_000.0)
}

/// Fuzzy model filter matching Android's ModelSearch: token prefix/subsequence scoring.
public func fuzzyFilterModels(_ models: [String], query: String) -> [String] {
    let tokens = query.lowercased().split(whereSeparator: \.isWhitespace).map(String.init)
    guard !tokens.isEmpty else { return models }
    var scored: [(model: String, score: Int)] = []
    for m in models {
        let lower = m.lowercased()
        let name = m.split(separator: "/", maxSplits: 1).last.map(String.init)?.lowercased() ?? lower
        var total = 0
        var matched = true
        for tok in tokens {
            if name == tok { total += 120 }
            else if name.hasPrefix(tok) { total += 90 }
            else if lower.contains(tok) { total += 60 }
            else {
                var idx = name.startIndex
                var ok = true
                for ch in tok {
                    if let found = name[idx...].firstIndex(of: ch) {
                        idx = name.index(after: found)
                    } else {
                        ok = false; break
                    }
                }
                if ok { total += 25 } else { matched = false; break }
            }
        }
        if matched { scored.append((m, total)) }
    }
    return scored.sorted { a, b in a.score != b.score ? a.score > b.score : a.model < b.model }.map(\.model)
}
