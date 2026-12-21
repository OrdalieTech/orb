import OrbKit
import SwiftUI
import UIKit

/// Minimal, crisp VT100/ANSI terminal screen buffer driving both local embedded iSH-ARM64 Alpine
/// Linux shells on this iPhone AND remote SSH/Mitosis shells on paired Mac/Linux/Android hosts.
@MainActor @Observable final class TerminalSessionModel {
    let peer: String
    let cwd: String
    let label: String

    private(set) var terminalID = ""
    private(set) var connected = false
    private(set) var error = ""
    private(set) var revision = 0

    var cols: Int = 80
    var rows: Int = 24
    private(set) var cursorRow = 0
    private(set) var cursorCol = 0

    nonisolated private static let defaultFg = UIColor(rgb: 0xE5E3DD)

    struct Cell {
        var ch: Character = " "
        var fg: UIColor = TerminalSessionModel.defaultFg
        var bg: UIColor? = nil
        var bold: Bool = false
    }

    private(set) var grid: [[Cell]] = []
    private(set) var scrollback: [[Cell]] = []
    private var savedGrid: [[Cell]]? = nil
    private var savedCursor: (Int, Int) = (0, 0)
    private var inAltScreen = false

    private var curFg = TerminalSessionModel.defaultFg
    private var curBg: UIColor? = nil
    private var curBold = false
    private var curReverse = false

    private enum ParseState { case ground, esc, escCharset, csi, osc, oscEsc }
    private var parseState: ParseState = .ground
    private var csiBuf = ""
    private var utf8Pending: [UInt8] = []

    private var pollTask: Task<Void, Never>? = nil
    private weak var orbRef: Orb? = nil
    private var offset: Int64 = 0

    init(peer: String, cwd: String, label: String) {
        self.peer = peer
        self.cwd = cwd
        self.label = label
        resetGrid(cols: 80, rows: 24)
    }

    private func resetGrid(cols: Int, rows: Int) {
        self.cols = max(cols, 20)
        self.rows = max(rows, 5)
        grid = Array(repeating: Array(repeating: Cell(), count: self.cols), count: self.rows)
        cursorRow = 0
        cursorCol = 0
    }

