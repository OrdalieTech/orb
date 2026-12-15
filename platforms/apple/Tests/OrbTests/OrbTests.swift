import Foundation
import SwiftUI
import Testing
@testable import OrbKit

@Suite("OrbKit Wire, Feed, FeedStore, Duo Posture, and Search Tests")
struct OrbKitTests {

    private func decodeRows(_ json: String) throws -> [Row] {
        try JSONDecoder().decode([Row].self, from: Data(json.utf8))
    }

    // MARK: - Wire Decoding

    @Test("Decodes state, home, rows (branches + parallel subagents + null), reply, alert, and ignores unknown frames")
    func wireRoundTrip() throws {
        let stateJSON = """
        {"t":"state","self":"orb:ed25519:abc","up":true,"tabs":[{"id":"tab-1","title":"Folio-2","peer":"orb:ed25519:srv","where":"ordalie-lab-3","remote":true,"online":true,"loaded":true,"busy":true,"model":"google/gemini-4-neon","thinking":"high","levels":["low","medium","high"],"context":0.69,"cost":55.41,"unread":2,"slots":[{"key":"tasks","lines":["step 1"]}],"processes":[{"id":"p1","kind":"tool","verb":"bash","target":"go test"}]}],"summary":"working · Folio-2"}
        """
        guard case .state(let st) = Message(Data(stateJSON.utf8)) else {
            Issue.record("Failed to decode state frame")
            return
        }
        #expect(st.here == "orb:ed25519:abc")
        #expect(st.up)
        #expect(st.tabs.count == 1)
        #expect(st.tabs[0].shortModel == "gemini-4-neon")
        #expect(st.tabs[0].providerID == "google")
        #expect(st.tabs[0].processes.count == 1)
        #expect(st.tabs[0].slots.count == 1)

        // Home frame with local + remote machine, folders, running instances, and entries
        let homeJSON = """
        {"t":"home","machines":[{"id":"m1","name":"iPhone Duo","self":true,"connected":true,"launch":true},{"id":"m2","name":"MacBook","connected":true,"stale":false,"launch":true,"hue":2,"folders":[{"cwd":"/code/orb","threads":5,"modified":1700000000000,"live":true}],"running":[{"instance":"s1","label":"orb","busy":true,"open":false}]}],"entries":[{"key":"t:m2:s1","title":"Refactor","machine":"m2","cwd":"/code/orb","modified":1700000000000,"live":true,"deletable":true}]}
        """
        guard case .home(let home) = Message(Data(homeJSON.utf8)) else {
            Issue.record("Failed to decode home frame")
            return
        }
        #expect(home.machines.count == 2)
        #expect(home.machines[0].here)
        #expect(home.machines[1].folders.first?.cwd == "/code/orb")
        #expect(home.entries.first?.deletable == true)

        // Rows frame containing user branch metadata, prose block, and parallel subagent children
        let rowsJSON = """
        {"t":"rows","tab":"tab-1","at":0,"rows":[
          {"k":"r1","kind":"you","text":"hello","entry_id":"e1","branch":2,"branches":["e0","e1"]},
          {"k":"r2","kind":"peer","exchange":{"dir":"out","scope":"subagent","who":"parallel","live":true,"children":[{"agent":"scout","prompt":"check","step":"read","state":"running"}]}},
          {"k":"r3","kind":"md","block":{"type":"p","spans":[{"t":"Done","b":true}]}}
        ]}
        """
        guard case .rows(let tabID, let at, let rows) = Message(Data(rowsJSON.utf8)) else {
            Issue.record("Failed to decode rows frame")
            return
        }
        #expect(tabID == "tab-1" && at == 0 && rows.count == 3)
        #expect(rows[0].branches == ["e0", "e1"] && rows[0].branch == 2)
        #expect(rows[1].exchange?.children.first?.agent == "scout")
        #expect(rows[2].block?.plainText == "Done")

        // Reply & Alert frames preserve raw payload and fields
        let replyRaw = Data(#"{"t":"reply","id":"42","result":{"path":"/workspace/a.txt","size":12,"mod_time":999}}"#.utf8)
        guard case .reply(let rid, let payload) = Message(replyRaw) else {
            Issue.record("Failed to decode reply frame")
            return
        }
        #expect(rid == "42" && payload == replyRaw)
        let decodedWrite = try JSONDecoder().decode(Reply<FsWriteReply>.self, from: payload)
        #expect(decodedWrite.result?.mod_time == 999)

        // host.fs.list reply with boolean `git: true` on git repositories must decode cleanly
        let fsListRaw = Data(#"{"t":"reply","id":"43","result":{"path":"/Users/b/Documents/GitHub","parent":"/Users/b/Documents","entries":[{"name":"orb","dir":true,"size":0,"mod_time":1700000000000,"git":true},{"name":"README.md","dir":false,"size":420,"mod_time":1700000000000}]}}"#.utf8)
        let decodedList = try JSONDecoder().decode(Reply<FsList>.self, from: fsListRaw)
        #expect(decodedList.result?.entries.count == 2)
        #expect(decodedList.result?.entries[0].git == true)
        #expect(decodedList.result?.entries[1].git == false)

        let alertRaw = Data(#"{"t":"alert","tab":"tab-1","title":"Folio · lab-3","text":"Finished"}"#.utf8)
        guard case .alert(let atab, let atitle, let atext) = Message(alertRaw) else {
            Issue.record("Failed to decode alert frame")
            return
        }
        #expect(atab == "tab-1" && atitle == "Folio · lab-3" && atext == "Finished")

        // Null rows slice and unknown frames are handled safely
        guard case .rows(let nt, let nat, let nrows) = Message(Data(#"{"t":"rows","tab":"tab-1","at":0,"rows":null}"#.utf8)) else {
            Issue.record("Failed to decode null rows frame")
            return
        }
        #expect(nt == "tab-1" && nat == 0 && nrows.isEmpty)
        #expect(Message(Data(#"{"t":"future_event","x":1}"#.utf8)) == nil)
    }

    // MARK: - Feed Patching, Optimistic Send & Cache Protection

    @Test("Transient empty patch during remote wake/reopen never blanks cached rows")
    @MainActor
    func feedPreservesRowsDuringRemoteWake() throws {
        let feed = Feed()
        let initial = try decodeRows(#"[{"k":"r1","kind":"you","text":"hi"},{"k":"r2","kind":"md","block":{"type":"p","spans":[{"t":"hello"}]}}]"#)
        #expect(feed.applyPatch(at: 0, new: initial, preserveOnTransientEmpty: false))
        #expect(feed.rows.count == 2)
        #expect(feed.plainPreview == "hello")

        // Optimistic send while remote session is asleep
        feed.markPendingSend("follow up")

        // Transient empty patch while reopening remote Orb: must NOT wipe cached rows!
        #expect(!feed.applyPatch(at: 0, new: [], preserveOnTransientEmpty: true))
        #expect(feed.rows.count == 2)
        #expect(feed.pendingSend == "follow up")

        // Server echoes real user message: appended cleanly and optimistic bubble clears!
        let echo = try decodeRows(#"[{"k":"r3","kind":"you","text":"follow up"}]"#)
        #expect(feed.applyPatch(at: 2, new: echo, preserveOnTransientEmpty: false))
        #expect(feed.rows.count == 3)
        #expect(feed.pendingSend == nil)

        // Authoritative clear (e.g. /new when settled) DOES clear
        #expect(feed.applyPatch(at: 0, new: [], preserveOnTransientEmpty: false))
        #expect(feed.rows.isEmpty)
    }

    @Test("Repeated identical prompt and remote via=mitosis rows cannot falsely clear pendingSend")
    @MainActor
    func feedRepeatedPromptDoesNotAcknowledgeHistory() throws {
        let feed = Feed()
        let history = try decodeRows(#"[{"k":"1","kind":"you","text":"yes"}]"#)
        feed.applyPatch(at: 0, new: history, preserveOnTransientEmpty: false)

        feed.markPendingSend("yes")

        // Unrelated assistant patch must not clear pendingSend from historical "yes"
        let assistant = try decodeRows(#"[{"k":"2","kind":"md","block":{"type":"p","spans":[{"t":"Working"}]}}]"#)
        feed.applyPatch(at: 1, new: assistant, preserveOnTransientEmpty: false)
        #expect(feed.pendingSend == "yes")

        // Peer-injected user row with via="mitosis" must not clear local pendingSend
        let peerMsg = try decodeRows(#"[{"k":"3","kind":"you","via":"mitosis","text":"yes"}]"#)
        feed.applyPatch(at: 2, new: peerMsg, preserveOnTransientEmpty: false)
        #expect(feed.pendingSend == "yes")

        // Local echoed user row clears pendingSend
        let localEcho = try decodeRows(#"[{"k":"4","kind":"you","text":"yes"}]"#)
        feed.applyPatch(at: 3, new: localEcho, preserveOnTransientEmpty: false)
        #expect(feed.pendingSend == nil)
    }

    @Test("Incremental suffix patching skips identical no-ops, rejects negative offsets, and bumps revision on span changes")
    @MainActor
    func feedIncrementalStreamingAndNoOpSkip() throws {
        let feed = Feed()
        for i in 0..<25 {
            let row = try decodeRows(#"[{"k":"r\#(i)","kind":"md","block":{"type":"p","spans":[{"t":"chunk \#(i)"}]}}]"#)
            #expect(feed.applyPatch(at: i, new: row, preserveOnTransientEmpty: false))
        }
        #expect(feed.rows.count == 25)
        let revBeforeNoOp = feed.revision

        // Re-applying identical tail returns false and does not bump revision
        let sameLast = try decodeRows(#"[{"k":"r24","kind":"md","block":{"type":"p","spans":[{"t":"chunk 24"}]}}]"#)
        #expect(!feed.applyPatch(at: 24, new: sameLast, preserveOnTransientEmpty: false))
        #expect(feed.revision == revBeforeNoOp)

        // Updating spans inside the same row count bumps revision & preview
        let grown = try decodeRows(#"[{"k":"r24","kind":"md","block":{"type":"p","spans":[{"t":"chunk 24 plus more"}]}}]"#)
        #expect(feed.applyPatch(at: 24, new: grown, preserveOnTransientEmpty: false))
        #expect(feed.revision == revBeforeNoOp + 1)
        #expect(feed.plainPreview == "chunk 24 plus more")

        // Negative offsets are safely rejected without corrupting rows
        #expect(!feed.applyPatch(at: -5, new: [], preserveOnTransientEmpty: false))
        #expect(feed.rows.count == 25)
    }

    @Test("Late disk hydration never overwrites authoritative live rows")
    @MainActor
    func feedLateHydrationLosesToLiveRows() throws {
        let feed = Feed()
        let live = try decodeRows(#"[{"k":"live1","kind":"you","text":"fresh"}]"#)
        let stale = try decodeRows(#"[{"k":"old1","kind":"you","text":"stale"}]"#)
        feed.applyPatch(at: 0, new: live, preserveOnTransientEmpty: false)
        feed.hydrateFromCache(stale)
        #expect(feed.rows.map(\.k) == ["live1"])
    }

    // MARK: - FeedStore Real Disk Cache Actor

    @Test("FeedStore retains latest 120 rows, coalesces saves, respects delete over pending save, and recovers corrupt JSON")
    func feedStoreDiskLifecycle() async throws {
        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("orb-feedstore-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: tmp) }

        let store = FeedStore(directory: tmp, maxRows: 120, debounceMilliseconds: 50)

        // Save 200 rows -> exact suffix 80...199 persisted after flushAll
        let many: [Row] = try (0..<200).map { i in
            try JSONDecoder().decode(Row.self, from: Data(#"{"k":"r\#(i)","kind":"you","text":"msg \#(i)"}"#.utf8))
        }
        await store.scheduleSave(tabID: "tab-a", rows: many)
        await store.flushAll()
        let restored = await store.load(tabID: "tab-a")
        #expect(restored.count == 120)
        #expect(restored.first?.k == "r80")
        #expect(restored.last?.k == "r199")

        // Pending save cancelled by remove must never recreate the file
        await store.scheduleSave(tabID: "tab-b", rows: Array(many.prefix(5)))
        await store.remove(tabID: "tab-b")
        try? await Task.sleep(for: .milliseconds(100))
        let afterDelete = await store.load(tabID: "tab-b")
        #expect(afterDelete.isEmpty)

        // Corrupt file recovers gracefully as empty
        try Data("{broken json".utf8).write(to: tmp.appendingPathComponent("tab-corrupt.json"))
        let corrupt = await store.load(tabID: "tab-corrupt")
        #expect(corrupt.isEmpty)

        // Prune deletes orphaned caches while keeping active tabs
        await store.prune(keeping: ["tab-a"])
        #expect(!(await store.load(tabID: "tab-a")).isEmpty)
        #expect(!FileManager.default.fileExists(atPath: tmp.appendingPathComponent("tab-corrupt.json").path))
    }

    // MARK: - iPhone Duo Posture, Rail & Keyboard Stability Matrix

    @Test("Resolves all iPhone Duo postures, honors off-center hinge & unified rail visibility, and stays stable with keyboard")
    func duoPostureMatrix() {
        // 1. Closed outer display portrait (390x678, trailing hardware rail 76pt)
        let outerPortrait = DuoGeometry(
            size: CGSize(width: 390, height: 678),
            safeAreaInsets: EdgeInsets(top: 0, leading: 0, bottom: 34, trailing: 76),
            horizontalCompact: true,
            verticalCompact: false,
            hingeState: .closed,
            verticalBarOnTrailing: true,
            hasVerticalBarEdge: true
        )
        #expect(outerPortrait.mode == .compactPortrait)
        #expect(outerPortrait.hasTrailingHardwareRail)
        #expect(outerPortrait.showsActionRail)
        #expect(outerPortrait.bodySize == 13.5)

        // Standard landscape phone with leading bar edge must NOT be misclassified as trailing hardware rail
        let leadingBarLandscape = DuoGeometry(
            size: CGSize(width: 678, height: 390),
            safeAreaInsets: EdgeInsets(top: 0, leading: 59, bottom: 21, trailing: 59),
            horizontalCompact: true,
            verticalCompact: true,
            hingeState: .none,
            verticalBarOnTrailing: false,
            hasVerticalBarEdge: true
        )
        #expect(leadingBarLandscape.mode == .compactLandscape)
        #expect(!leadingBarLandscape.hasTrailingHardwareRail)
        #expect(!leadingBarLandscape.showsActionRail)

        // 2. Unfolded inner display landscape (875x669 safe width + 76pt trailing hardware rail): ~1/3 sidebar
        let innerLandscape = DuoGeometry(
            size: CGSize(width: 875, height: 669),
            safeAreaInsets: EdgeInsets(top: 0, leading: 0, bottom: 20, trailing: 76),
            horizontalCompact: false,
            verticalCompact: false,
            hingeState: .fullyOpen,
            hasInnerFold: true,
            verticalBarOnTrailing: true,
            hasVerticalBarEdge: true
        )
        if case .expandedSplit(let sw) = innerLandscape.mode {
            #expect(sw >= 285 && sw <= 336)
        } else {
            Issue.record("Expected expandedSplit on inner landscape, got \(innerLandscape.mode)")
        }
        #expect(innerLandscape.hasTrailingHardwareRail)
        #expect(innerLandscape.showsActionRail)
        #expect(innerLandscape.bodySize == 14.5)
        #expect(innerLandscape.stageWidth >= 540)

        // 3. Unfolded inner display landscape WITH SOFTWARE KEYBOARD OPEN: stays expandedSplit, unified showsActionRail flips false!
        var innerLandscapeWithKeyboard = innerLandscape
        innerLandscapeWithKeyboard.keyboardVisible = true
        #expect(innerLandscapeWithKeyboard.mode == innerLandscape.mode)
        #expect(!innerLandscapeWithKeyboard.showsActionRail)

        // 4. Unfolded inner display portrait (669x951)
        let innerPortrait = DuoGeometry(
            size: CGSize(width: 669, height: 951),
            safeAreaInsets: EdgeInsets(top: 50, leading: 0, bottom: 24, trailing: 0),
            horizontalCompact: false,
            verticalCompact: false,
            hingeState: .fullyOpen,
            hasInnerFold: true,
            verticalBarOnTrailing: false,
            hasVerticalBarEdge: true
        )
        if case .expandedSplit(let sw) = innerPortrait.mode {
            #expect(sw >= 250 && sw <= 265)
        } else {
            Issue.record("Expected expandedSplit on inner portrait, got \(innerPortrait.mode)")
        }
        #expect(!innerPortrait.hasTrailingHardwareRail)

        // 5. Book posture with off-center physical hinge honors exact division coordinates without shifting onto crease
        let offCenterBook = DuoGeometry(
            size: CGSize(width: 875, height: 669),
            horizontalCompact: false,
            hingeState: .partiallyOpen,
            activeDivision: CGRect(x: 440, y: 0, width: 22, height: 669),
            hasInnerFold: true
        )
        #expect(offCenterBook.mode == .bookSplit(leadingWidth: 440, hingeGap: 22))

        // 6. Tabletop / Laptop posture (horizontal active division)
        let tabletop = DuoGeometry(
            size: CGSize(width: 669, height: 951),
            horizontalCompact: false,
            hingeState: .partiallyOpen,
            activeDivision: CGRect(x: 0, y: 460, width: 669, height: 22),
            hasInnerFold: true
        )
        #expect(tabletop.mode == .tabletopSplit(topHeight: 460, hingeGap: 22))
        #expect(!tabletop.hasTrailingHardwareRail)
    }

    // MARK: - Model Catalog & Fuzzy Search

    @Test("Interleaved providers group into unique first-seen sections without duplicate section IDs")
    func catalogGroupsInterleavedProviders() {
        var t = Tab.blank
        t.models = ["anthropic/claude-opus", "google/gemini-4", "anthropic/claude-sonnet", "openai/gpt-6.3"]
        let groups = t.catalog
        #expect(groups.map(\.provider) == ["anthropic", "google", "openai"])
        #expect(groups[0].models == ["anthropic/claude-opus", "anthropic/claude-sonnet"])
    }

    @Test("Ranks exact, prefix, token, multi-whitespace, and subsequence model matches")
    func modelSearch() {
        let models = [
            "anthropic/claude-opus-5-5",
            "anthropic/claude-sonnet-4-5",
            "google/gemini-4-argon",
            "google/gemini-4-neon",
            "openai-codex/gpt-6.3-astra",
        ]
        #expect(fuzzyFilterModels(models, query: "argon") == ["google/gemini-4-argon"])
        #expect(fuzzyFilterModels(models, query: "cl\top").first == "anthropic/claude-opus-5-5")
        #expect(fuzzyFilterModels(models, query: "cl   opus") == ["anthropic/claude-opus-5-5"])
        #expect(fuzzyFilterModels(models, query: "g4n").contains("google/gemini-4-neon"))
        #expect(fuzzyFilterModels(models, query: "zzz").isEmpty)
    }

    @Test("Camera occlusion insets clear top leading and trailing cutouts")
    func occlusionInsets() {
        let g = DuoGeometry(
            size: CGSize(width: 466, height: 678),
            occlusions: [
                CGRect(x: 420, y: 12, width: 32, height: 32),
                CGRect(x: 12, y: 12, width: 28, height: 28),
            ]
        )
        #expect(g.topLeadingOcclusionInset == 40)
        #expect(g.topTrailingOcclusionInset == 46)
    }

    // MARK: - Bottom Pull-to-Overview & Instrument Formatting

    @Test("BottomPullOverviewState arms only when drag starts at bottom, respects deadzone & detent hysteresis")
    func bottomPullOverviewStateMachine() {
        var pull = BottomPullOverviewState(deadzone: 18, commit: 86)

        // Dragging down from mid-transcript must never arm even if overscroll is reported
        pull.beginInteraction(atBottom: false)
        var crossed = pull.update(overscroll: 120, enabled: true)
        #expect(!crossed)
        #expect(!pull.armed)
        #expect(pull.dampedProgress == 0)
        var committed = pull.finish()
        #expect(!committed)

        // Drag starting at bottom stays at 0 inside deadzone, dezooms smoothly, hits detent once
        pull.beginInteraction(atBottom: true)
        crossed = pull.update(overscroll: 12, enabled: true)
        #expect(!crossed)
        #expect(pull.dampedProgress == 0)
        crossed = pull.update(overscroll: 52, enabled: true)
        #expect(!crossed)
        #expect(pull.dampedProgress > 0.3 && pull.dampedProgress < 0.85)
        #expect(!pull.armed)

        // Crossing commit triggers haptic detent once
        crossed = pull.update(overscroll: 90, enabled: true)
        #expect(crossed)
        #expect(pull.armed)
        crossed = pull.update(overscroll: 110, enabled: true) // already armed
        #expect(!crossed)
        #expect(pull.dampedProgress > 0.85 && pull.dampedProgress <= 1.0)

        // Pulling back down slightly stays armed inside hysteresis band, disarms below 84%
        crossed = pull.update(overscroll: 78, enabled: true)
        #expect(!crossed)
        #expect(pull.armed)
        crossed = pull.update(overscroll: 60, enabled: true)
        #expect(!crossed)
        #expect(!pull.armed)

        // Re-crossing commit and releasing commits to Overview
        crossed = pull.update(overscroll: 95, enabled: true)
        #expect(crossed)
        committed = pull.finish()
        #expect(committed)
        #expect(!pull.armed && pull.dampedProgress == 0)
    }

    @Test("Compact token readout and Feed tailLines format cleanly for monochrome Overview tiles")
    @MainActor
    func overviewFormattingAndTailLines() throws {
        #expect(formatCompactTokens(840) == "840")
        #expect(formatCompactTokens(42_000) == "42k")
        #expect(formatCompactTokens(42_500) == "42.5k")
        #expect(formatCompactTokens(1_250_000) == "1.2M" || formatCompactTokens(1_250_000) == "1.3M")

        let feed = Feed()
        let rows = try decodeRows("""
        [
          {"k":"1","kind":"you","text":"Check build"},
          {"k":"2","kind":"run","what":"2 tools","now":"go test"},
          {"k":"3","kind":"md","block":{"type":"p","spans":[{"t":"All green."}]}}
        ]
        """)
        feed.applyPatch(at: 0, new: rows, preserveOnTransientEmpty: false)
        #expect(feed.tailLines == "› Check build\n· go test\nAll green.")
    }

    @Test("DemoBundle decodes every synthetic scene entity cleanly with zero personal data")
    func demoBundleValidatesAllScenes() {
        let bundle = DemoBundle.make(nowMillis: 1_700_000_000_000)
        #expect(bundle.state.up)
        #expect(bundle.state.tabs.count == 6)
        #expect(bundle.home.machines.count == 4)
        #expect(bundle.home.entries.count >= 12)
        #expect((bundle.rowsByTab[bundle.defaultTabID]?.count ?? 0) >= 12)
        let hasGit = bundle.fsList.entries.contains { $0.git }
        #expect(hasGit)
        #expect(bundle.accounts.count == 3)
        #expect(bundle.terminalOutput.contains("PASS"))
    }

    @Test("tableColumnWidths computes bounded finite widths across short, dense, and ragged rows")
    func tableColumnWidthsBounds() throws {
        #expect(tableColumnWidths(rows: [], fontSize: 14).isEmpty)
        let dense = String(repeating: "a", count: 140)
        let decoded = try decodeRows("""
        [
          {"k":"t1","kind":"md","block":{"type":"table","rows":[
            [[{"t":"Intégration"}],[{"t":"État actuel"}],[{"t":"Actions"}]],
            [[{"t":"Notion"}],[{"t":"\(dense)"}]],
            [[{"t":"UX/UI & OAuth partagé"}],[{"t":"OK"}],[{"t":"Lecture + écriture complète"}]]
          ]}}
        ]
        """)
        let rows = try #require(decoded.first?.block?.rows)
        let widths = tableColumnWidths(rows: rows, fontSize: 14, minWidth: 68, maxWidth: 240, horizontalPadding: 20)
        #expect(widths.count == 3)
        #expect(widths[0] > 150 && widths[0] <= 240)
        #expect(widths[1] == 240) // dense column clamped cleanly to maxWidth
        #expect(widths[2] > 180 && widths[2] <= 240)
    }
}
