# Lasagna for Mac: plan

A native macOS app for Lasagna, in SwiftUI, modelled on T3 Code (pingdotgg/t3code). The left column lists works, the centre shows the agent as a chat, and the right holds the work's details. Like the TUI and the web UI, it is a client of the daemon. The TUI stays.

## Decisions

- **Native SwiftUI.** Not a web view in a shell. It targets macOS 14 and up.
- **Agents stay real Claude Code sessions in tmux.** The chat view is built from Claude's transcript (`~/.claude/projects/.../<session>.jsonl`, which the daemon already reads for "done" and "asked you something"). The composer types into the running Claude through the daemon's `send` API. Plugins, hooks, MCP and the TUI's agent pane are unchanged. There is no headless or SDK mode.
- **The terminal is one keystroke away.** Cmd+T swaps the chat for the agent's terminal (SwiftTerm on the daemon's terminal stream), for anything the chat can't show.
- **Unsigned for now.** It's ad-hoc signed and shipped as `Lasagna.app.zip` on GitHub Releases. `install.sh` and `lasagna update` install it with curl, so macOS never quarantines it and it opens without a Gatekeeper prompt. A browser download needs "Open Anyway" once in System Settings. We sign and notarize later if other people use it.
- **Works on a second machine come free.** The main daemon already lists them and proxies their API calls and terminal streams.

## Layout

```
┌──────────────────┬──────────────────────────────────────────┬─────────────────────┐
│ ⌕ Search      ✎  │ tts-business / Speed up login         ⌘T │ Tickets             │
│                  │                                          │  B2B-3720 In Review │
│ TB  ? Approval   │          ┌───────────────────────────┐   │ Repos               │
│ Rate limit sea…  │          │ speed up login, see B2B-… │   │  tts-business       │
│ ⎇ B2B-3720       │          └───────────────────────────┘   │   ⎇ B2B-3720-login  │
│                  │  Worked for 2m 14s ›                     │ PRs                 │
│ AS  ● Done   24m │  Login is now 40% faster. …              │  ● #4627 CI green   │
│ PLAT-5799 revi…  │  | Check | Result |                      │ Docs                │
│ ⇢ mini           │                                          │ Attachments         │
│                  │  ┌ APPROVAL NEEDED ─────────────────┐    │                     │
│ …                │  │ Bash  pnpm db:migrate            │    │ Run on: this Mac    │
│                  │  │ [Allow once] [Allow session] [No]│    │                     │
│ Completed  12 ›  │  └──────────────────────────────────┘    │                     │
│ ⚙  nodes 1/1     │  ┌ Ask anything ─────────────── ↑ ┐      │                     │
│                  │  └────────────────────────────────┘      │                     │
└──────────────────┴──────────────────────────────────────────┴─────────────────────┘
```

- **Sidebar.**
  - Each row shows the work's repo badges, its summary, a branch or ticket line, a status pill, and the age of its last activity. The pills are: Approval (amber), Asked (amber), Working (spinner), Done (green), Error (red) and offline (grey).
  - Rows for works on a second machine carry `⇢ mini`.
  - At the top: search and a new-work button (Cmd+N). At the bottom: Completed (the history), settings, and the node status.
- **Centre.**
  - Your messages appear as bubbles. Agent text renders as markdown, with tables and code.
  - A run of tool calls collapses to "Worked for 2m 14s ›", which expands to show each call.
  - Approval cards come from two sources: Claude's permission prompts, and Lasagna's own approvals (ticket and PR creation).
  - When the agent asks a question (AskUserQuestion), the question shows as a card with its options as buttons.
  - The composer takes pasted or dropped images, which go in as attachments as `a` does today. Enter sends.
  - The header shows the work's summary (editable in place), Cmd+T for the terminal, and complete.
- **Right panel.** The work pane: tickets, repos and branches, PRs grouped by repo (CI and merge state), docs and attachments. Links open in the browser. Adding or removing a link and editing the summary also live here.

## Mac features

- Notifications when a work needs approval, has asked something, finished, or failed. Approval notifications carry Allow and Decline buttons.
- A menu bar item with the count of works waiting on you. Its list opens a work.
- A dock badge with the same count.
- A global hotkey to bring the app forward.
- Drag files or screenshots onto a work to attach them.
- A login item, so the daemon keeps running (launchd).

## Daemon work this needs

1. **Transcript API.** `GET /works/{id}/chat` returns the conversation parsed into items: user message, assistant text, tool-call group (calls, durations, results trimmed), question, and approval. New items stream over the existing events (`chat` events with an append cursor), driven by the hooks the daemon already receives, plus a tail of the JSONL. Sidechain (subagent) lines fold into their group.
2. **Real approve/decline for Claude's permission prompts.**
   - A `PermissionRequest` hook (to verify against the current Claude Code hooks) waits on the daemon for a decision from any client: app, TUI, web, or a notification button.
   - If no decision arrives within a short wait, it falls back to Claude's normal dialog in the terminal.
   - If that hook can't decide, the fallback is to answer the dialog by sending its keys.
3. **Questions.** Lasagna detects AskUserQuestion and elicitation prompts today. They get a structured form (the question and its options) that clients can answer.
4. **An app key on events.** Notifications need to open the right work and say what the event was.

The TUI and web get the transcript API too. The web UI can grow the same chat view later.

## Build and release

- The app lives in `macapp/` as a SwiftPM package, buildable without Xcode project files (`swift build`, plus a small script that assembles the `.app` bundle).
- PR CI is unchanged. The Swift build runs only when `macapp/` changes, on a macOS runner.
- On a release tag, release.yml also builds the universal app, ad-hoc signs it, zips it, and attaches `Lasagna.app.zip` plus its checksum. `install.sh` and `lasagna update` put it in `~/Applications`.

## Stages (one PR each)

1. **Daemon: chat and decisions.**
   - The transcript API and chat events.
   - Permission prompts decided through the daemon.
   - Structured questions.
   - Tests use recorded transcript fixtures.
2. **App skeleton.**
   - `macapp/`, packaging, release job, and install and update.
   - The sidebar with live status and a read-only chat view.
3. **Talk to it.** The composer, approval and question cards, image paste and drop, and the terminal toggle.
4. **Details and actions.** The right panel, new work (with Run on), edit, link, complete, and history.
5. **Mac features.** Notifications with actions, the menu bar item, the dock badge, the hotkey, and the login item.
6. **Polish.** Settings (web on/off, nodes, Jira), the icon, and an update prompt.

## Not now

- The App Store, signing and notarization.
- A Windows or Linux app.
- Running agents headless (no TUI).
- Diffs in the app. The PR card links to GitHub. A changed-files view is a possible later stage.

The app can't be checked by eye from automation, because no GUI apps run in the background on Vaibhav's machine. Each UI stage ends with a short list of things to try by hand.