    func start(orb: Orb, cols: Int, rows: Int) {
        orbRef = orb
        if connected && !terminalID.isEmpty {
            resize(cols: cols, rows: rows)
            if pollTask == nil { startReader(orb: orb) }
            return
        }
        resetGrid(cols: cols, rows: rows)
        error = ""
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            guard let self else { return }
            do {
                let targetPeer = self.peer.isEmpty ? orb.state.here : self.peer
                let opened = try await orb.ask("terminal.open", [
                    "machine": targetPeer,
                    "cwd": self.cwd,
                    "cols": self.cols,
                    "rows": self.rows,
                ], as: TerminalOpenReply.self)
                self.terminalID = opened.terminal_id
                self.connected = true
                self.offset = 0
                await self.readLoop(orb: orb, targetPeer: targetPeer)
            } catch is CancellationError {
                return
            } catch {
                if !Task.isCancelled {
                    self.error = error.localizedDescription
                    self.connected = false
                }
            }
        }
    }

    /// Suspends background `terminal.read` polling when hidden or inactive while keeping the PTY
    /// session and byte offset intact for instant resume.
    func pauseReading() {
        pollTask?.cancel()
        pollTask = nil
    }

    func resumeReading(orb: Orb) {
        orbRef = orb
        guard connected, !terminalID.isEmpty, pollTask == nil else { return }
        startReader(orb: orb)
    }

    private func startReader(orb: Orb) {
        let targetPeer = peer.isEmpty ? orb.state.here : peer
        pollTask?.cancel()
        pollTask = Task { [weak self] in
            guard let self else { return }
            await self.readLoop(orb: orb, targetPeer: targetPeer)
        }
    }

    private func readLoop(orb: Orb, targetPeer: String) async {
        do {
            while !Task.isCancelled && connected && !terminalID.isEmpty {
                let r = try await orb.ask("terminal.read", [
                    "machine": targetPeer,
                    "terminal_id": terminalID,
                    "offset": offset,
                ], as: TerminalReadReply.self)
                offset = r.offset
                if !r.data.isEmpty, let raw = Data(base64Encoded: r.data) {
                    feed(raw)
                }
                if r.done {
                    connected = false
                    break
                }
            }
        } catch is CancellationError {
            return
        } catch {
            if !Task.isCancelled {
                self.error = error.localizedDescription
                self.connected = false
            }
        }
    }

    func write(_ str: String) {
        guard connected, !terminalID.isEmpty, let orb = orbRef, let data = str.data(using: .utf8) else { return }
        let targetPeer = peer.isEmpty ? orb.state.here : peer
        orb.send("terminal.write", [
            "machine": targetPeer,
            "terminal_id": terminalID,
            "data": data.base64EncodedString(),
        ])
    }

    func resize(cols newCols: Int, rows newRows: Int) {
        let c = max(newCols, 20), r = max(newRows, 5)
        guard c != cols || r != rows else { return }

        // Push top normal-screen lines into scrollback on height shrink so the shell prompt stays visible.
        var source = grid
        var nextCursorRow = cursorRow
        if !inAltScreen && r < source.count && nextCursorRow >= r {
            let dropCount = min(nextCursorRow - (r - 1), source.count - r)
            if dropCount > 0 {
                scrollback.append(contentsOf: source.prefix(dropCount))
                if scrollback.count > 2000 { scrollback.removeFirst(scrollback.count - 2000) }
                source.removeFirst(dropCount)
                nextCursorRow -= dropCount
            }
        }

        grid = Self.fitGrid(source, cols: c, rows: r)
        cols = c
        rows = r
        cursorRow = min(max(nextCursorRow, 0), rows - 1)
        cursorCol = min(max(cursorCol, 0), cols - 1)
        revision += 1
        guard connected, !terminalID.isEmpty, let orb = orbRef else { return }
        let targetPeer = peer.isEmpty ? orb.state.here : peer
        orb.send("terminal.resize", [
            "machine": targetPeer,
            "terminal_id": terminalID,
            "cols": cols,
            "rows": rows,
        ])
    }

    private static func fitGrid(_ src: [[Cell]], cols c: Int, rows r: Int) -> [[Cell]] {
        var next = Array(repeating: Array(repeating: Cell(), count: c), count: r)
        for y in 0..<min(r, src.count) {
            for x in 0..<min(c, src[y].count) {
                next[y][x] = src[y][x]
            }
        }
        return next
    }

    func closeSession() {
        pollTask?.cancel()
        pollTask = nil
        if connected, !terminalID.isEmpty, let orb = orbRef {
            let targetPeer = peer.isEmpty ? orb.state.here : peer
            orb.send("terminal.close", ["machine": targetPeer, "terminal_id": terminalID])
        }
        connected = false
        terminalID = ""
    }

    // MARK: - ANSI / VT100 stream parser (incremental UTF-8 safe & CR/LF split safe)

    private func feed(_ data: Data) {
        utf8Pending.append(contentsOf: data)
        var i = 0
        let count = utf8Pending.count
        while i < count {
            let b = utf8Pending[i]
            if b < 0x80 {
                process(Character(UnicodeScalar(b)))
                i += 1
                continue
            }
            let needed: Int
            if (b & 0xE0) == 0xC0 { needed = 2 }
            else if (b & 0xF0) == 0xE0 { needed = 3 }
            else if (b & 0xF8) == 0xF0 { needed = 4 }
            else {
                process("\u{FFFD}")
                i += 1
                continue
            }
            if i + needed > count { break }
            let slice = utf8Pending[i..<(i + needed)]
            if let str = String(bytes: slice, encoding: .utf8) {
                for ch in str { process(ch) }
            } else {
                process("\u{FFFD}")
            }
            i += needed
        }
        if i > 0 {
            if i == count { utf8Pending.removeAll(keepingCapacity: true) }
            else { utf8Pending.removeFirst(i) }
        }
        revision += 1
    }

    private func process(_ ch: Character) {
        switch parseState {
        case .ground:
            switch ch {
            case "\u{1B}":
                parseState = .esc
            case "\r":
                cursorCol = 0
            case "\n":
                lineFeed()
            case "\u{08}", "\u{7F}":
                if cursorCol > 0 { cursorCol -= 1 }
            case "\t":
                cursorCol = min(((cursorCol / 8) + 1) * 8, cols - 1)
            case "\u{07}":
                break
            default:
                if let scalar = ch.unicodeScalars.first, scalar.value < 0x20 { break }
                putChar(ch)
            }
        case .esc:
            switch ch {
            case "[":
                csiBuf = ""
                parseState = .csi
            case "]":
                parseState = .osc
            case "(", ")", "*", "+":
                parseState = .escCharset
            case "M":
                if cursorRow > 0 { cursorRow -= 1 }
                parseState = .ground
            case "c":
                resetGrid(cols: cols, rows: rows)
                parseState = .ground
            default:
                parseState = .ground
            }
        case .escCharset:
            parseState = .ground
        case .osc:
            if ch == "\u{07}" { parseState = .ground }
            else if ch == "\u{1B}" { parseState = .oscEsc }
        case .oscEsc:
            parseState = .ground
        case .csi:
            if let scalar = ch.unicodeScalars.first, scalar.value >= 0x40 && scalar.value <= 0x7E {
                handleCSI(final: ch, raw: csiBuf)
                parseState = .ground
            } else {
                csiBuf.append(ch)
            }
        }
    }

    private func putChar(_ ch: Character) {
        if cursorCol >= cols {
            cursorCol = 0
            lineFeed()
        }
        let fg = curReverse ? (curBg ?? UIColor(rgb: 0x111211)) : curFg
        let bg: UIColor? = curReverse ? curFg : curBg
        grid[cursorRow][cursorCol] = Cell(ch: ch, fg: fg, bg: bg, bold: curBold)
        cursorCol += 1
    }

    private func lineFeed() {
        if cursorRow + 1 < rows {
            cursorRow += 1
        } else {
            if !inAltScreen {
                scrollback.append(grid[0])
                if scrollback.count > 2000 { scrollback.removeFirst(scrollback.count - 2000) }
            }
            grid.removeFirst()
            grid.append(Array(repeating: Cell(), count: cols))
        }
    }

    private func handleCSI(final: Character, raw: String) {
        let isPrivate = raw.hasPrefix("?")
        let clean = isPrivate ? String(raw.dropFirst()) : raw
        let nums = clean.split(separator: ";", omittingEmptySubsequences: false).map { Int($0) ?? 0 }
        func arg(_ i: Int, default d: Int) -> Int {
            guard i < nums.count, nums[i] > 0 else { return d }
            return nums[i]
        }

        if isPrivate {
            if (final == "h" || final == "l") && (nums.contains(1049) || nums.contains(47) || nums.contains(1047)) {
                if final == "h" && !inAltScreen {
                    savedGrid = grid
                    savedCursor = (cursorRow, cursorCol)
                    inAltScreen = true
                    grid = Array(repeating: Array(repeating: Cell(), count: cols), count: rows)
                    cursorRow = 0; cursorCol = 0
                } else if final == "l" && inAltScreen {
                    if let g = savedGrid {
                        grid = Self.fitGrid(g, cols: cols, rows: rows)
                    }
                    cursorRow = min(max(savedCursor.0, 0), rows - 1)
                    cursorCol = min(max(savedCursor.1, 0), cols - 1)
                    savedGrid = nil
                    inAltScreen = false
                }
            }
            return
        }

        switch final {
        case "A": cursorRow = max(0, cursorRow - arg(0, default: 1))
        case "B": cursorRow = min(rows - 1, cursorRow + arg(0, default: 1))
        case "C": cursorCol = min(cols - 1, cursorCol + arg(0, default: 1))
        case "D": cursorCol = max(0, cursorCol - arg(0, default: 1))
        case "G": cursorCol = min(max(arg(0, default: 1) - 1, 0), cols - 1)
        case "H", "f":
            cursorRow = min(max(arg(0, default: 1) - 1, 0), rows - 1)
            cursorCol = min(max(arg(1, default: 1) - 1, 0), cols - 1)
        case "J":
            let mode = nums.first ?? 0
            if mode == 2 || mode == 3 {
                grid = Array(repeating: Array(repeating: Cell(), count: cols), count: rows)
                if mode == 3 { scrollback.removeAll() }
            } else if mode == 0 {
                for x in cursorCol..<cols { grid[cursorRow][x] = Cell() }
                if cursorRow + 1 < rows {
                    for y in (cursorRow + 1)..<rows { grid[y] = Array(repeating: Cell(), count: cols) }
                }
            } else if mode == 1 {
                for y in 0..<cursorRow { grid[y] = Array(repeating: Cell(), count: cols) }
                for x in 0...min(cursorCol, cols - 1) { grid[cursorRow][x] = Cell() }
            }
        case "K":
            let mode = nums.first ?? 0
            if mode == 0 {
                for x in cursorCol..<cols { grid[cursorRow][x] = Cell() }
            } else if mode == 1 {
                for x in 0...min(cursorCol, cols - 1) { grid[cursorRow][x] = Cell() }
            } else if mode == 2 {
                grid[cursorRow] = Array(repeating: Cell(), count: cols)
            }
        case "P":
            let n = arg(0, default: 1)
            for x in cursorCol..<cols {
                grid[cursorRow][x] = (x + n < cols) ? grid[cursorRow][x + n] : Cell()
            }
        case "@":
            let n = min(arg(0, default: 1), cols - cursorCol)
            if n > 0 {
                for x in stride(from: cols - 1, through: cursorCol + n, by: -1) {
                    grid[cursorRow][x] = grid[cursorRow][x - n]
                }
                for x in cursorCol..<(cursorCol + n) { grid[cursorRow][x] = Cell() }
            }
        case "L":
            let n = min(arg(0, default: 1), rows - cursorRow)
            for _ in 0..<n {
                grid.insert(Array(repeating: Cell(), count: cols), at: cursorRow)
                grid.removeLast()
            }
        case "M":
            let n = min(arg(0, default: 1), rows - cursorRow)
            for _ in 0..<n {
                grid.remove(at: cursorRow)
                grid.append(Array(repeating: Cell(), count: cols))
            }
        case "n":
            // DSR Cursor Position Report (bash / BusyBox ash / readline queries CSI 6 n).
            if nums.first == 6 {
                write("\u{1B}[\(cursorRow + 1);\(cursorCol + 1)R")
            }
        case "m":
            applySGR(nums.isEmpty ? [0] : nums)
        default:
            break
        }
    }

    private func applySGR(_ codes: [Int]) {
        let ansi16: [UInt32] = [
            0x1C1C19, 0xEB431E, 0x3DBB86, 0xDDA43B, 0x5B9BE6, 0xDC6EA3, 0x45BED4, 0xCECDC3,
            0x6F6E69, 0xFF6B4A, 0x5ABDAC, 0xF9AE77, 0x7AB3F0, 0xE88BB8, 0x6AD4E6, 0xF6F5F0,
        ]
        var i = 0
        while i < codes.count {
            let c = codes[i]
            switch c {
            case 0:
                curFg = UIColor(rgb: 0xE5E3DD); curBg = nil; curBold = false; curReverse = false
            case 1: curBold = true
            case 22: curBold = false
            case 7: curReverse = true
            case 27: curReverse = false
            case 30...37: curFg = UIColor(rgb: ansi16[c - 30])
            case 39: curFg = UIColor(rgb: 0xE5E3DD)
            case 40...47: curBg = UIColor(rgb: ansi16[c - 40])
            case 49: curBg = nil
            case 90...97: curFg = UIColor(rgb: ansi16[c - 90 + 8])
            case 100...107: curBg = UIColor(rgb: ansi16[c - 100 + 8])
            case 38, 48:
                let isFg = (c == 38)
                if i + 2 < codes.count && codes[i + 1] == 5 {
                    let color = xterm256(codes[i + 2])
                    if isFg { curFg = color } else { curBg = color }
                    i += 2
                } else if i + 4 < codes.count && codes[i + 1] == 2 {
                    let color = UIColor(red: CGFloat(codes[i + 2]) / 255, green: CGFloat(codes[i + 3]) / 255, blue: CGFloat(codes[i + 4]) / 255, alpha: 1)
                    if isFg { curFg = color } else { curBg = color }
                    i += 4
                }
            default: break
            }
            i += 1
        }
    }

    private func xterm256(_ n: Int) -> UIColor {
        if n < 16 {
            let base: [UInt32] = [0x1C1C19, 0xEB431E, 0x3DBB86, 0xDDA43B, 0x5B9BE6, 0xDC6EA3, 0x45BED4, 0xCECDC3,
                                  0x6F6E69, 0xFF6B4A, 0x5ABDAC, 0xF9AE77, 0x7AB3F0, 0xE88BB8, 0x6AD4E6, 0xF6F5F0]
            return UIColor(rgb: base[max(0, n)])
        }
        if n < 232 {
            let idx = n - 16
            let r = (idx / 36) % 6, g = (idx / 6) % 6, b = idx % 6
            let v: (Int) -> CGFloat = { $0 == 0 ? 0 : CGFloat(55 + $0 * 40) / 255 }
            return UIColor(red: v(r), green: v(g), blue: v(b), alpha: 1)
        }
        let gray = CGFloat(8 + (n - 232) * 10) / 255
        return UIColor(red: gray, green: gray, blue: gray, alpha: 1)
    }

    func renderedAttributedText(fontSize: CGFloat) -> NSAttributedString {
        let regular = UIFont.mono(fontSize, weight: .regular)
        let bold = UIFont.mono(fontSize, weight: .bold)
        let para = NSMutableParagraphStyle()
        para.lineBreakMode = .byClipping

        let out = NSMutableAttributedString()
        let history = inAltScreen ? [] : Array(scrollback.suffix(250))
        let total = history + grid
        let activeStart = history.count

        for (lineIdx, row) in total.enumerated() {
            if lineIdx > 0 { out.append(NSAttributedString(string: "\n")) }
            let isCursorLine = (lineIdx == activeStart + cursorRow)
            var lastNonBlank = row.count - 1
            while lastNonBlank >= 0 && row[lastNonBlank].ch == " " && row[lastNonBlank].bg == nil {
                lastNonBlank -= 1
            }
            if isCursorLine { lastNonBlank = max(lastNonBlank, min(cursorCol, row.count - 1)) }
            guard lastNonBlank >= 0 else { continue }
            for x in 0...lastNonBlank {
                let cell = row[x]
                let isCursor = isCursorLine && x == cursorCol
                var attrs: [NSAttributedString.Key: Any] = [
                    .font: cell.bold ? bold : regular,
                    .foregroundColor: isCursor ? UIColor(rgb: 0x111211) : cell.fg,
                    .paragraphStyle: para,
                ]
                if isCursor {
                    attrs[.backgroundColor] = UIColor(rgb: 0xFF4E26)
                } else if let bg = cell.bg {
                    attrs[.backgroundColor] = bg
                }
                out.append(NSAttributedString(string: String(cell.ch), attributes: attrs))
            }
        }
        return out
    }
}

