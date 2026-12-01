import Foundation

/// Example works, chat and prompts, for previews and the snapshot tests
/// that render the app's views to images.
enum SampleData {
    static let now = Date().timeIntervalSince1970

    static let works: [Work] = [
        Work(id: "w-1a2b", summary: "Add rate limits to the public search endpoint", status: Status.needsInput,
             statusDetail: "asks permission: Bash", created: Int64(now - 120),
             tickets: [Ticket(key: "API-318", title: "Rate limit search", status: "In Progress")],
             repos: [WorkRepo(name: "api", branch: "API-318-rate-limit")]),
        Work(id: "w-324c", summary: "Land the four PRs for the billing release", status: Status.idle,
             created: Int64(now - 1440),
             tickets: [Ticket(key: "BIL-77", title: "Billing release", status: "In Review",
                              url: "https://example.atlassian.net/browse/BIL-77")],
             repos: [WorkRepo(name: "billing-service", branch: "BIL-77-release", prs: [
                 PR(number: 812, title: "Prorate plan changes", state: "MERGED", url: "https://github.com/acme/billing-service/pull/812", ci: "passing"),
                 PR(number: 815, title: "Retry failed invoices", state: "OPEN", url: "https://github.com/acme/billing-service/pull/815", ci: "pending"),
                 PR(number: 819, title: "Tax lines on receipts", state: "OPEN", url: "https://github.com/acme/billing-service/pull/819", ci: "passing"),
                 PR(number: 821, title: "Invoice PDF footer", state: "OPEN", draft: true, url: "https://github.com/acme/billing-service/pull/821"),
             ])],
             links: [Link(n: 1, url: "https://docs.google.com/spreadsheets/d/x", title: "Release checklist", kind: "doc")]),
        Work(id: "mini:w-92fa", summary: "BIL-81: address review comments on #815", status: Status.working,
             created: Int64(now - 2460),
             tickets: [Ticket(key: "BIL-81", title: "Invoice retries", status: "In Progress")],
             repos: [WorkRepo(name: "billing-service", branch: "BIL-81-retries")], node: "mini"),
        Work(id: "w-cac8", summary: "Speed up login on the web app", status: Status.idle,
             created: Int64(now - 3 * 3600),
             repos: [WorkRepo(name: "web", branch: "WEB-142-login"), WorkRepo(name: "api", branch: "WEB-142-login")]),
        Work(id: "mini:w-d426", summary: "Nightly cleanup job stopped running", status: Status.idle,
             created: Int64(now - 5 * 3600), node: "mini", offline: true),
    ]

    static let chat: [ChatItem] = [
        ChatItem(id: "c1", kind: ChatKind.user, text: "where are the release PRs at?"),
        ChatItem(id: "c2", kind: ChatKind.tools, tookMs: 23000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr view 815 --json state,reviews", ok: true),
            ChatCall(tool: "Bash", summary: "gh pr checks 819", ok: true),
        ]),
        ChatItem(id: "c3", kind: ChatKind.assistant, markdown: """
        One of the four has merged. Here's where each one stands:

        | PR | Status |
        |---|---|
        | #812 Prorate plan changes | Merged |
        | #815 Retry failed invoices | Approved, CI running |
        | #819 Tax lines on receipts | Needs one more review |
        | #821 Invoice PDF footer | Draft |

        **#815** can merge once CI is green, and #819 is waiting on a code-owner review.
        """),
        ChatItem(id: "c4", kind: ChatKind.note, text: "Running scheduled check (2:50pm)"),
        ChatItem(id: "c5", kind: ChatKind.tools, tookMs: 12000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr checks 815", ok: true),
        ]),
        ChatItem(id: "c6", kind: ChatKind.assistant, markdown: "No new reviews yet. #815's CI moved on: `build` passed and the integration tests are running."),
        ChatItem(id: "c7", kind: ChatKind.user, text: "merge 815 once it's green"),
        ChatItem(id: "c8", kind: ChatKind.tools, tookMs: 4000, calls: [
            ChatCall(tool: "Bash", summary: "gh pr checks 815 --watch", ok: true, running: true),
        ]),
    ]

    static let permission = Prompt(kind: PromptKind.permission, tool: "Bash", input: "gh pr merge 815 --squash --delete-branch",
                                   options: [PromptOption(key: "1", label: "Yes"),
                                             PromptOption(key: "2", label: "Yes, and don't ask again for gh pr merge"),
                                             PromptOption(key: "3", label: "No, and tell Claude what to do differently")],
                                   seen: "s1")

    static let question = Prompt(kind: PromptKind.question, prompt: "Which branch should the fix go on?",
                                 options: [PromptOption(key: "1", label: "BIL-81-retries", description: "The open PR's branch"),
                                           PromptOption(key: "2", label: "A new branch", description: "Stacked on main")],
                                 other: "3", seen: "s2")

    static let nodes = [Node(id: "n1", name: "mini", connected: true, version: "v0.2.0")]

    /// A work's commands: Claude's own plus some of the user's, a
    /// project's and a plugin's.
    static let commands: [SlashCommand] = SlashMenu.builtins + [
        SlashCommand(name: "release-checklist", description: "Walk through the release checklist", source: "project"),
        SlashCommand(name: "review-pr", description: "Review a pull request against our conventions", source: "yours"),
        SlashCommand(name: "kit:triage", description: "Triage an alert from the on-call channel", source: "kit"),
        SlashCommand(name: "kit:retro", description: "Draft an incident retro", source: "kit"),
    ]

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
        for w in works { s.commands[w.id] = commands }
        return s
    }
}
