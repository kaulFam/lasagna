import Foundation

/// Example works, chat and prompts, for previews and the snapshot tests
/// that render the app's views to images.
enum SampleData {
    static let now = Date().timeIntervalSince1970

    static let works: [Work] = [
        Work(id: "w-1a2b", summary: "Rate limit the public search endpoint", status: Status.needsInput,
             statusDetail: "asks permission: Bash", created: Int64(now - 120),
             tickets: [Ticket(key: "B2B-3720", title: "Rate limit search", status: "In Progress")],
             repos: [WorkRepo(name: "tts-business", branch: "B2B-3720-rate-limit")]),
        Work(id: "w-324c", summary: "Track review and merge of 7 app-security PRs", status: Status.idle,
             created: Int64(now - 1440),
             tickets: [Ticket(key: "PLAT-5739", title: "Deactivate suspended accounts", status: "In Review",
                              url: "https://example.atlassian.net/browse/PLAT-5739")],
             repos: [WorkRepo(name: "appian-server", branch: "PLAT-5739-suspend", prs: [
                 PR(number: 21482, title: "Deactivate suspended account", state: "MERGED", url: "https://github.com/o/r/pull/21482", ci: "passing"),
                 PR(number: 21491, title: "PEP check invalidation", state: "OPEN", url: "https://github.com/o/r/pull/21491", ci: "pending"),
                 PR(number: 21505, title: "Password hash in OAuth grants", state: "OPEN", url: "https://github.com/o/r/pull/21505", ci: "passing"),
                 PR(number: 21483, title: "Bulk suspend limits", state: "OPEN", draft: true, url: "https://github.com/o/r/pull/21483"),
             ])],
             links: [Link(n: 1, url: "https://docs.google.com/spreadsheets/d/x", title: "Security PR tracker", kind: "doc")]),
        Work(id: "mini:w-92fa", summary: "PLAT-5799: address review comments on PR #21491", status: Status.working,
             created: Int64(now - 2460),
             tickets: [Ticket(key: "PLAT-5799", title: "PEP invalidation", status: "In Progress")],
             repos: [WorkRepo(name: "appian-server", branch: "PLAT-5799-pep")], node: "mini"),
        Work(id: "w-cac8", summary: "Speed up login on the web app", status: Status.idle,
             created: Int64(now - 3 * 3600),
             repos: [WorkRepo(name: "tts-business", branch: "B2B-3721-login"), WorkRepo(name: "appian-server", branch: "B2B-3721-login")]),
        Work(id: "mini:w-d426", summary: "Security sweep: hourly job expired", status: Status.idle,
             created: Int64(now - 5 * 3600), node: "mini", offline: true),
    ]

    static let chat: [ChatItem] = [
        ChatItem(id: "c1", kind: ChatKind.user, text: "latest status of these?"),
        ChatItem(id: "c2", kind: ChatKind.tools, tookMs: 23000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr view 21491 --json state,reviews", ok: true),
            ChatCall(tool: "Bash", summary: "gh pr checks 21505", ok: true),
        ]),
        ChatItem(id: "c3", kind: ChatKind.assistant, markdown: """
        Three of the seven PRs have merged. Here's where each one stands:

        | PR | Status |
        |---|---|
        | #21482 PLAT-5739 | Merged |
        | #21491 PLAT-5799 | Approved, CI running |
        | #21505 PLAT-5920 | Blocked: needs a code-owner review |
        | #21483 PLAT-5796 | No reviews yet, CI green |

        #21483 still needs someone to review it, and **#21505** probably needs one more approval before it can merge.
        """),
        ChatItem(id: "c4", kind: ChatKind.note, text: "Running scheduled task (2:50pm)"),
        ChatItem(id: "c5", kind: ChatKind.tools, tookMs: 12000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr view 21491", ok: true),
        ]),
        ChatItem(id: "c6", kind: ChatKind.assistant, markdown: "No new reviews or merges. #21491's CI moved on: `compile` passed and the integration tests are running, so it stays blocked until they finish."),
        ChatItem(id: "c7", kind: ChatKind.user, text: "merge 21491 once it's green"),
        ChatItem(id: "c8", kind: ChatKind.tools, tookMs: 4000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr checks 21491 --watch", ok: true, running: true),
        ]),
    ]

    static let permission = Prompt(kind: PromptKind.permission, tool: "Bash", input: "gh pr merge 21491 --squash --delete-branch",
                                   options: [PromptOption(key: "1", label: "Yes"),
                                             PromptOption(key: "2", label: "Yes, and don't ask again for gh pr merge"),
                                             PromptOption(key: "3", label: "No, and tell Claude what to do differently")],
                                   seen: "s1")

    static let question = Prompt(kind: PromptKind.question, prompt: "Which branch should the fix go on?",
                                 options: [PromptOption(key: "1", label: "PLAT-5799-pep", description: "The open PR's branch"),
                                           PromptOption(key: "2", label: "A new branch", description: "Stacked on main")],
                                 other: "3", seen: "s2")

    static let nodes = [Node(id: "n1", name: "mini", connected: true, version: "v0.2.0")]

    @MainActor
    static func store(selected: String = "w-324c", prompt: Prompt? = nil, terminal: Bool = false) -> AppStore {
        // Nothing listens there, so nothing reaches a real daemon.
        let s = AppStore(client: DaemonClient(config: DaemonConfig(
            home: FileManager.default.temporaryDirectory.appendingPathComponent("lasagna-sample"),
            addr: "127.0.0.1:9", token: "sample")))
        s.state.works = works
        for w in works {
            s.state.chats[w.id] = ChatThread(items: w.id == "w-324c" ? chat : [], cursor: nil, loaded: true)
        }
        if let p = prompt { s.state.prompts[selected] = p }
        s.selectedID = selected
        s.connection = .live
        s.nodes = nodes
        s.completedCount = 12
        s.showTerminal = terminal
        return s
    }
}