/// Persistent pool of active terminal sessions so navigating away keeps running shells alive.
@MainActor final class TerminalPool {
    static let shared = TerminalPool()
    private var sessions: [String: TerminalSessionModel] = [:]

    func session(peer: String, cwd: String, label: String) -> TerminalSessionModel {
        let key = "\(peer)|\(cwd)"
        if let existing = sessions[key] { return existing }
        let s = TerminalSessionModel(peer: peer, cwd: cwd, label: label)
        sessions[key] = s
        return s
    }

    func restart(peer: String, cwd: String, label: String) -> TerminalSessionModel {
        let key = "\(peer)|\(cwd)"
        sessions[key]?.closeSession()
        let s = TerminalSessionModel(peer: peer, cwd: cwd, label: label)
        sessions[key] = s
        return s
    }
}

/// Full interactive Terminal screen with a REAL UIKit `UIKeyInput` keyboard responder (summons the
/// iOS ASCII dark keyboard immediately on tap/appear) and a native `inputAccessoryView` shortcut bar
/// riding directly above the keyboard, plus Tabletop posture support.
struct TerminalScreenView: View {
    @Environment(Orb.self) private var orb
    @Environment(Nav.self) private var nav
    @Environment(\.duo) private var duo

    let peer: String
    let cwd: String
    let label: String

