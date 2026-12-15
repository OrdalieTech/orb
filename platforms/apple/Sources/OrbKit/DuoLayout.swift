import CoreGraphics
import SwiftUI

/// High-level physical posture & layout mode for iPhone, iPad, and every phase of iPhone Duo.
public enum DuoLayoutMode: Equatable, Sendable {
    case compactPortrait
    case compactLandscape
    case expandedSplit(sidebarWidth: CGFloat)
    case bookSplit(leadingWidth: CGFloat, hingeGap: CGFloat)
    case tabletopSplit(topHeight: CGFloat, hingeGap: CGFloat)

    public var isCompact: Bool {
        switch self {
        case .compactPortrait, .compactLandscape: return true
        default: return false
        }
    }

    public var showsSidebar: Bool {
        switch self {
        case .expandedSplit, .bookSplit: return true
        default: return false
        }
    }

    public var isTabletop: Bool {
        if case .tabletopSplit = self { return true }
        return false
    }

    public var isBook: Bool {
        if case .bookSplit = self { return true }
        return false
    }
    /// Discrete posture category for root layout animations (never eases per-pixel resize).
    public enum PostureKind: Equatable, Sendable {
        case compactPortrait, compactLandscape, expandedSplit, bookSplit, tabletopSplit
    }

    public var kind: PostureKind {
        switch self {
        case .compactPortrait: return .compactPortrait
        case .compactLandscape: return .compactLandscape
        case .expandedSplit: return .expandedSplit
        case .bookSplit: return .bookSplit
        case .tabletopSplit: return .tabletopSplit
        }
    }
}

/// Live snapshot of the physical display, hinge posture, safe areas, and reserved regions on iPhone Duo.
public struct DuoGeometry: Equatable, Sendable {
    public var size: CGSize
    public var safeAreaInsets: EdgeInsets
    public var keyboardVisible: Bool
    public var horizontalCompact: Bool
    public var verticalCompact: Bool
    public var hingeState: HingePhase
    public var activeDivision: CGRect?
    public var hasInnerFold: Bool
    public var occlusions: [CGRect]
    public var verticalBarOnTrailing: Bool
    public var hasVerticalBarEdge: Bool

    public enum HingePhase: Equatable, Sendable {
        case none, closed, partiallyOpen, fullyOpen
    }

    public init(
        size: CGSize = .zero,
        safeAreaInsets: EdgeInsets = EdgeInsets(),
        keyboardVisible: Bool = false,
        horizontalCompact: Bool = true,
        verticalCompact: Bool = false,
        hingeState: HingePhase = .none,
        activeDivision: CGRect? = nil,
        hasInnerFold: Bool = false,
        occlusions: [CGRect] = [],
        verticalBarOnTrailing: Bool = false,
        hasVerticalBarEdge: Bool = false
    ) {
        self.size = size
        self.safeAreaInsets = safeAreaInsets
        self.keyboardVisible = keyboardVisible
        self.horizontalCompact = horizontalCompact
        self.verticalCompact = verticalCompact
        self.hingeState = hingeState
        self.activeDivision = activeDivision
        self.hasInnerFold = hasInnerFold
        self.occlusions = occlusions
        self.verticalBarOnTrailing = verticalBarOnTrailing
        self.hasVerticalBarEdge = hasVerticalBarEdge
    }

    /// Adaptive typography tuned for Iosevka Term Curly's tall cap-height.
    public var bodySize: CGFloat { mode.isCompact ? 13.5 : 14.5 }
    public var smallSize: CGFloat { mode.isCompact ? 12.0 : 12.5 }
    public var labelSize: CGFloat { mode.isCompact ? 11.0 : 11.5 }
    public var stageWidth: CGFloat {
        switch mode {
        case .expandedSplit(let s): return max(0, size.width - s)
        case .bookSplit(let l, let g): return max(0, size.width - l - g)
        default: return size.width
        }
    }
    public var stageHPad: CGFloat { stageWidth >= 500 ? 22 : 16 }

