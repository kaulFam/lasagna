import XCTest
@testable import Lasagna

final class StoreTests: XCTestCase {
    func work(_ id: String, _ status: String = Status.idle, approvals: [Approval]? = nil, offline: Bool? = nil) -> Work {
        Work(id: id, summary: "work \(id)", status: status, approvals: approvals, offline: offline)
    }

    func item(_ id: String, _ text: String = "") -> ChatItem {
        ChatItem(id: id, kind: ChatKind.user, at: "2026-12-01T10:00:00Z", text: text)
    }

    func testReducer() {
        var s = StoreState()
        s.apply(Event(type: "snapshot", works: [work("a"), work("b")]))
        XCTAssertEqual(s.works.map(\.id), ["a", "b"])
        s.apply(Event(type: "created", work: work("c")))
        s.apply(Event(type: "updated", work: Work(id: "a", summary: "renamed", status: Status.idle)))
        XCTAssertEqual(s.works.map(\.id), ["a", "b", "c"])
        XCTAssertEqual(s.works[0].summary, "renamed")
        s.apply(Event(type: "status", id: "b", status: Status.needsInput, detail: "asks permission: Bash"))
        XCTAssertEqual(s.works[1].status, Status.needsInput)
        XCTAssertEqual(s.works[1].statusDetail, "asks permission: Bash")
        s.apply(Event(type: "removed", id: "c"))
        XCTAssertEqual(s.works.map(\.id), ["a", "b"])
        // A newer daemon's event changes nothing.
        let before = s
        s.apply(Event(type: "something-new", id: "a", status: Status.ended))
        XCTAssertEqual(s, before)
    }

    func testChatEvents() {
        var s = StoreState()
        s.apply(Event(type: "snapshot", works: [work("a")]))
        // Not opened yet: nothing kept, it loads whole when opened.
        s.apply(Event(type: "chat", id: "a", items: [item("1")]))
        XCTAssertNil(s.chats["a"])
        var t = ChatThread()
        t.items = [item("1", "one"), item("2", "two")]
        t.loaded = true
        s.chats["a"] = t
        var grown = item("2", "two, grown")
        grown.kind = ChatKind.tools
        s.apply(Event(type: "chat", id: "a", items: [grown, item("3", "three")]))
        XCTAssertEqual(s.chats["a"]?.items.map(\.id), ["1", "2", "3"])
        XCTAssertEqual(s.chats["a"]?.items[1].text, "two, grown")
        s.apply(Event(type: "removed", id: "a"))
        XCTAssertNil(s.chats["a"])
    }

    func testPrompts() {
        var s = StoreState()
        s.apply(Event(type: "snapshot", works: [work("a")]))
        let p = Prompt(kind: PromptKind.permission, tool: "Bash", options: [PromptOption(key: "1", label: "Yes")], seen: "x")
        s.apply(Event(type: "prompt", id: "a", prompt: p))
        XCTAssertEqual(s.prompts["a"], p)
        s.apply(Event(type: "prompt", id: "a", prompt: Prompt()))
        XCTAssertNil(s.prompts["a"])
        s.apply(Event(type: "prompt", id: "a", prompt: p))
        s.apply(Event(type: "prompt", id: "a"))
        XCTAssertNil(s.prompts["a"])
        s.apply(Event(type: "prompt", id: "a", prompt: p))
        s.apply(Event(type: "snapshot", works: [work("b")]))
        XCTAssertNil(s.prompts["a"], "a prompt of a work gone from the snapshot")
    }

    func testPaging() {
        var t = ChatThread()
        t.items = [item("3"), item("4")]
        t.cursor = "3"
        t.prepend(ChatPage(items: [item("1"), item("2"), item("3")], cursor: ""))
        XCTAssertEqual(t.items.map(\.id), ["1", "2", "3", "4"])
        XCTAssertNil(t.cursor)
    }

    func testSidebarOrder() {
        let ask = Approval(id: "a-1", work: "e", kind: "pr_create", summary: "open a PR")
        let works = [
            work("a", Status.idle), work("b", Status.working), work("c", Status.needsInput),
            work("d", Status.ended), work("e", Status.idle, approvals: [ask]), work("f", Status.starting),
            work("g", Status.needsInput, offline: true),
        ]
        // Status doesn't reorder: only pinning does.
        XCTAssertEqual(StoreState.sidebarOrder(works).map(\.id), ["a", "b", "c", "d", "e", "f", "g"])
        var pinned = works
        pinned[3].pinned = true
        XCTAssertEqual(StoreState.sidebarOrder(pinned).map(\.id), ["d", "a", "b", "c", "e", "f", "g"])
    }