    @Environment(\.scenePhase) private var phase
    @State private var session: TerminalSessionModel
    @State private var fontSize: CGFloat = 13.5
    @State private var focusTick = Orb.demoScene == nil ? 1 : 0

    init(peer: String, cwd: String, label: String) {
        self.peer = peer
        self.cwd = cwd
        self.label = label
        _session = State(initialValue: TerminalPool.shared.session(peer: peer, cwd: cwd, label: label))
    }

    var body: some View {
        let isLocal = peer.isEmpty || peer == orb.state.here
        let sub = dotted(isLocal ? device : label, tidyPath(cwd).isEmpty ? (isLocal ? "/workspace" : "~") : tidyPath(cwd))

        VStack(spacing: 0) {
            ScreenHeader(
                title: "Terminal",
                sub: sub,
                hue: orb.hueIndex(peer.isEmpty ? orb.state.here : peer),
                back: { nav.popRoute() }
            ) {
                HStack(spacing: 8) {
                    OrbButton(label: "keyboard") { focusTick += 1 }
                    OrbButton(label: "reset") {
                        let prevCols = session.cols, prevRows = session.rows
                        session = TerminalPool.shared.restart(peer: peer, cwd: cwd, label: label)
                        session.start(orb: orb, cols: prevCols, rows: prevRows)
                        focusTick += 1
                    }
                }
                .fixedSize()
            }

            if isLocal && !orb.linuxStatus.isEmpty {
                VStack(spacing: 10) {
                    TelemetryLoader(color: Ink.termFg, width: 16, height: 12)
                    Text(orb.linuxStatus).font(.mono(Size.small)).foregroundStyle(Ink.termMeta)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Ink.termBg)
            } else if case .tabletopSplit(let topH, let gap) = duo.mode {
                VStack(spacing: 0) {
                    terminalCanvas
                        .frame(height: max(120, topH - 64))
                    Color.clear.frame(height: gap)
                    VStack(spacing: 0) {
                        Spacer(minLength: 0)
                        if !duo.keyboardVisible {
                            idleKeyStrip
                        }
                    }
                    .background(Ink.termRaised)
                }
                .background(Ink.termBg)
            } else {
                VStack(spacing: 0) {
                    terminalCanvas
                    if !duo.keyboardVisible {
                        idleKeyStrip
                    }
                }
                .background(Ink.termBg)
            }
        }
        .onChange(of: phase) { _, p in
            if p == .active { session.resumeReading(orb: orb) }
            else { session.pauseReading() }
        }
        .onDisappear {
            session.pauseReading()
        }
    }

