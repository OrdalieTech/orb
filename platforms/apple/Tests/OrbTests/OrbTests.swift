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
        #expect(st.tabs[0].modelName == "gemini-4-neon")
        #expect(st.tabs[0].providerID == "google")
        #expect(st.tabs[0].processes.count == 1)
        #expect(st.tabs[0].slots.count == 1)

        // Home frame with local + remote machine, folders, running instances, and entries
        let homeJSON = """
        {"t":"home","machines":[{"id":"m1","name":"iPhone Duo","self":true,"connected":true,"launch":true},{"id":"m2","name":"MacBook","connected":true,"stale":false,"launch":true,"hue":2,"folders":[{"cwd":"/code/orb","threads":5,"modified":1700000000000,"live":true}],"running":[{"instance":"s1","label":"orb","busy":true}]}],"entries":[{"key":"t:m2:s1","title":"Refactor","machine":"m2","cwd":"/code/orb","modified":1700000000000,"live":true,"deletable":true}]}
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

    @Test("A sent message never sticks on Sending: once taken any new echo clears it, wherever the window starts")
    @MainActor
    func feedSentMessageSettles() throws {
        let feed = Feed()
        feed.applyPatch(at: 0, new: try decodeRows(#"[{"k":"1.0","kind":"you","text":"go"},{"k":"1.1","kind":"md","block":{"type":"p","spans":[{"t":"Working"}]}}]"#), preserveOnTransientEmpty: false)

        feed.markPendingSend("and the tests")

        // Taken by the view, it lands in a window that dropped its first row, its echo marked as a
        // peer's: it still clears.
        feed.acceptPendingSend("and the tests")
        #expect(feed.pendingSend != nil)
        feed.applyPatch(at: 0, new: try decodeRows(#"[{"k":"1.1","kind":"md","block":{"type":"p","spans":[{"t":"Working"}]}},{"k":"2.0","kind":"you","via":"mitosis","text":"and the tests\n"}]"#), preserveOnTransientEmpty: false)
        #expect(feed.pendingSend == nil)
    }

    @Test("The log carries what runs: the live group, its steps in the present, everything beside them, and the live line alone otherwise")
    func liveInTheLog() throws {
        func tab(_ json: String) throws -> OrbKit.Tab { try JSONDecoder().decode(OrbKit.Tab.self, from: Data(json.utf8)) }
        let tools = #"{"id":"tool:a","kind":"tool","verb":"running","target":"go vet","started":1},{"id":"tool:b","kind":"tool","verb":"editing","target":"sidebar.go","started":2}"#
        let job = #"{"id":"c","kind":"job","verb":"job","target":"soak test","started":3}"#
        let earlier = #"{"k":"g0","kind":"run","live":true},{"k":"y","kind":"you","text":"go"}"#
        let prose = #"{"k":"m","kind":"md"}"#
        let group = #"{"k":"g1","kind":"run","live":true,"actions":[{"k":"a","verb":"bash","did":"ran","target":"go vet","live":true},{"k":"0"},{"k":"1"},{"k":"2"},{"k":"b","verb":"edit","did":"edited","target":"sidebar.go","live":true}]}"#
        let rows = try decodeRows("[\(earlier),\(prose),\(group)]")

        let working = try tab(#"{"busy":true,"processes":[\#(tools),\#(job)]}"#)
        #expect(working.liveGroup(in: rows) == "g1")
        #expect(rows[3].actions.filter(\.live).map(working.doing) == ["running go vet", "editing sidebar.go"])
        #expect(working.beside(rows).map(\.id) == ["c"])
        // A process no step shows is still listed.
        #expect(working.beside(Array(rows.prefix(3))).count == 3)
        // Steps under way stay in a shortened list, at its end.
        #expect(rows[3].lastSteps(3).map(\.k) == ["2", "a", "b"] && rows[3].lastSteps(1).map(\.k) == ["a", "b"])

        // Between two steps the last group stays live; once prose follows, or before any, none is.
        let between = try decodeRows(#"[{"k":"y","kind":"you"},{"k":"g","kind":"run"}]"#)
        #expect(working.liveGroup(in: between) == "g")
        #expect(working.liveGroup(in: between + [rows[2]]) == nil && working.liveGroup(in: Array(rows.prefix(2))) == nil)
        #expect(try tab(#"{"busy":true,"streaming":true}"#).step == "writing")
        #expect(try tab(#"{"busy":true}"#).step == "thinking")

        let waiting = try tab(#"{"waiting":true,"processes":[\#(job)]}"#)
        #expect(waiting.step == "waiting on soak test" && waiting.liveGroup(in: between) == nil && waiting.beside(between).count == 1)
        // What ended is listed only when this run started it, before what still runs, and is never waited on.
        let old = #"{"id":"o","kind":"job","target":"old","state":"completed","started":1}"#
        let done = #"{"id":"d","kind":"job","target":"done","state":"failed","started":9}"#
        let later = try tab(#"{"waiting":true,"since":2,"processes":[\#(job),\#(old),\#(done)]}"#)
        #expect(later.beside(between).map(\.id) == ["d", "c"] && later.step == "waiting on soak test")
    }

    @Test("What came after the person scrolled up starts at its first message, never at a step")
    @MainActor
    func firstNewRow() throws {
        let feed = Feed()
        feed.applyPatch(at: 0, new: try decodeRows(#"[{"k":"y","kind":"you"},{"k":"g","kind":"run"},{"k":"m.0","kind":"md"},{"k":"m.1","kind":"md"}]"#), preserveOnTransientEmpty: false)
        #expect(feed.firstNew(after: "y")?.k == "m.0")
        #expect(feed.firstNew(after: "m.1") == nil && feed.firstNew(after: "gone") == nil)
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
        // 1. Closed outer display portrait (466x678 as measured on the device, trailing hardware rail 76pt)
        let outerPortrait = DuoGeometry(
            size: CGSize(width: 466, height: 678),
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
        #expect(outerPortrait.bodySize == 14)

        // Landscape with a leading bar edge must NOT be misclassified as trailing hardware rail
        let leadingBarLandscape = DuoGeometry(
            size: CGSize(width: 678, height: 466),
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

    @Test("Inner sidebar stays within 250 to 288, and only panes under 600 take the phone chrome")
    func duoSidebarClampAndNarrowStage() {
        let innerLandscape = DuoGeometry(
            size: CGSize(width: 875, height: 669),
            horizontalCompact: false,
            hingeState: .fullyOpen,
            hasInnerFold: true
        )
        #expect(innerLandscape.mode == .expandedSplit(sidebarWidth: 288))
        #expect(innerLandscape.stageWidth == 587)
        #expect(innerLandscape.isNarrowStage)

        let innerPortrait = DuoGeometry(
            size: CGSize(width: 669, height: 951),
            horizontalCompact: false,
            hingeState: .fullyOpen,
            hasInnerFold: true
        )
        #expect(innerPortrait.mode == .expandedSplit(sidebarWidth: 250))
        #expect(innerPortrait.stageWidth == 419)
        #expect(innerPortrait.isNarrowStage)

        let book = DuoGeometry(
            size: CGSize(width: 875, height: 669),
            horizontalCompact: false,
            hingeState: .partiallyOpen,
            activeDivision: CGRect(x: 440, y: 0, width: 22, height: 669),
            hasInnerFold: true
        )
        #expect(book.stageWidth == 413)
        #expect(book.isNarrowStage)

        let tabletop = DuoGeometry(
            size: CGSize(width: 669, height: 951),
            horizontalCompact: false,
            hingeState: .partiallyOpen,
            activeDivision: CGRect(x: 0, y: 460, width: 669, height: 22),
            hasInnerFold: true
        )
        #expect(tabletop.stageWidth == 669)
        #expect(!tabletop.isNarrowStage)

        let outerLandscape = DuoGeometry(size: CGSize(width: 678, height: 466), verticalCompact: true, hingeState: .closed)
        #expect(outerLandscape.mode == .compactLandscape)
        #expect(!outerLandscape.isNarrowStage)
        #expect(DuoGeometry(size: CGSize(width: 466, height: 678), hingeState: .closed).isNarrowStage)
    }

    // MARK: - Model Catalog & Fuzzy Search

    private func models(_ json: String) throws -> [Model] {
        try JSONDecoder().decode([Model].self, from: Data(json.utf8))
    }

    @Test("Interleaved providers group into unique first-seen sections without duplicate section IDs")
    func catalogGroupsInterleavedProviders() throws {
        var t = Tab.blank
        t.models = try models(#"[{"id":"anthropic/claude-opus"},{"id":"google/gemini-4"},{"id":"anthropic/claude-sonnet"},{"id":"openai/gpt-6.3"}]"#)
        let groups = t.catalog()
        #expect(groups.map(\.provider) == ["anthropic", "google", "openai"])
        #expect(groups[0].models.map(\.id) == ["anthropic/claude-opus", "anthropic/claude-sonnet"])
    }

    @Test("Older models stay folded unless current, default, unfolded or searched")
    func olderModels() throws {
        let reply = try JSONDecoder().decode(ModelsReply.self, from: Data(#"""
        {"models":[
          {"id":"anthropic/claude-opus-5-6","name":"Claude Opus 5.6","score":55},
          {"id":"anthropic/claude-opus-5-5","name":"Claude Opus 5.5","score":54,"older":true},
          {"id":"anthropic/claude-opus-4-8","name":"Claude Opus 4.8","older":true},
          {"id":"openai/gpt-5","name":"GPT-5","older":true}
        ],"default":"anthropic/claude-opus-5-6"}
        """#.utf8))
        var t = Tab.defaultModel(peer: "p", whereName: "Mac", reply: reply)
        func ids(_ groups: [(provider: String, models: [Model])]) -> [String] { groups.flatMap(\.models).map(\.id) }

        #expect(t.modelName == "Claude Opus 5.6")
        #expect(ids(t.catalog()) == ["anthropic/claude-opus-5-6"])
        #expect(t.catalog(older: true).map(\.provider) == ["anthropic", "openai"])
        #expect(ids(t.catalog(older: true)) == reply.models.map(\.id))
        #expect(fuzzyFilterModels(t.models, query: "opus 4.8").map(\.id) == ["anthropic/claude-opus-4-8"])

        t.model = "anthropic/claude-opus-4-8"
        #expect(ids(t.catalog(fallback: "openai/gpt-5")) == ["anthropic/claude-opus-5-6", "anthropic/claude-opus-4-8", "openai/gpt-5"])
    }

    @Test("Ranks exact, prefix, token, multi-whitespace, and subsequence model matches")
    func modelSearch() throws {
        let models = try models(#"""
        [{"id":"anthropic/claude-opus-5-5","name":"Claude Opus 5.5"},{"id":"anthropic/claude-sonnet-4-5","name":"Claude Sonnet 4.5"},
         {"id":"google/gemini-4-argon","name":"Gemini 4 Argon"},{"id":"google/gemini-4-neon","name":"Gemini 4 Neon"},
         {"id":"openai-codex/gpt-6.3-astra","name":"GPT-6.3 Astra"}]
        """#)
        func search(_ query: String) -> [String] { fuzzyFilterModels(models, query: query).map(\.id) }
        #expect(search("argon") == ["google/gemini-4-argon"])
        #expect(search("cl\top").first == "anthropic/claude-opus-5-5")
        #expect(search("cl   opus") == ["anthropic/claude-opus-5-5"])
        #expect(search("g4n").contains("google/gemini-4-neon"))
        #expect(search("zzz").isEmpty)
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
          {"k":"2","kind":"run","say":[{"t":"Ran 2 commands"}],"now":"go test"},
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
        #expect(bundle.accounts.count == 4)
        #expect(bundle.terminalOutput.contains("PASS"))
    }

    @Test("Decodes the redesign's fields: row state, detail, device, hue, folder, running time, trace, step timing and window span")
    func decodesRedesignFields() throws {
        let decoder = JSONDecoder()
        let home = try decoder.decode(Home.self, from: Data("""
        {"machines":[],"entries":[
          {"key":"t:m|s","title":"T","machine":"m","where":"MacBook Pro","hue":2,"cwd":"C:\\\\src\\\\orb","folder":"orb","modified":5,"state":"working","since":4,"detail":"go test ./..."},
          {"key":"i:x","title":"U","machine":"m","where":"here","cwd":"/a","modified":0,"state":"idle"}
        ]}
        """.utf8))
        #expect(home.entries[0].where == "MacBook Pro")
        #expect(home.entries[0].hue == 2)
        #expect(home.entries[0].folder == "orb")
        #expect(home.entries[0].state == "working")
        #expect(home.entries[0].since == 4)
        #expect(home.entries[0].detail == "go test ./...")
        #expect(home.entries[1].hue == 0 && home.entries[1].since == 0 && home.entries[1].detail.isEmpty)

        let tab = try decoder.decode(Tab.self, from: Data("""
        {"id":"t","since":1700000000000,"trace":{"at":1700000010000,"cps":[1,4,0]},
         "usage":{"plan":"max","at":1,"windows":[{"name":"5h","left":42,"resets":9,"span":18000000},{"name":"month","left":90,"resets":0}]}}
        """.utf8))
        #expect(tab.since == 1_700_000_000_000)
        #expect(tab.trace?.cps == [1, 4, 0])
        #expect(tab.usage?.windows[0].span == 18_000_000)
        #expect(tab.usage?.windows[1].span == 0)
        #expect(try decoder.decode(Tab.self, from: Data("{\"id\":\"q\"}".utf8)).trace == nil)

        let rows = try decodeRows("""
        [{"k":"r","kind":"run","live":true,"actions":[
          {"k":"a","verb":"read","did":"read","target":"x","ms":0},
          {"k":"b","verb":"thought","did":"thought","target":"y"},
          {"k":"c","verb":"bash","did":"ran","target":"z","live":true,"started":1700000005000}
        ]}]
        """)
        let actions = rows[0].actions
        #expect(actions[0].ms == 0)
        #expect(actions[1].ms == nil)
        #expect(actions[2].started == 1_700_000_005_000)
        #expect(actions.map(\.did) == ["read", "thought", "ran"])
    }

    @Test("A run row draws the view's sentence, outcome, time and open; 承認 keys off the counts alone")
    @MainActor
    func workLineFromTheView() throws {
        let rows = try decodeRows("""
        [
          {"k":"g1","kind":"run","say":[{"t":"Read 3 files, edited "},{"t":"bucket.go","c":true},{"t":", ran tests twice"}],"passed":42,"ms":11400,"actions":[
            {"k":"a","verb":"read","did":"read","target":"a.go","ms":200},
            {"k":"b","verb":"bash","did":"ran","target":"go test -v ./internal/ratelimit","result":"42 passed","ms":9800}]},
          {"k":"g2","kind":"run","say":[{"t":"Ran tests"}],"failed":2,"open":true,"ms":2000,"actions":[
            {"k":"c","verb":"bash","did":"ran","target":"go test ./...","result":"exit 1","failed":true,"ms":2000}]},
          {"k":"g3","kind":"run","say":[{"t":"Ran tests twice, edited "},{"t":"bucket.go","c":true}],"passed":42,"open":true},
          {"k":"g4","kind":"run","live":true,"say":[{"t":"Read "},{"t":"gateway.go","c":true}],"passed":2,"ms":600,"now":"go test -race ./internal/gateway"},
          {"k":"g5","kind":"run","live":true,"now":"go vet ./..."},
          {"k":"g6","kind":"run","say":[{"t":"Ran "},{"t":"make check","c":true}],"actions":[
            {"k":"d","verb":"bash","did":"ran","target":"make check","result":"all tests passed"}]}
        ]
        """)
        let (passing, failing, fixed, running, starting, wordy) = (rows[0], rows[1], rows[2], rows[3], rows[4], rows[5])

        #expect(passing.sayText == "Read 3 files, edited bucket.go, ran tests twice")
        #expect(passing.say.map(\.c) == [false, true, false])
        #expect(passing.passed == 42 && passing.failed == 0 && passing.ms == 11_400 && !passing.open)
        #expect(passing.approved && passing.hasWorkLine)
        #expect(!passing.stepsOpen(chosen: nil, live: false) && passing.stepsOpen(chosen: true, live: false))
        // Open while live and, scrolled up, until the person is back at the end; closing it holds.
        #expect(passing.stepsOpen(chosen: nil, live: true) && !passing.stepsOpen(chosen: false, live: true))
        #expect(passing.stepsOpen(chosen: nil, live: false, held: true))

        // Failed tests open the list by themselves, and closing it holds.
        #expect(failing.failed == 2 && failing.passed == 0 && !failing.approved)
        #expect(failing.stepsOpen(chosen: nil, live: false) && !failing.stepsOpen(chosen: false, live: false))

        // A failure a later run made good still opens itself; the last run's passes earn 承認. A
        // group with an untimed step has no total.
        #expect(fixed.approved && fixed.stepsOpen(chosen: nil, live: false) && fixed.ms == nil)

        // While it runs the line says what is done and nothing is approved yet; before anything
        // is done it has no sentence of its own.
        #expect(running.hasWorkLine && !running.approved && running.ms == 600)
        #expect(!starting.hasWorkLine && starting.sayText.isEmpty && !starting.approved)

        // 承認 never comes from the words of a step's result.
        #expect(!wordy.approved && wordy.passed == 0)

        // The disk cache keeps every new field.
        let again = try JSONDecoder().decode([Row].self, from: JSONEncoder().encode(rows))
        #expect(again == rows)

        // Previews read the view's sentence when no step is running.
        let feed = Feed()
        let done = try decodeRows(#"[{"k":"y","kind":"you","text":"Go"},{"k":"g","kind":"run","say":[{"t":"Read "},{"t":"bucket.go","c":true}]}]"#)
        feed.applyPatch(at: 0, new: done, preserveOnTransientEmpty: false)
        #expect(feed.plainPreview == "Read bucket.go")
        #expect(feed.tailLines == "› Go\n· Read bucket.go")
    }

    @Test("Demo fixture gives every drawn line a value: traces, step durations, window spans, states and a question")
    func demoCarriesDrawnValues() throws {
        let now: Int64 = 1_700_000_000_000
        let bundle = DemoBundle.make(nowMillis: now)
        let states = Set(bundle.home.entries.map(\.state))
        #expect(states.isSuperset(of: ["working", "asking", "failed", "done", "idle"]))
        #expect(bundle.home.entries.allSatisfy { !$0.where.isEmpty && !$0.folder.isEmpty })
        #expect(zip(bundle.home.entries, bundle.home.entries.dropFirst()).allSatisfy { $0.modified >= $1.modified })
        let first = try #require(bundle.state.tabs.first { $0.id == bundle.defaultTabID })
        #expect(first.busy && first.since == now - 42_000)
        #expect(first.trace?.cps.count == 60)
        #expect(first.trace?.at == now / 10_000 * 10_000)
        #expect(first.usage?.windows.map(\.span) == [18_000_000, 604_800_000])
        let asking = try #require(bundle.state.tabs.first { $0.id == bundle.askingTabID })
        #expect(asking.ask?.choices.count == 3)
        #expect(asking.trace?.cps.last == 0)
        let runs = (bundle.rowsByTab[bundle.defaultTabID] ?? []).filter { $0.kind == "run" }
        #expect(runs.count == 3)
        #expect(runs[1].actions.compactMap(\.ms).reduce(0, +) == 11_400)
        #expect(runs[1].ms == 11_400 && runs[1].passed == 42 && runs[1].approved && !runs[1].open)
        #expect(runs[2].live && runs[2].actions.last?.started == now - 9_000)
        #expect(!runs[2].say.isEmpty && !runs[2].now.isEmpty && !runs[2].approved)
        let allRuns = bundle.rowsByTab.values.flatMap { $0 }.filter { $0.kind == "run" }
        #expect(allRuns.allSatisfy { !$0.say.isEmpty })
        let failed = try #require(allRuns.first { $0.failed > 0 })
        #expect(failed.open && failed.stepsOpen(chosen: nil, live: false) && !failed.approved)
        #expect(failed.actions.contains { $0.failed })
        let texts = bundle.rowsByTab.values.flatMap { $0 }.map { $0.text + ($0.block?.plainText ?? "") }
        #expect(!texts.contains { $0.contains("\u{2014}") })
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

    @Test("numericColumns marks the columns whose body cells all read as quantities")
    func numericColumnsReadQuantities() throws {
        func table(_ rows: [[String]]) throws -> [[[Span]]] {
            let cells = rows.map { "[" + $0.map { $0.isEmpty ? "[]" : #"[{"t":"\#($0)"}]"# }.joined(separator: ",") + "]" }
            let decoded = try decodeRows(#"[{"k":"t","kind":"md","block":{"type":"table","rows":["# + cells.joined(separator: ",") + "]}}]")
            return try #require(decoded.first?.block?.rows)
        }
        #expect(numericColumns(try table([
            ["", "before", "after"],
            ["p99, 64 goroutines", "4.82 ms", "0.19 ms"],
            ["throughput", "2.1M ops/s", "26.4M ops/s"],
            ["allocations per op", "2", "0"],
        ])) == [false, true, true])
        #expect(numericColumns(try table([
            ["metric", "share", "speedup", "cost", "delta"],
            ["a", "42%", "12.5x", "$1,024.50", "-0.5"],
            ["b", "\u{2014}", "3\u{00d7}", "$3", "+18"],
        ])) == [false, true, true, true, true])
        #expect(numericColumns(try table([
            ["name", "version", "date", "time", "note"],
            ["orb", "v1.2.3", "2025-04-12", "12:40", "4.82 ms then 0.19 ms"],
            ["pi", "1.8", "2025-04-13", "09:10", "fast"],
        ])) == [false, false, false, false, false])
        #expect(numericColumns(try table([["only", "a header"]])) == [false, false])
        #expect(numericColumns([]).isEmpty)
    }

    @Test("A list never reorders under a finger: held while touched, 1.5 s after, then at most once every 2 s")
    func heldOrderHoldsUnderTheFinger() {
        let abc = ["a", "b", "c"], cab = ["c", "a", "b"], bca = ["b", "c", "a"]
        var h = HeldOrder<String>()
        #expect(h.order(abc, now: 0, holding: false) == abc)
        #expect(h.wait(now: 0) == nil)
        // Held however long; a removed row goes at once, a new one waits at the end.
        #expect(h.order(cab, now: 1, holding: true) == abc)
        #expect(h.order(["d", "c", "a"], now: 60, holding: true) == ["a", "c", "d"])
        // Lifted at 61: the wait starts then, not when the finger came down.
        #expect(h.order(cab, now: 61, holding: false) == ["a", "c", "b"])
        #expect(h.wait(now: 61) == 1.5)
        #expect(h.order(cab, now: 62.4, holding: false) == ["a", "c", "b"])
        #expect(h.order(cab, now: 62.5, holding: false) == cab)
        // The next change waits for 2 s after the last one shown.
        #expect(h.order(bca, now: 63, holding: false) == cab)
        #expect(h.wait(now: 63) == 1.5)
        #expect(h.order(bca, now: 64.5, holding: false) == bca)
        #expect(h.wait(now: 64.5) == nil)
        #expect(HeldOrder.keep(["b", "c", "a"], ["a", "d", "b"]) == ["b", "a", "d"])
    }

    @Test("A refused login draws no window and signs in again, unless it is the machine's own")
    func pausedAccounts() throws {
        let read = try JSONDecoder().decode([Account].self, from: Data("""
        [{"id":"dead","paused":"refused","due":1000,"refusal":"login expired","windows":[{"name":"5h","left":42}]},
         {"id":"ambient","paused":"refused"},{"id":"spent","paused":"limit","windows":[{"name":"5h","left":0}]},{"id":"fine"}]
        """.utf8))
        #expect(read.map(\.reconnects) == [true, false, false, false])
        #expect(read.map(\.drawn.count) == [0, 0, 1, 0])
        #expect(read[0].due == 1000 && read[0].refusal == "login expired" && read[3].paused.isEmpty)
    }

    @Test("Usage belongs to the model's provider: its plan, else the week's spend, never another's plan")
    func planOrSpend() throws {
        let machine = try JSONDecoder().decode(Machine.self, from: Data("""
        {"plans":{"anthropic":{"plan":"max","windows":[{"name":"5h","left":42}]}},
         "spend":{"providers":{"google":4.213,"openrouter":128.4,"groq":0.004,"anthropic":31.2}}}
        """.utf8))
        func on(_ model: String) -> OrbKit.Tab { var t = OrbKit.Tab.blank; t.model = model; return t }
        #expect(Meter(on("anthropic/claude-opus-5-6"), on: machine)?.plan?.plan == "max")
        let google = Meter(on("google/gemini-4-neon"), on: machine)
        #expect(google?.plan == nil && google?.spent == 4.213)
        #expect(Meter(on("mistral/mistral-large"), on: machine) == nil)
        #expect(Meter(on("google/gemini-4-neon"), on: nil) == nil)
        #expect([4.213, 128.4, 0.004, 99.999].map(dollars) == ["$4.21", "$128", "<$0.01", "$100"])
        let listed = try JSONDecoder().decode([Account].self, from: Data(#"[{"provider":"google"}]"#.utf8))
        #expect(machine.spendOnly(listed).map(\.provider) == ["openrouter", "groq"])
    }
}
