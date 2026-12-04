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

    /// A Before rule's takes, its round and the daemon's notes decode; a
    /// take names several teammates and still tells older daemons the first.
    func testBeforeRoundAndSeveralTeammates() throws {
        let rule = """
        {"id":"wf-6","name":"Pre-review","on":true,"trigger":{"kind":"before_pr"},"scope":{"kind":"any"},
          "actions":[{"kind":"prereview","teammates":["dortiz","pshah"],"teammate":"dortiz","outcome":"fix"}],"once_per_pr":true,
          "last_run":{"id":"wr-1","rule":"wf-6","rule_name":"Pre-review","work":"w-1","trigger":"before_pr","why":"x","state":"done",
            "created":1,"before":{"kind":"pr","repo":"api","phase":"sent","takes":[
              {"login":"dortiz","name":"Dana Ortiz","state":"done","findings":2,"prereview":"p-1"},
              {"login":"pshah","state":"done","findings":0}]}}}
        """
        let w = try JSON.decoder.decode(Workflow.self, from: Data(rule.utf8))
        XCTAssertEqual(w.actions[0].takers, ["dortiz", "pshah"])
        let b = try XCTUnwrap(w.lastRun?.before)
        XCTAssertEqual(BeforeText.entry(b.takes[0], phase: b.phase), "Dana (2 findings, sent to the agent)")
        XCTAssertEqual(BeforeText.entry(b.takes[1], phase: b.phase), "pshah (no concerns)")

        let old = try JSON.decoder.decode(WorkflowAction.self, from: Data(#"{"kind":"prereview","teammate":"dortiz"}"#.utf8))
        XCTAssertEqual(old.takers, ["dortiz"])
        let out = try JSONSerialization.jsonObject(with: JSON.encoder.encode(old)) as? [String: Any]
        XCTAssertEqual(out?["teammates"] as? [String], ["dortiz"])
        XCTAssertEqual(out?["teammate"] as? String, "dortiz")

        let p = try JSON.decoder.decode(WorkflowProblems.self, from: Data(#"{"problems":[],"notes":["Before-PR rules run for works on this Mac."]}"#.utf8))
        XCTAssertEqual(p.notes, ["Before-PR rules run for works on this Mac."])
        let d = try JSON.decoder.decode(WorkflowDraft.self, from: Data(#"{"workflow":{},"notes":["n"],"ok":true}"#.utf8))
        XCTAssertEqual(d.notes, ["n"])
    }

    /// A take reads by first names, and its outcome by the trigger.
    func testTakeText() {
        var cat = WorkflowCatalog.standard
        cat.teammateNames = ["dortiz": "Dana Ortiz", "pshah": "Priya Shah"]
        var a = WorkflowAction(kind: "prereview", outcome: "fix")
        XCTAssertEqual(RuleText.takeFrom(a, cat), "Get a take from…")
        XCTAssertFalse(RuleText.complete(a))
        a.takers = ["dortiz", "pshah"]
        XCTAssertEqual(RuleText.takeFrom(a, cat), "Get a take from Dana, Priya")
        XCTAssertEqual(RuleText.action(a, cat, trigger: "before_pr"), "Get a take from Dana, Priya → fix, then open")
        XCTAssertEqual(RuleText.action(a, cat, trigger: "pr_opened"), "Get a take from Dana, Priya → fix findings")
    }
}