    private var terminalCanvas: some View {
        GeometryReader { g in
            ZStack(alignment: .bottomLeading) {
                TerminalHostView(
                    text: session.renderedAttributedText(fontSize: fontSize),
                    renderKey: "\(session.terminalID)|\(session.revision)|\(Int(fontSize * 10))",
                    focusTick: focusTick,
                    onInput: { raw in session.write(raw) }
                )
                .gesture(
                    MagnifyGesture().onEnded { val in
                        if val.magnification > 1.12 { fontSize = min(fontSize + 1.5, 22) }
                        else if val.magnification < 0.88 { fontSize = max(fontSize - 1.5, 12) }
                    }
                )
                .onAppear {
                    let dims = gridSize(for: g.size)
                    session.start(orb: orb, cols: dims.cols, rows: dims.rows)
                    if Orb.demoScene == nil { focusTick += 1 }
                }
                .onChange(of: g.size) { _, newSize in
                    let dims = gridSize(for: newSize)
                    session.resize(cols: dims.cols, rows: dims.rows)
                }
                .onChange(of: fontSize) { _, _ in
                    let dims = gridSize(for: g.size)
                    session.resize(cols: dims.cols, rows: dims.rows)
                }

                if !session.error.isEmpty {
                    Text(session.error)
                        .font(.mono(Size.small))
                        .foregroundStyle(Ink.rupture)
                        .padding(12)
                }
            }
        }
        .padding(.horizontal, 8)
        .background(Ink.termBg)
    }