    /// True when iPhone Duo provides a dedicated vertical status/toolbar rail on the trailing edge.
    public var hasTrailingHardwareRail: Bool {
        let edgeAllows = hasVerticalBarEdge ? verticalBarOnTrailing : true
        return edgeAllows && safeAreaInsets.trailing >= 52 && !mode.isTabletop
    }

    /// Single source of truth for whether the floating trailing action rail is currently visible.
    /// Every top bar and header reads `!showsActionRail` so controls never disappear when typing.
    public var showsActionRail: Bool {
        hasTrailingHardwareRail && !keyboardVisible
    }

    /// Resolves the exact native layout mode from physical display geometry, size classes, hinge
    /// phase, and active reserved division regions — unaffected by software keyboard appearance.
    public var mode: DuoLayoutMode {
        if let div = activeDivision, size.width > 0, size.height > 0 {
            let isVerticalFold = div.height >= div.width
            if isVerticalFold {
                // Honor the physical hinge boundary directly so content never lands inside the crease.
                let leading = max(0, div.minX)
                let gap = max(div.width, 12)
                let trailing = size.width - (leading + gap)
                if leading >= 220 && trailing >= 240 {
                    return .bookSplit(leadingWidth: leading, hingeGap: gap)
                }
            } else {
                let topH = max(0, div.minY)
                let gap = max(div.height, 12)
                let bottomH = size.height - (topH + gap)
                if topH >= 160 && bottomH >= 150 {
                    return .tabletopSplit(topHeight: topH, hingeGap: gap)
                }
            }
        }

        let isOuterCompactLandscape = size.width > size.height
            && (size.height < 520 || verticalCompact)
            && hingeState != .fullyOpen
            && !hasInnerFold
        if isOuterCompactLandscape {
            return .compactLandscape
        }

        let wideEnough = (size.width >= 600 && size.height >= 520)
            || (!horizontalCompact && size.width >= 540 && size.height >= 500)
        if wideEnough || (hingeState == .fullyOpen && size.width >= 520) || (hasInnerFold && size.width >= 520) {
            // Apple Mail Duo proportion (~1/3 sidebar + ~2/3 chat stage), clamped cleanly.
            let preferred = size.width / 3.0
            let sidebar = min(max(preferred, 250), min(336, max(250, size.width - 340)))
            return .expandedSplit(sidebarWidth: sidebar)
        }

        return .compactPortrait
    }

    public var topLeadingOcclusionInset: CGFloat {
        guard size.width > 0 else { return 0 }
        let hit = occlusions.filter { $0.minY < 72 && $0.midX < size.width * 0.35 }
        return hit.map(\.maxX).max() ?? 0
    }

    public var topTrailingOcclusionInset: CGFloat {
        guard size.width > 0 else { return 0 }
        let hit = occlusions.filter { $0.minY < 72 && $0.midX > size.width * 0.65 }
        return hit.map { max(0, size.width - $0.minX) }.max() ?? 0
    }
}

/// Computes deterministic concrete column widths for Markdown tables inside a horizontal ScrollView.
/// SwiftUI Grid collapses row heights to 1 line when a horizontal ScrollView proposes nil width
/// alongside `maxWidth` + `fixedSize(vertical: true)`, causing wrapped cells to overlap neighbors.
/// Explicit finite column widths keep every row strictly as tall as its tallest wrapped cell.
public func tableColumnWidths(
    rows: [[[Span]]],
    fontSize: CGFloat,
    minWidth: CGFloat = 68,
    maxWidth: CGFloat = 260,
    horizontalPadding: CGFloat = 20
) -> [CGFloat] {
    let colCount = rows.map(\.count).max() ?? 0
    guard colCount > 0 else { return [] }
    // Iosevka Term Curly advance is ~0.58–0.62em including bold weight; use 0.64em for safe breathing room.
    let charAdvance = max(6, fontSize * 0.64)
    var widths = Array(repeating: minWidth, count: colCount)
    for row in rows {
        for c in 0..<row.count {
            let textLen = row[c].reduce(0) { $0 + $1.t.count }
            let natural = ceil(CGFloat(textLen) * charAdvance) + horizontalPadding
            let clamped = min(maxWidth, max(minWidth, natural))
            if clamped > widths[c] { widths[c] = clamped }
        }
    }
    return widths
}

