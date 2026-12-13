import SwiftUI

/// Bytesize Icons (MIT) 32x32 architectural grid vector icon pack matching Desktop, Web, and Android.
/// Sharp butt caps + miter joins, consistent 2.25/32 stroke thickness.
enum IconDir { case up, down, left, right }

private struct BytesizeCanvas: View {
    let color: Color
    let size: CGFloat
    var strokeRatio: CGFloat = 2.25 / 32.0
    let draw: (_ ctx: inout GraphicsContext, _ scale: CGFloat, _ style: StrokeStyle) -> Void

    var body: some View {
        Canvas { ctx, s in
            let scale = min(s.width, s.height) / 32.0
            let style = StrokeStyle(lineWidth: max(min(s.width, s.height) * strokeRatio, 1.15), lineCap: .butt, lineJoin: .miter)
            draw(&ctx, scale, style)
        }
        .frame(width: size, height: size)
    }
}

private func pt(_ x: CGFloat, _ y: CGFloat, _ s: CGFloat) -> CGPoint { CGPoint(x: x * s, y: y * s) }
private func rc(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ s: CGFloat) -> CGRect {
    CGRect(x: x * s, y: y * s, width: w * s, height: h * s)
}

struct SendIcon: View {
    var color: Color = Ink.bg
    var size: CGFloat = 17
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(6, 12, s)); p.addLine(to: pt(16, 3, s)); p.addLine(to: pt(26, 12, s))
            ctx.stroke(p, with: .color(color), style: st)
            var v = Path()
            v.move(to: pt(16, 3, s)); v.addLine(to: pt(16, 29, s))
            ctx.stroke(v, with: .color(color), style: st)
        }
    }
}

struct StopIcon: View {
    var color: Color = Ink.bg
    var size: CGFloat = 12
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, _ in
            ctx.fill(Path(rc(7, 7, 18, 18, s)), with: .color(color))
        }
    }
}

struct AttachIcon: View {
    var color: Color = Ink.mute
    var size: CGFloat = 17
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(23, 11, s))
            p.addLine(to: pt(13.5, 20.5, s))
            p.addCurve(to: pt(9.5, 16.5, s), control1: pt(11, 23, s), control2: pt(7, 19, s))
            p.addLine(to: pt(20, 6, s))
            p.addCurve(to: pt(26, 12, s), control1: pt(24, 2, s), control2: pt(30, 8, s))
            p.addLine(to: pt(14, 24, s))
            p.addCurve(to: pt(7, 17, s), control1: pt(9, 29, s), control2: pt(2, 22, s))
            p.addLine(to: pt(17, 7, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct CloseIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 13
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(5, 27, s)); p.addLine(to: pt(27, 5, s))
            p.move(to: pt(27, 27, s)); p.addLine(to: pt(5, 5, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct ChevronIcon: View {
    let dir: IconDir
    var color: Color = Ink.meta
    var size: CGFloat = 14
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            switch dir {
            case .right:
                p.move(to: pt(12, 6, s)); p.addLine(to: pt(22, 16, s)); p.addLine(to: pt(12, 26, s))
            case .left:
                p.move(to: pt(20, 6, s)); p.addLine(to: pt(10, 16, s)); p.addLine(to: pt(20, 26, s))
            case .down:
                p.move(to: pt(6, 12, s)); p.addLine(to: pt(16, 22, s)); p.addLine(to: pt(26, 12, s))
            case .up:
                p.move(to: pt(6, 20, s)); p.addLine(to: pt(16, 10, s)); p.addLine(to: pt(26, 20, s))
            }
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct BackIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 19
    var body: some View { ChevronIcon(dir: .left, color: color, size: size) }
}

struct ArrowIcon: View {
    let dir: IconDir
    var color: Color = Ink.fg
    var size: CGFloat = 14
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            switch dir {
            case .left:
                p.move(to: pt(28, 16, s)); p.addLine(to: pt(5, 16, s))
                p.move(to: pt(13, 8, s)); p.addLine(to: pt(5, 16, s)); p.addLine(to: pt(13, 24, s))
            case .right:
                p.move(to: pt(4, 16, s)); p.addLine(to: pt(27, 16, s))
                p.move(to: pt(19, 8, s)); p.addLine(to: pt(27, 16, s)); p.addLine(to: pt(19, 24, s))
            case .up:
                p.move(to: pt(16, 28, s)); p.addLine(to: pt(16, 5, s))
                p.move(to: pt(8, 13, s)); p.addLine(to: pt(16, 5, s)); p.addLine(to: pt(24, 13, s))
            case .down:
                p.move(to: pt(16, 4, s)); p.addLine(to: pt(16, 27, s))
                p.move(to: pt(8, 19, s)); p.addLine(to: pt(16, 27, s)); p.addLine(to: pt(24, 19, s))
            }
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct PlusIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 14
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(16, 4, s)); p.addLine(to: pt(16, 28, s))
            p.move(to: pt(4, 16, s)); p.addLine(to: pt(28, 16, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct TerminalIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 17
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(4, 9, s)); p.addLine(to: pt(13, 16, s)); p.addLine(to: pt(4, 23, s))
            p.move(to: pt(15, 23, s)); p.addLine(to: pt(28, 23, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct MoreIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 17
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, _ in
            for cx in [7.0, 16.0, 25.0] {
                ctx.fill(Path(ellipseIn: rc(cx - 2.2, 16 - 2.2, 4.4, 4.4, s)), with: .color(color))
            }
        }
    }
}

struct MenuIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 17
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            for y in [8.0, 16.0, 24.0] {
                p.move(to: pt(4, y, s)); p.addLine(to: pt(28, y, s))
            }
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct GridIcon: View {
    var active: Bool = false
    var color: Color = Ink.fg
    var size: CGFloat = 14
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            let boxes = [rc(3, 3, 11, 11, s), rc(18, 3, 11, 11, s), rc(3, 18, 11, 11, s), rc(18, 18, 11, 11, s)]
            for b in boxes {
                if active { ctx.fill(Path(b), with: .color(color)) }
                ctx.stroke(Path(b), with: .color(color), style: st)
            }
        }
    }
}

struct SidebarIcon: View {
    var active: Bool = true
    var color: Color = Ink.fg
    var size: CGFloat = 16
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            ctx.stroke(Path(rc(3, 5, 26, 22, s)), with: .color(color), style: st)
            if active {
                ctx.fill(Path(rc(4, 6, 8, 20, s)), with: .color(color.opacity(0.2)))
            }
            var l = Path()
            l.move(to: pt(12, 5, s)); l.addLine(to: pt(12, 27, s))
            ctx.stroke(l, with: .color(color), style: st)
        }
    }
}

