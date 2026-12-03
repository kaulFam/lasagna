import XCTest
@testable import Lasagna

final class WorkflowTests: XCTestCase {
    /// The daemon's workflow list, a chat item of a firing and a work's
    /// waiting firings decode; a rule encodes the way the daemon reads it.
    func testDecodeAndEncode() throws {
        let list = """
        {"workflows":[{"id":"wf-1","name":"Fix CI","on":true,"trigger":{"kind":"checks_failed"},"scope":{"kind":"repo","value":"api"},
          "actions":[{"kind":"tell_agent","text":"Fix {ci_failures}"}],"ask_first":true,"once_per_pr":false,
          "last_run":{"id":"wr-3","rule":"wf-1","rule_name":"Fix CI","work":"w-1","trigger":"checks_failed","why":"checks failed (#12)",
            "ref":"api #12","state":"done","did":["Told the agent"],"created":1700000000,"new_field":1}}],"on":1}
        """
        let l = try JSON.decoder.decode(WorkflowList.self, from: Data(list.utf8))
        XCTAssertEqual(l.workflows[0].asksFirst, true)
        XCTAssertEqual(l.workflows[0].oncePerPr, false)
        XCTAssertEqual(l.workflows[0].lastRun?.ref, "api #12")
        XCTAssertEqual(RuleText.lastRan(l.workflows[0].lastRun).hasSuffix("on api #12"), true)

        let ev = """
        {"type":"chat","id":"w-1","items":[{"id":"wf-wr-3","kind":"workflow","at":"2026-12-03T10:00:00Z",
          "workflow":{"id":"wr-3","rule":"wf-1","rule_name":"Fix CI","work":"w-1","trigger":"checks_failed","why":"x","state":"pending","plan":["Tell the agent"],"created":1}}]}
        """
        let e = try JSON.decoder.decode(Event.self, from: Data(ev.utf8))
        XCTAssertEqual(e.items?.first?.workflow?.isPending, true)

        let out = try JSONSerialization.jsonObject(with: JSON.encoder.encode(l.workflows[0].forSaving)) as? [String: Any]
        XCTAssertEqual(out?["ask_first"] as? Bool, true)
        XCTAssertEqual(out?["once_per_pr"] as? Bool, false)
        XCTAssertNil(out?["last_run"])
    }

    /// A rule missing its trigger or an action's value can't be saved.
    func testProblems() {
        var w = Workflow()
        w.name = "x"
        XCTAssertFalse(RuleText.problems(w).isEmpty)
        w.trigger.kind = "merged"
        w.actions = [WorkflowAction(kind: "move_ticket")]
        XCTAssertEqual(RuleText.problems(w), ["Fill in what each action needs."])
        w.actions[0].status = "Done"
        XCTAssertEqual(RuleText.problems(w), [])
    }

    /// A part Lasagna can't do stays unresolved through unrelated edits,
    /// and the status row and Save follow the same result.
    func testDraftResolvesOnlyTheUnmappedPart() {
        var w = Workflow()
        w.name = "Summarize on mention"
        w.actions = [WorkflowAction(kind: "tell_agent", text: "Summarize the PR thread")]
        var d = NewRuleDraft(workflow: w, parts: [
            WorkflowPart(text: "when someone mentions me in slack", role: "trigger", mapped: false,
                         reason: "Lasagna doesn't watch Slack.", closest: ["New review comments"]),
        ], problems: [NewRuleDraft.partProblem, "choose a trigger"])
        XCTAssertFalse(d.canSave)

        d.workflow.scope = WorkflowScope(kind: "repo", value: "api")
        guard case let .problem(reason, closest) = d.status else { return XCTFail("\(d.status)") }
        XCTAssertTrue(reason.hasPrefix("Lasagna doesn't watch Slack."))
        XCTAssertEqual(closest, ["New review comments"])
        XCTAssertFalse(d.canSave)

        d.workflow.trigger = WorkflowTrigger(kind: "review_comments")
        XCTAssertTrue(d.unresolved.isEmpty)
        XCTAssertEqual(d.status, .checking, "an edited rule waits for the daemon's check")
        XCTAssertFalse(d.canSave)

        d.problems = ["there is no repo \"api\""]
        d.checked = d.workflow.forSaving
        XCTAssertEqual(d.status, .problem("There is no repo \"api\".", closest: []))
        XCTAssertFalse(d.canSave)

        d.problems = []
        XCTAssertEqual(d.status, .ready)
        XCTAssertTrue(d.canSave)
    }
}