    private func gridSize(for size: CGSize) -> (cols: Int, rows: Int) {
        let charW = max(fontSize * 0.54, 5)
        let lineH = max(fontSize * 1.28, 12)
        let cols = max(24, Int((size.width - 16) / charW))
        let rows = max(8, Int((size.height - 10) / lineH))
        return (cols, rows)
    }

    /// Slim bottom toolbar shown only when the software keyboard is dismissed (e.g. hardware keyboard
    /// or reading output); when the software keyboard is open, the native `inputAccessoryView` rides
    /// cleanly right on top of the keyboard instead.
    private var idleKeyStrip: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                quickKey("keyboard", accent: true) { focusTick += 1 }
                quickKey("esc") { session.write("\u{1B}") }
                quickKey("tab") { session.write("\t") }
                quickKey("^C") { session.write("\u{03}") }
                quickKey("^D") { session.write("\u{04}") }
                quickKey("↑") { session.write("\u{1B}[A") }
                quickKey("↓") { session.write("\u{1B}[B") }
                quickKey("paste") {
                    let s = paste()
                    if !s.isEmpty { session.write(s) }
                }
            }
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 16)
        }
        .background(Ink.termRaised)
    }

    private func quickKey(_ label: String, accent: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            haptic(.light)
            action()
        } label: {
            Text(label)
                .font(.mono(13.5, accent ? .semibold : .medium))
                .foregroundStyle(accent ? Ink.termBg : Ink.termFg)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(accent ? Ink.termFg : Ink.termBg, in: RoundedRectangle(cornerRadius: Metric.row))
        }
        .buttonStyle(.plain)
    }
}

/// UIKit container pairing a selectable, smoothly-scrolling terminal `UITextView` with a genuine
/// `UIKeyInput` first responder that reliably summons the dark ASCII iOS software keyboard +
/// a native `inputAccessoryView` keybar directly above the keyboard.
private struct TerminalHostView: UIViewRepresentable {
    let text: NSAttributedString
    let renderKey: String
    let focusTick: Int
    let onInput: (String) -> Void

    func makeUIView(context: Context) -> TerminalContainerUIView {
        let v = TerminalContainerUIView()
        v.onInput = onInput
        v.setBuffer(text)
        context.coordinator.lastKey = renderKey
        return v
    }

    func updateUIView(_ v: TerminalContainerUIView, context: Context) {
        v.onInput = onInput
        if context.coordinator.lastKey != renderKey {
            context.coordinator.lastKey = renderKey
            v.setBuffer(text)
        }
        if context.coordinator.lastFocus != focusTick {
            context.coordinator.lastFocus = focusTick
            DispatchQueue.main.async { v.focusKeyboard() }
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator() }
    final class Coordinator {
        var lastKey = ""
        var lastFocus = 0
    }
}

private final class TerminalContainerUIView: UIView {
    var onInput: (String) -> Void = { _ in } {
        didSet { keyResponder.onInput = onInput }
    }

    private let outputView = UITextView()
    private let keyResponder = TerminalKeyResponder()

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = UIColor(Ink.termBg)

        // Zero-frame UIKeyInput responder (summons real iOS keyboard cleanly!)
        keyResponder.frame = CGRect(x: 0, y: 0, width: 1, height: 1)
        keyResponder.isHidden = false
        keyResponder.alpha = 0.01
        addSubview(keyResponder)

        // Read-only scrollable output canvas (still allows long-press text selection to copy!)
        outputView.translatesAutoresizingMaskIntoConstraints = false
        outputView.backgroundColor = UIColor(Ink.termBg)
        outputView.isEditable = false
        outputView.isSelectable = true
        outputView.alwaysBounceVertical = true
        outputView.keyboardDismissMode = .interactive
        outputView.indicatorStyle = .white
        outputView.textContainerInset = UIEdgeInsets(top: 10, left: 6, bottom: 14, right: 6)
        outputView.textContainer.lineFragmentPadding = 0
        addSubview(outputView)

        NSLayoutConstraint.activate([
            outputView.topAnchor.constraint(equalTo: topAnchor),
            outputView.bottomAnchor.constraint(equalTo: bottomAnchor),
            outputView.leadingAnchor.constraint(equalTo: leadingAnchor),
            outputView.trailingAnchor.constraint(equalTo: trailingAnchor),
        ])

        let tap = UITapGestureRecognizer(target: self, action: #selector(handleTap))
        tap.cancelsTouchesInView = false
        outputView.addGestureRecognizer(tap)
    }

    required init?(coder: NSCoder) { fatalError() }

    @objc private func handleTap() {
        focusKeyboard()
    }

    func focusKeyboard() {
        _ = keyResponder.becomeFirstResponder()
    }