struct FolderIcon: View {
    var color: Color = Ink.fg
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(2, 26, s)); p.addLine(to: pt(30, 26, s)); p.addLine(to: pt(30, 10, s))
            p.addLine(to: pt(14, 10, s)); p.addLine(to: pt(11, 6, s)); p.addLine(to: pt(2, 6, s))
            p.closeSubpath()
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct FileIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(6, 2, s)); p.addLine(to: pt(6, 30, s)); p.addLine(to: pt(26, 30, s))
            p.addLine(to: pt(26, 10, s)); p.addLine(to: pt(18, 2, s)); p.closeSubpath()
            p.move(to: pt(18, 2, s)); p.addLine(to: pt(18, 10, s)); p.addLine(to: pt(26, 10, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct CodeIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(10, 9, s)); p.addLine(to: pt(3, 16, s)); p.addLine(to: pt(10, 23, s))
            p.move(to: pt(22, 9, s)); p.addLine(to: pt(29, 16, s)); p.addLine(to: pt(22, 23, s))
            p.move(to: pt(18, 6, s)); p.addLine(to: pt(14, 26, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct ImageIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            ctx.stroke(Path(rc(3, 5, 26, 22, s)), with: .color(color), style: st)
            ctx.fill(Path(ellipseIn: rc(9, 10, 4, 4, s)), with: .color(color))
            var p = Path()
            p.move(to: pt(3, 24, s)); p.addLine(to: pt(12, 16, s)); p.addLine(to: pt(18, 22, s))
            p.addLine(to: pt(22, 18, s)); p.addLine(to: pt(29, 25, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct SearchIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            ctx.stroke(Path(ellipseIn: rc(4, 4, 18, 18, s)), with: .color(color), style: st)
            var p = Path()
            p.move(to: pt(20, 20, s)); p.addLine(to: pt(28, 28, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct BranchIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 13
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            ctx.stroke(Path(ellipseIn: rc(6, 4, 6, 6, s)), with: .color(color), style: st)
            ctx.stroke(Path(ellipseIn: rc(20, 8, 6, 6, s)), with: .color(color), style: st)
            ctx.stroke(Path(ellipseIn: rc(6, 22, 6, 6, s)), with: .color(color), style: st)
            var p = Path()
            p.move(to: pt(9, 10, s)); p.addLine(to: pt(9, 22, s))
            p.move(to: pt(23, 14, s)); p.addLine(to: pt(23, 18, s)); p.addLine(to: pt(9, 18, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct EditIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 13
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            var p = Path()
            p.move(to: pt(22, 4, s)); p.addLine(to: pt(28, 10, s)); p.addLine(to: pt(10, 28, s))
            p.addLine(to: pt(4, 28, s)); p.addLine(to: pt(4, 22, s)); p.closeSubpath()
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

struct SharedIcon: View {
    var color: Color = Ink.meta
    var size: CGFloat = 15
    var body: some View {
        BytesizeCanvas(color: color, size: size) { ctx, s, st in
            ctx.stroke(Path(ellipseIn: rc(4, 13, 6, 6, s)), with: .color(color), style: st)
            ctx.stroke(Path(ellipseIn: rc(22, 4, 6, 6, s)), with: .color(color), style: st)
            ctx.stroke(Path(ellipseIn: rc(22, 22, 6, 6, s)), with: .color(color), style: st)
            var p = Path()
            p.move(to: pt(10, 14.5, s)); p.addLine(to: pt(22, 8.5, s))
            p.move(to: pt(10, 17.5, s)); p.addLine(to: pt(22, 23.5, s))
            ctx.stroke(p, with: .color(color), style: st)
        }
    }
}

/// Orb / Ordalie concentric geometric mark shown quietly on empty states and footer.
struct OrdalieMark: View {
    var size: CGFloat = 24
    var color: Color = Ink.rule
    var body: some View {
        BytesizeCanvas(color: color, size: size, strokeRatio: 2.0 / 32.0) { ctx, s, st in
            ctx.stroke(Path(ellipseIn: rc(3, 3, 26, 26, s)), with: .color(color), style: st)
            ctx.stroke(Path(ellipseIn: rc(9, 9, 14, 14, s)), with: .color(color), style: st)
            ctx.fill(Path(ellipseIn: rc(13.5, 13.5, 5, 5, s)), with: .color(color))
        }
    }
}