    func testFilter() {
        var w = work("a")
        w.summary = "Speed up login"
        w.tickets = [Ticket(key: "B2B-7", title: "Slow")]
        w.linkedPrs = [PR(number: 815, title: "Cache tokens", url: "https://github.com/acme/tb/pull/815")]
        let other = work("b")
        XCTAssertEqual(StoreState.filter([w, other], "login").map(\.id), ["a"])
        XCTAssertEqual(StoreState.filter([w, other], "b2b-7").map(\.id), ["a"])
        XCTAssertEqual(StoreState.filter([w, other], "#815").map(\.id), ["a"])
        XCTAssertEqual(StoreState.filter([w, other], "cache").map(\.id), ["a"])
        XCTAssertEqual(StoreState.filter([w, other], "  ").count, 2)
    }

    func testBackoff() {
        var b = Backoff(min: 0.5, max: 4)
        XCTAssertEqual([b.fail(), b.fail(), b.fail(), b.fail(), b.fail()], [0.5, 1, 2, 4, 4])
        b.reset()
        XCTAssertEqual(b.fail(), 0.5)
    }
}

final class ViewHelperTests: XCTestCase {
    func testInitialsAndAge() {
        XCTAssertEqual(WorkRow.initials("billing-service"), "BS")
        XCTAssertEqual(WorkRow.initials("lasagna"), "LA")
        let w = Work(id: "a", summary: "", status: Status.idle, created: 1000)
        XCTAssertEqual(WorkRow.age(w, now: Date(timeIntervalSince1970: 1030)), "now")
        XCTAssertEqual(WorkRow.age(w, now: Date(timeIntervalSince1970: 1000 + 125 * 60)), "2h")
        XCTAssertEqual(WorkRow.age(w, last: Date(timeIntervalSince1970: 5000), now: Date(timeIntervalSince1970: 5300)), "5m")
        var remote = w
        remote.node = "mini"
        XCTAssertEqual(WorkRow.secondLine(remote), "on mini")
    }

    func testStatusPill() {
        XCTAssertEqual(StatusPill.kind(Work(id: "a", summary: "", status: Status.needsInput)), .asked)
        XCTAssertEqual(StatusPill.kind(Work(id: "a", summary: "", status: Status.working)), .working)
        XCTAssertEqual(StatusPill.kind(Work(id: "a", summary: "", status: Status.idle)), .done)
        XCTAssertEqual(StatusPill.kind(Work(id: "a", summary: "", status: Status.ended)), .error)
        XCTAssertEqual(StatusPill.kind(Work(id: "a", summary: "", status: Status.working, offline: true)), .offline)
    }

    func testPRGlyphs() {
        func pr(_ state: String, draft: Bool = false, ci: String = "") -> PR {
            PR(number: 1, state: state, draft: draft, url: "u", ci: ci)
        }
        XCTAssertEqual(DetailsPanel.glyph(pr("MERGED")), "◆")
        XCTAssertEqual(DetailsPanel.glyph(pr("CLOSED")), "✕")
        XCTAssertEqual(DetailsPanel.glyph(pr("OPEN", draft: true)), "◌")
        XCTAssertEqual(DetailsPanel.glyph(pr("OPEN", ci: "passing")), "✓")
        XCTAssertEqual(DetailsPanel.glyph(pr("OPEN", ci: "failing")), "✗")
        XCTAssertEqual(DetailsPanel.glyph(pr("OPEN", ci: "pending")), "●")
    }

    func testTicketKeysAndTook() {
        XCTAssertEqual(NewWorkSheet.keys("B2B-12 and STA-3 then B2B-12 again, not b2b-4"), ["B2B-12", "STA-3"])
        XCTAssertEqual(ToolGroup.took(23000), "23s")
        XCTAssertEqual(ToolGroup.took(134_000), "2m 14s")
    }

    func testScreenFrameDrawing() {
        let f = ScreenFrame(t: "screen", cols: 10, rows: 2, lines: ["ab", "\u{1b}[1mcd"], cx: 2, cy: 1, cursor: true)
        XCTAssertEqual(f.drawing, "\u{1b}[?25l\u{1b}[H\u{1b}[0mab\u{1b}[0m\u{1b}[K\r\n\u{1b}[0m\u{1b}[1mcd\u{1b}[0m\u{1b}[K\u{1b}[0m\u{1b}[J\u{1b}[2;3H\u{1b}[?25h")
    }

    func testStagedUpdatePath() {
        XCTAssertEqual(Updater.staged(beside: URL(fileURLWithPath: "/Users/x/Applications/Lasagna.app")).path,
                       "/Users/x/Applications/.Lasagna-next.app")
    }
}