    func setBuffer(_ attr: NSAttributedString) {
        let wasNearBottom = outputView.contentOffset.y + outputView.bounds.height >= outputView.contentSize.height - 60
        outputView.attributedText = attr
        if wasNearBottom && attr.length > 0 {
            let bottom = NSRange(location: attr.length - 1, length: 1)
            outputView.scrollRangeToVisible(bottom)
        }
    }
}

/// Pure `UIKeyInput` + `UITextInputTraits` responder with an attached dark `inputAccessoryView`
/// terminal toolbar (`esc`, `tab`, `ctrl`, `alt`, arrows, symbols, `^C`, `paste`, `hide`).
private final class TerminalKeyResponder: UIView, UIKeyInput, UITextInputTraits {
    var onInput: (String) -> Void = { _ in }
    private var ctrlActive = false { didSet { refreshModifierButtons() } }
    private var altActive = false { didSet { refreshModifierButtons() } }
    private weak var ctrlBtn: UIButton?
    private weak var altBtn: UIButton?

    // UITextInputTraits — clean ASCII dark terminal keyboard, zero autocorrect or smart punctuation.
    var keyboardType: UIKeyboardType = .asciiCapable
    var keyboardAppearance: UIKeyboardAppearance = .dark
    var autocorrectionType: UITextAutocorrectionType = .no
    var autocapitalizationType: UITextAutocapitalizationType = .none
    var spellCheckingType: UITextSpellCheckingType = .no
    var smartQuotesType: UITextSmartQuotesType = .no
    var smartDashesType: UITextSmartDashesType = .no
    var smartInsertDeleteType: UITextSmartInsertDeleteType = .no
    var returnKeyType: UIReturnKeyType = .default

    override var canBecomeFirstResponder: Bool { true }
    var hasText: Bool { true }

    private lazy var accessoryBar: UIView = buildAccessoryBar()
    override var inputAccessoryView: UIView? { accessoryBar }

    func insertText(_ text: String) {
        if text == "\n" {
            emit("\r")
            return
        }
        emit(text)
    }

    func deleteBackward() {
        onInput("\u{7F}")
    }

    private func emit(_ raw: String) {
        if ctrlActive {
            ctrlActive = false
            if let c = raw.lowercased().utf8.first, c >= 97 && c <= 122 {
                onInput(String(UnicodeScalar(c - 96)))
                return
            }
        }
        if altActive {
            altActive = false
            onInput("\u{1B}" + raw)
            return
        }
        onInput(raw)
    }

    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        for p in presses {
            guard let k = p.key else { continue }
            let mods = k.modifierFlags
            if mods.contains(.control), let c = k.charactersIgnoringModifiers.lowercased().utf8.first, c >= 97 && c <= 122 {
                onInput(String(UnicodeScalar(c - 96)))
                return
            }
            switch k.keyCode {
            case .keyboardEscape: onInput("\u{1B}"); return
            case .keyboardTab: onInput("\t"); return
            case .keyboardUpArrow: onInput("\u{1B}[A"); return
            case .keyboardDownArrow: onInput("\u{1B}[B"); return
            case .keyboardRightArrow: onInput("\u{1B}[C"); return
            case .keyboardLeftArrow: onInput("\u{1B}[D"); return
            case .keyboardReturnOrEnter: onInput("\r"); return
            case .keyboardDeleteOrBackspace: onInput("\u{7F}"); return
            default: break
            }
        }
        super.pressesBegan(presses, with: event)
    }

    private func refreshModifierButtons() {
        styleModButton(ctrlBtn, active: ctrlActive)
        styleModButton(altBtn, active: altActive)
    }

    private func styleModButton(_ btn: UIButton?, active: Bool) {
        guard let btn, var cfg = btn.configuration else { return }
        cfg.baseBackgroundColor = active ? UIColor(rgb: 0xE5E3DD) : UIColor(rgb: 0x282726)
        cfg.baseForegroundColor = active ? UIColor(rgb: 0x111211) : UIColor(rgb: 0xE5E3DD)
        btn.configuration = cfg
    }

