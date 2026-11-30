import Carbon.HIToolbox
import XCTest
@testable import Lasagna

final class NoteTests: XCTestCase {
    func state(_ works: [Work], prompts: [String: Prompt] = [:]) -> StoreState {
        var s = StoreState()
        s.works = works
        s.prompts = prompts
        return s
    }

    let permission = Prompt(kind: PromptKind.permission, tool: "Bash", input: "gh pr merge 1",
                            options: [PromptOption(key: "1", label: "Yes"), PromptOption(key: "2", label: "Yes, and don't ask again"),
                                      PromptOption(key: "3", label: "No")], seen: "s1")

    func testPermissionNoteOncePerDialog() {
        let w = Work(id: "a", summary: "Merge it", status: Status.needsInput)
        let none = state([w])
        let asking = state([w], prompts: ["a": permission])
        let d = NoteDiff.between(none, asking, oldNodes: [], newNodes: [], front: nil)
        XCTAssertEqual(d.post.count, 1)
        let n = d.post[0]
        XCTAssertEqual(n.id, "prompt-a")
        XCTAssertEqual(n.category, NoteCategory.permission)
        XCTAssertEqual(n.info, ["seen": "s1", "allow": "1", "decline": "3"])
        XCTAssertTrue(n.body.contains("gh pr merge 1"))
        // The same dialog again: nothing new.
        XCTAssertEqual(NoteDiff.between(asking, asking, oldNodes: [], newNodes: [], front: nil), NoteDiff())
        // A new dialog replaces it under the same id.
        var next = permission
        next.seen = "s2"
        let d2 = NoteDiff.between(asking, state([w], prompts: ["a": next]), oldNodes: [], newNodes: [], front: nil)
        XCTAssertEqual(d2.post.map(\.id), ["prompt-a"])
        // Answered: taken away.
        let d3 = NoteDiff.between(asking, none, oldNodes: [], newNodes: [], front: nil)
        XCTAssertEqual(d3.post, [])
        XCTAssertEqual(d3.remove, ["prompt-a"])
        // The work in front gets none.
        XCTAssertEqual(NoteDiff.between(none, asking, oldNodes: [], newNodes: [], front: "a").post, [])
    }

    func testQuestionAndApprovalNotes() {
        let q = Prompt(kind: PromptKind.question, prompt: "Which repo?", options: [PromptOption(key: "1", label: "a")], seen: "q")
        let w = Work(id: "a", summary: "Pick", status: Status.needsInput)
        let d = NoteDiff.between(state([w]), state([w], prompts: ["a": q]), oldNodes: [], newNodes: [], front: nil)
        XCTAssertEqual(d.post.first?.category, NoteCategory.open)
        XCTAssertEqual(d.post.first?.body, "Asks: Which repo?")

        let ask = Approval(id: "a-1", work: "a", kind: "pr_create", summary: "Open a PR in tb")
        var withApproval = w
        withApproval.approvals = [ask]
        let d2 = NoteDiff.between(state([w]), state([withApproval]), oldNodes: [], newNodes: [], front: nil)
        XCTAssertEqual(d2.post.map(\.id), ["approval-a-1"])
        XCTAssertEqual(d2.post.first?.info, ["approval": "a-1"])
        XCTAssertEqual(NoteDiff.between(state([withApproval]), state([w]), oldNodes: [], newNodes: [], front: nil).remove, ["approval-a-1"])
    }

