import OrbKit
import SwiftUI
import UIKit

/// Environment key sharing the live `DuoGeometry` down the entire SwiftUI hierarchy.
private struct DuoGeometryKey: EnvironmentKey {
    static let defaultValue = DuoGeometry()
}

extension EnvironmentValues {
    var duo: DuoGeometry {
        get { self[DuoGeometryKey.self] }
        set { self[DuoGeometryKey.self] = newValue }
    }
}

/// Wraps the root view to observe physical display geometry, size classes, keyboard visibility,
/// iOS 27.1+ hinge status (discrete phase only — never continuous angle jitter), reserved division
/// & occlusion regions, and vertical bar edge natively.
struct DuoContainer<Content: View>: View {
    @Environment(\.horizontalSizeClass) private var hClass
    @Environment(\.verticalSizeClass) private var vClass
    @State private var hingePhase: DuoGeometry.HingePhase = .none
    @State private var keyboardVisible = false
    let content: (DuoGeometry) -> Content

    var body: some View {
        inner
            .modifier(HingeObserver(phase: $hingePhase))
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in
                if !keyboardVisible { keyboardVisible = true }
            }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
                if keyboardVisible { keyboardVisible = false }
            }
    }

    @ViewBuilder private var inner: some View {
        #if compiler(>=6.4)
        if #available(iOS 27.1, *) {
            DuoInner27(
                hCompact: hClass == .compact,
                vCompact: vClass == .compact,
                hingePhase: hingePhase,
                keyboardVisible: keyboardVisible,
                content: content
            )
        } else {
            DuoFallback(
                hCompact: hClass == .compact,
                vCompact: vClass == .compact,
                hingePhase: hingePhase,
                keyboardVisible: keyboardVisible,
                content: content
            )
        }
        #else
        DuoFallback(
            hCompact: hClass == .compact,
            vCompact: vClass == .compact,
            hingePhase: hingePhase,
            keyboardVisible: keyboardVisible,
            content: content
        )
        #endif
    }
}

private struct MeasuredMetrics: Equatable {
    var size: CGSize = .zero
    var safeArea: EdgeInsets = EdgeInsets()
    var activeDivision: CGRect? = nil
    var hasInnerFold: Bool = false
    var occlusions: [CGRect] = []
}

private struct DuoFallback<Content: View>: View {
    let hCompact: Bool
    let vCompact: Bool
    let hingePhase: DuoGeometry.HingePhase
    let keyboardVisible: Bool
    let content: (DuoGeometry) -> Content

    @State private var metrics = MeasuredMetrics()

    var body: some View {
        let g = DuoGeometry(
            size: metrics.size,
            safeAreaInsets: metrics.safeArea,
            keyboardVisible: keyboardVisible,
            horizontalCompact: hCompact,
            verticalCompact: vCompact,
            hingeState: hingePhase
        )
        ZStack {
            GeometryReader { proxy in
                let next = MeasuredMetrics(size: proxy.size, safeArea: proxy.safeAreaInsets)
                Color.clear
                    .onAppear { if metrics != next { metrics = next } }
                    .onChange(of: next) { _, v in metrics = v }
            }
            .ignoresSafeArea(.keyboard)
            .allowsHitTesting(false)

            content(g)
                .environment(\.duo, g)
        }
    }
}

#if compiler(>=6.4)
@available(iOS 27.1, *)
private struct DuoInner27<Content: View>: View {
    @Environment(\.toolbarVerticalEdge) private var verticalEdge
    let hCompact: Bool
    let vCompact: Bool
    let hingePhase: DuoGeometry.HingePhase
    let keyboardVisible: Bool
    let content: (DuoGeometry) -> Content

    @State private var metrics = MeasuredMetrics()

    var body: some View {
        let g = DuoGeometry(
            size: metrics.size,
            safeAreaInsets: metrics.safeArea,
            keyboardVisible: keyboardVisible,
            horizontalCompact: hCompact,
            verticalCompact: vCompact,
            hingeState: hingePhase,
            activeDivision: metrics.activeDivision,
            hasInnerFold: metrics.hasInnerFold,
            occlusions: metrics.occlusions,
            verticalBarOnTrailing: verticalEdge == .trailing,
            hasVerticalBarEdge: verticalEdge != nil
        )
        ZStack {
            GeometryReader { proxy in
                let allDivisions = proxy.reservedRegions(kind: .division, options: [.includeInactive])
                let next = MeasuredMetrics(
                    size: proxy.size,
                    safeArea: proxy.safeAreaInsets,
                    activeDivision: allDivisions.first(where: \.isActive)?.frame,
                    hasInnerFold: !allDivisions.isEmpty,
                    occlusions: proxy.reservedRegions(kind: .occlusion).filter(\.isActive).map(\.frame)
                )
                Color.clear
                    .onAppear { if metrics != next { metrics = next } }
                    .onChange(of: next) { _, v in metrics = v }
            }
            .ignoresSafeArea(.keyboard)
            .allowsHitTesting(false)

            content(g)
                .environment(\.duo, g)
        }
    }
}
#endif

private struct HingeObserver: ViewModifier {
    @Binding var phase: DuoGeometry.HingePhase

    func body(content: Content) -> some View {
        #if compiler(>=6.4)
        if #available(iOS 27.1, *) {
            content.onHingeChange { _, newContext in
                let next: DuoGeometry.HingePhase
                if let hinge = newContext.hinge {
                    switch hinge.status {
                    case .closed: next = .closed
                    case .partiallyOpen: next = .partiallyOpen
                    case .fullyOpen: next = .fullyOpen
                    default: next = .fullyOpen
                    }
                } else {
                    next = .none
                }
                if next != phase { phase = next }
            }
        } else {
            content
        }
        #else
        content
        #endif
    }
}