    private func buildAccessoryBar() -> UIView {
        let bar = UIView(frame: CGRect(x: 0, y: 0, width: 320, height: 46))
        bar.backgroundColor = UIColor(rgb: 0x191A18)
        bar.autoresizingMask = [.flexibleWidth]

        let topRule = UIView()
        topRule.translatesAutoresizingMaskIntoConstraints = false
        topRule.backgroundColor = UIColor(rgb: 0x403E3C)
        bar.addSubview(topRule)

        let scroll = UIScrollView()
        scroll.translatesAutoresizingMaskIntoConstraints = false
        scroll.showsHorizontalScrollIndicator = false
        scroll.alwaysBounceHorizontal = true
        bar.addSubview(scroll)

        let stack = UIStackView()
        stack.translatesAutoresizingMaskIntoConstraints = false
        stack.axis = .horizontal
        stack.spacing = 6
        stack.alignment = .center
        scroll.addSubview(stack)

        // Pin keyboard-dismiss button cleanly at the trailing edge outside the scrolling key strip.
        let sep = UIView()
        sep.translatesAutoresizingMaskIntoConstraints = false
        sep.backgroundColor = UIColor(rgb: 0x403E3C)
        bar.addSubview(sep)

        var hideCfg = UIButton.Configuration.filled()
        hideCfg.baseBackgroundColor = UIColor(rgb: 0x282726)
        hideCfg.baseForegroundColor = UIColor(rgb: 0xE5E3DD)
        hideCfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 11, bottom: 6, trailing: 11)
        hideCfg.cornerStyle = .fixed
        hideCfg.background.cornerRadius = Metric.row
        var hideTitle = AttributedString("hide")
        hideTitle.font = .mono(13.5, .medium)
        hideCfg.attributedTitle = hideTitle
        let hideBtn = UIButton(configuration: hideCfg, primaryAction: UIAction { [weak self] _ in
            _ = self?.resignFirstResponder()
        })
        hideBtn.translatesAutoresizingMaskIntoConstraints = false
        bar.addSubview(hideBtn)

        NSLayoutConstraint.activate([
            topRule.topAnchor.constraint(equalTo: bar.topAnchor),
            topRule.leadingAnchor.constraint(equalTo: bar.leadingAnchor),
            topRule.trailingAnchor.constraint(equalTo: bar.trailingAnchor),
            topRule.heightAnchor.constraint(equalToConstant: 0.5),

            hideBtn.trailingAnchor.constraint(equalTo: bar.trailingAnchor, constant: -8),
            hideBtn.centerYAnchor.constraint(equalTo: bar.centerYAnchor),

            sep.trailingAnchor.constraint(equalTo: hideBtn.leadingAnchor, constant: -6),
            sep.topAnchor.constraint(equalTo: topRule.bottomAnchor, constant: 8),
            sep.bottomAnchor.constraint(equalTo: bar.bottomAnchor, constant: -8),
            sep.widthAnchor.constraint(equalToConstant: 0.5),

            scroll.topAnchor.constraint(equalTo: topRule.bottomAnchor),
            scroll.bottomAnchor.constraint(equalTo: bar.bottomAnchor),
            scroll.leadingAnchor.constraint(equalTo: bar.leadingAnchor),
            scroll.trailingAnchor.constraint(equalTo: sep.leadingAnchor, constant: -4),

            stack.topAnchor.constraint(equalTo: scroll.topAnchor, constant: 6),
            stack.bottomAnchor.constraint(equalTo: scroll.bottomAnchor, constant: -6),
            stack.leadingAnchor.constraint(equalTo: scroll.leadingAnchor, constant: 10),
            stack.trailingAnchor.constraint(equalTo: scroll.trailingAnchor, constant: -8),
            stack.heightAnchor.constraint(equalTo: scroll.heightAnchor, constant: -12),
        ])

        func addKey(_ title: String, action: @escaping () -> Void) -> UIButton {
            var cfg = UIButton.Configuration.filled()
            cfg.baseBackgroundColor = UIColor(rgb: 0x282726)
            cfg.baseForegroundColor = UIColor(rgb: 0xE5E3DD)
            cfg.contentInsets = NSDirectionalEdgeInsets(top: 6, leading: 11, bottom: 6, trailing: 11)
            cfg.cornerStyle = .fixed
            cfg.background.cornerRadius = Metric.row
            var attrTitle = AttributedString(title)
            attrTitle.font = .mono(13.5, .medium)
            cfg.attributedTitle = attrTitle
            let b = UIButton(configuration: cfg, primaryAction: UIAction { _ in
                action()
            })
            stack.addArrangedSubview(b)
            return b
        }

        _ = addKey("esc") { [weak self] in self?.onInput("\u{1B}") }
        _ = addKey("tab") { [weak self] in self?.onInput("\t") }
        ctrlBtn = addKey("ctrl") { [weak self] in self?.ctrlActive.toggle() }
        altBtn = addKey("alt") { [weak self] in self?.altActive.toggle() }
        _ = addKey("←") { [weak self] in self?.onInput("\u{1B}[D") }
        _ = addKey("↓") { [weak self] in self?.onInput("\u{1B}[B") }
        _ = addKey("↑") { [weak self] in self?.onInput("\u{1B}[A") }
        _ = addKey("→") { [weak self] in self?.onInput("\u{1B}[C") }
        for sym in ["-", "/", "|", "~", "^C", "^D"] {
            _ = addKey(sym) { [weak self] in
                if sym == "^C" { self?.onInput("\u{03}") }
                else if sym == "^D" { self?.onInput("\u{04}") }
                else { self?.onInput(sym) }
            }
        }
        _ = addKey("paste") { [weak self] in
            if let s = UIPasteboard.general.string, !s.isEmpty { self?.onInput(s) }
        }

        return bar
    }
}