    func testDoneErrorAndNodeNotes() {
        let working = Work(id: "a", summary: "Build", status: Status.working)
        var idle = working
        idle.status = Status.idle
        var ended = working
        ended.status = Status.ended
        XCTAssertEqual(NoteDiff.between(state([working]), state([idle]), oldNodes: [], newNodes: [], front: nil).post.map(\.id), ["done-a"])
        XCTAssertEqual(NoteDiff.between(state([working]), state([idle]), oldNodes: [], newNodes: [], front: "a").post, [])
        XCTAssertEqual(NoteDiff.between(state([working]), state([ended]), oldNodes: [], newNodes: [], front: nil).post.map(\.kind), [.error])
        let on = Node(id: "n1", name: "mini", connected: true)
        var off = on
        off.connected = false
        var loggedOut = on
        loggedOut.logins = ["claude logged out"]
        let s = state([])
        XCTAssertEqual(NoteDiff.between(s, s, oldNodes: [on], newNodes: [off], front: nil).post.first?.body, "mini is offline")
        XCTAssertEqual(NoteDiff.between(s, s, oldNodes: [on], newNodes: [loggedOut], front: nil).post.first?.body, "mini: claude logged out")
    }
}

final class ExtrasTests: XCTestCase {
    func testVersions() {
        XCTAssertTrue(UpdateCheck.newer("v0.2.0", than: "0.1.12"))
        XCTAssertTrue(UpdateCheck.newer("v1.0.0", than: "v0.9.9"))
        XCTAssertFalse(UpdateCheck.newer("v0.1.12", than: "0.1.12"))
        XCTAssertFalse(UpdateCheck.newer("v0.1.11", than: "0.1.12"))
        XCTAssertFalse(UpdateCheck.newer("v0.2.0", than: "dev"), "a dev build is never offered an update")
    }

    func testUpdateFromLatestReleaseFile() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        XCTAssertNil(UpdateCheck.available(home: dir, appVersion: "0.1.0"))
        try #"{"tag":"v0.3.0","checked":1764547200}"#.write(to: dir.appendingPathComponent("latest-release.json"),
                                                            atomically: true, encoding: .utf8)
        XCTAssertEqual(UpdateCheck.available(home: dir, appVersion: "0.1.0"), "v0.3.0")
        XCTAssertNil(UpdateCheck.available(home: dir, appVersion: "0.3.0"))
    }

    func testJiraVia() {
        XCTAssertEqual(JiraConfig.via(yaml: "workdir: /w\njira:\n    issue_type: Task\n    via: connector\n    checked: x\n"), "connector")
        XCTAssertEqual(JiraConfig.via(yaml: "jira:\n  via: \"none\"\nweb:\n  via: acli\n"), "none")
        XCTAssertEqual(JiraConfig.via(yaml: "jira:\n    issue_type: Task\nweb:\n    via: other\n"), "acli", "no via means acli")
        XCTAssertEqual(JiraConfig.via(yaml: "workdir: /w\n"), "acli")
        XCTAssertEqual(JiraConfig.describe(nil), "Not set up: run lasagna setup")
    }

    func testHotKeyCombo() {
        XCTAssertEqual(HotKey.Combo.default.display, "⌥⌘L")
        XCTAssertEqual(HotKey.Combo(keyCode: UInt32(kVK_ANSI_K), modifiers: UInt32(controlKey | shiftKey)).display, "⌃⇧K")
    }

    func testSettingsDefaultsAndPersistence() throws {
        let name = "lasagna-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        let s = AppSettings(defaults: defaults)
        XCTAssertTrue(s.startDaemon)
        XCTAssertEqual(s.hotKey, .default)
        XCTAssertTrue(NoteKind.allCases.allSatisfy { s.notifies($0) })
        s.notify[.done] = false
        s.hotKey = HotKey.Combo(keyCode: UInt32(kVK_ANSI_K), modifiers: UInt32(cmdKey | optionKey))
        let again = AppSettings(defaults: defaults)
        XCTAssertFalse(again.notifies(.done))
        XCTAssertTrue(again.notifies(.prompt))
        XCTAssertEqual(again.hotKey.display, "⌥⌘K")
    }

    func testMenuBarPill() {
        XCTAssertEqual(MenuBarContent.pill(Work(id: "a", summary: "", status: Status.needsInput)), "Asked")
        XCTAssertEqual(MenuBarContent.pill(Work(id: "a", summary: "", status: Status.needsInput,
                                               approvals: [Approval(id: "x", work: "a", kind: "pr_create", summary: "")])), "Approval")
    }
}
