import XCTest
@testable import Lasagna

/// Drafts, pane widths, moving between works from the keyboard, the ⌘K
/// switcher's search, the reconnecting banner and tool groups' summaries.
final class QualityOfLifeTests: XCTestCase {
    private func defaults() throws -> UserDefaults {
        let name = "lasagna-tests-\(UUID().uuidString)"
        let d = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { d.removePersistentDomain(forName: name) }
        return d
    }

    func testDraftsPerWork() throws {
        let drafts = Drafts(defaults: try defaults())
        drafts.set("w-1", "half a thought /work/w-1/attachments/1-shot.png ")
        drafts.set("w-2", "another")
        XCTAssertEqual(drafts.text("w-1"), "half a thought /work/w-1/attachments/1-shot.png ")
        drafts.set("w-2", "  \n")  // blank: forgotten
        XCTAssertEqual(drafts.text("w-2"), "")
        drafts.keep(only: ["w-2"])  // w-1 is gone
        XCTAssertEqual(drafts.text("w-1"), "")
        drafts.set("w-3", "sent soon")
        drafts.clear("w-3")
        XCTAssertNil(drafts.defaults.object(forKey: Drafts.key))
    }

    func testPaneWidths() throws {
        let d = try defaults()
        let p = PaneWidth.sidebar
        XCTAssertEqual(p.load(d), p.standard)
        XCTAssertEqual(p.clamp(10), p.min)
        XCTAssertEqual(p.clamp(5000), p.max)
        p.save(360, d)
        XCTAssertEqual(p.load(d), 360)
        p.save(p.standard, d)  // reset by double-click
        XCTAssertNil(d.object(forKey: p.key))
    }

    func testWorkNav() {
        let list = SampleData.works
        XCTAssertEqual(WorkNav.numbered(1, in: list), list[0].id)
        XCTAssertEqual(WorkNav.numbered(6, in: list), list[5].id)
        XCTAssertNil(WorkNav.numbered(7, in: list))
        XCTAssertNil(WorkNav.numbered(0, in: list))
        XCTAssertEqual(WorkNav.neighbour(of: list[0].id, step: -1, in: list), list.last?.id)
        XCTAssertEqual(WorkNav.neighbour(of: list[0].id, step: 1, in: list), list[1].id)
        XCTAssertEqual(WorkNav.neighbour(of: nil, step: -1, in: list), list.last?.id)
        XCTAssertNil(WorkNav.neighbour(of: nil, step: 1, in: []))
    }

    func testSwitcherSearch() {
        let ids = { (q: String) in StoreState.filter(SampleData.works, q).map(\.id) }
        XCTAssertEqual(ids("billing-service"), ["w-324c", "mini:w-92fa", "w-7e10"])  // repo, or a linked PR's
        XCTAssertEqual(ids("web-142"), [])  // branches aren't searched
        XCTAssertEqual(ids("api-318"), ["w-1a2b"])  // ticket
        XCTAssertEqual(ids("#4710"), ["w-7e10"])  // linked PR
        XCTAssertEqual(ids("login"), ["w-cac8"])  // summary
    }

    @MainActor
    func testReconnectingBanner() {
        let s = SampleData.store()
        s.connection = .down("the connection closed")
        XCTAssertFalse(s.reconnecting, "never live yet: the first connect isn't a lost one")
        s.everLive = true
        XCTAssertTrue(s.reconnecting)
        s.daemonDown = true
        XCTAssertFalse(s.reconnecting, "the daemon is down: the offline screen says so")
    }

    func testToolGroupSummary() {
        XCTAssertEqual(ToolGroup.summary(SampleData.markedChat.calls ?? []), "Edited 1 file, ran 4 shell commands")
        XCTAssertEqual(ToolGroup.summary([
            ChatCall(tool: "Read", summary: "a.go", ok: true, path: "a.go"),
            ChatCall(tool: "Read", summary: "a.go", ok: true, path: "a.go"),
            ChatCall(tool: "Grep", summary: "retry", ok: true),
            ChatCall(tool: "TodoWrite", summary: "", ok: true),
            ChatCall(tool: "mcp__jira__get", summary: "B-1", ok: true),
        ]), "Read 1 file, 1 search, used 1 other tool")
    }
}
