import Foundation

/// A list's order as a finger may see it (docs/DESIGN.md, Motion, "Sidebar order"): the true order
/// held still while the list is held (a finger down, the list scrolling, a search open) and for
/// `settle` seconds after, then given way to at most once every `every` seconds, so a row never
/// moves between seeing it and tapping it. What leaves goes at once; what arrives while held waits
/// at the end. The view always serves the true order; holding is the app's. Android: `ui/Order.kt`.
public struct HeldOrder<K: Hashable> {
    public var settle: TimeInterval
    public var every: TimeInterval
    private var shown: [K]? = nil
    private var truth: [K] = []
    private var held = false
    private var touched = -Double.greatestFiniteMagnitude / 2
    private var applied = -Double.greatestFiniteMagnitude / 2

    public init(settle: TimeInterval = 1.5, every: TimeInterval = 2) {
        self.settle = settle
        self.every = every
    }

    /// What to show of `truth` at `now` (seconds); `holding` while a finger is down, the list
    /// scrolls or a search is open.
    public mutating func order(_ truth: [K], now: TimeInterval, holding: Bool) -> [K] {
        self.truth = truth
        // Holding counts as touching for as long as it lasts, so the wait starts when it ends.
        if holding || held { touched = now }
        held = holding
        let kept = shown.map { Self.keep($0, truth) } ?? truth
        let free = !holding && now - touched >= settle && now - applied >= every
        if free && kept != truth {
            applied = now
            shown = truth
        } else {
            shown = kept
        }
        return shown ?? truth
    }

    /// How long until the true order may show, for the caller to ask again then; nil when it shows.
    public func wait(now: TimeInterval) -> TimeInterval? {
        guard let shown, shown != truth else { return nil }
        return Swift.max(0, Swift.max(touched + settle, applied + every) - now)
    }

    /// `shown` as far as `truth` still has it, in its own order, then what `truth` adds, in its.
    public static func keep(_ shown: [K], _ truth: [K]) -> [K] {
        let now = Set(truth)
        let kept = shown.filter { now.contains($0) }
        let seen = Set(kept)
        return kept + truth.filter { !seen.contains($0) }
    }
}
