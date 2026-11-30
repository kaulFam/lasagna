# Lasagna

One place to run many Claude Code agents across the repos in your work dir. Each piece of work gets its own agent, its own git worktrees and branches, and keeps track of its tickets, PRs, docs and screenshots, so you can run several at once and see at a glance which ones need you.

It's a terminal UI on top of tmux, with a small daemon behind it. It runs on one machine or several, with a terminal UI, a web UI and a Mac app; remote boxes are next.

## Web UI

The daemon also serves the UI to a browser. Press `w` on the rail (or run `lasagna web`) to see its link, and:

- `s` (or `lasagna web on`) serves it on this machine's Tailscale address too, so your other devices on the tailnet can open it. `s` again (or `lasagna web off`) stops that. The choice is kept in `~/.lasagna/config.yaml` (`web: {enabled, port}`), so a restarted daemon serves it again; the port is the daemon's own (7433) unless `web.port` says otherwise.
- `o` (or `lasagna web open`) opens the link in Chrome, or the default browser if Chrome isn't installed.
- `c` copies the link.

The link holds the daemon's token, so opening it signs the browser in (for 30 days, or until you sign out) and the token is dropped from the address bar. The link is a key: keep it to your own devices. Without it, the sign-in page takes the token from `~/.lasagna/token`.

Without Tailscale the web UI still works on the machine itself, at `http://127.0.0.1:7433`. The first time the daemon serves on the tailnet, macOS may ask whether `lasagna` may accept incoming connections: allow it.

On a wide screen it shows the rail, the agent's terminal and the work pane side by side; on a tablet the rail is a drawer. On a phone it has three tabs: Works (with a count of works that need you), Agent and Details. The Agent tab has the terminal, a box to type a message into, and keys a phone keyboard lacks (Esc, Ctrl-C, arrows, Tab, Enter, 1/2/3, y/n). Fit resizes the agent's window to the phone while it is open there; it goes back to your terminal's size when the last browser fitting it closes (or stops answering), and `f` on the rail takes it back at any time.

## Mac app

On a Mac, `install.sh` and `lasagna update` also install Lasagna.app to `~/Applications` (`LASAGNA_NO_APP=1` skips it). Open it with `lasagna app`. It is another client of the same daemon, beside the TUI and the web UI: works on the left, the agent's conversation as a chat in the middle, the work's details on the right. The agents are the same Claude Code sessions in tmux, so the TUI keeps working as before.

- The chat is read from Claude's transcript. Return sends a message, Shift-Return makes a new line, a pasted or dropped screenshot is attached and its path put in the message, and Esc interrupts.
- When Claude asks for permission or asks a question, the dialog shows as a card above the composer. The app answers it only while the same dialog is still on the agent's screen; if it changed, the card reloads.
- ⌘T shows the agent's terminal. ⌘N makes a work (Run on picks a joined machine), ⌘E edits the summary, ⌘L adds a link, ⌘⌫ completes the work, ⌘K searches, ⌘1 to ⌘9 and ⌘[ ⌘] move between works, ⌘⌥0 shows or hides the details.
- If the daemon isn't running, the app says so and its Start button starts it. The app also starts it when it opens, unless Settings says not to.
- Notifications tell you when a work asks for permission or has a question, when Lasagna wants your approval for a ticket or PR, when a work is done, when an agent ends, and when a joined machine goes offline or is logged out. Allow, Decline and Approve work from the notification itself. Each kind has a switch in Settings.
- The menu bar item and the Dock icon count the works waiting on you; the menu lists them. ⌥⌘L brings Lasagna forward from any app (change it in Settings).
- Settings (⌘,) has the login item, the hotkey, the notifications, the web UI's link, the joined machines (invite and remove) and how Jira is reached. When a newer release is out, the app offers to update itself.

The app is ad-hoc signed. Installed with curl it opens without a Gatekeeper prompt; downloaded in a browser it needs System Settings → Privacy & Security → Open Anyway once. While it runs, `lasagna update` leaves the new version beside it, and it swaps in when you next open the app.

## Second machine

Another Mac can run works for this one. The second machine connects to this one, the main, and not the other way round, so set it up first while you are at it:

1. On the second machine, install Lasagna and run setup there, so its Claude, gh, Jira and repos all work on their own:

   ```sh
   curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
   lasagna setup
   ```
2. On the main: `lasagna node invite` prints a command with a one-time code (it works once, for 10 minutes), for example `lasagna join mac.tail1234.ts.net:7433 3f9a1c2b7d04`.
3. On the second machine: run that command (`--name mini` names it; its host name otherwise).

Its daemon trades the code for a node token, keeps both in its `~/.lasagna/config.yaml` (`remote:`), and from then on keeps one connection open to the main, trying again (from 1 up to every 30 seconds) whenever it drops, and again when either daemon restarts. The main never connects to it and doesn't need its address. The second machine works on its own whether or not the main is up.

- `lasagna node ls` on the main lists the machines, connected or offline, with their version and when they were last seen; a version different from the main's is flagged. The rail's header shows `nodes 1/1` (connected/total).
- `lasagna node remove <name>` forgets one: its token stops working and it disconnects.
- `lasagna join` on the second machine says whether it is connected; `lasagna join --leave` disconnects and forgets the main.

Inviting serves the main on its Tailscale address (as `lasagna web on` does) for the joins and connections; that alone doesn't turn the web UI on there. The main keeps only a hash of each node's token.

**Its works on the main.** The main's rail and web UI list the second machine's works after its own, each marked `⇢ mini`, with their status kept live (the second machine sends its works when it connects and whenever they change). On the main they're named `mini:<id>`, so they never clash with its own. The second machine's own rail shows only its own works.

**Start and drive them from the main.** Both machines need this version: run `lasagna update` on each.

- **Start one there:** `n` on the main's rail has a `run on:` row (shown once a machine has joined). It picks this Mac unless you change it with ←/→; an offline machine is listed but can't be picked. The work is made on the second machine exactly as if you'd pressed `n` there: its folder, its agent and its tmux session all live there, pasted screenshots included. The web UI's New work has the same "Run on" choice, `lasagna work new ... --node mini` does it from a script, and an agent's `work_create` takes `node`.
- **Drive one:** Enter or a click on its card opens it like a local work. The main makes a session of its own for it: its rail, the work pane, and in the middle `lasagna attach mini:<id>`, which streams the second machine's agent pane (what's on screen comes down, your keys go up, and the second machine sizes that pane to yours). The work pane works as usual: edit the summary, add images and links, remove links, answer approvals with y/n, and `x` to complete (the second machine checks for unsaved work). The web UI's terminal and input bar work the same way.
- **When it drops:** the agent pane says `mini is offline, reconnecting…` and picks up again once the second machine is back. Closing or detaching on the main never stops the agent there. While it's offline its works stay listed, greyed, as `○ offline`, as it last described them, and Enter only shows those details.

**Logins live on the second machine.** Its agents use that Mac's own Claude, gh and Jira logins, not the main's. When one runs out, type `/login` in the work's agent pane from the main (open the URL it shows on any device and paste the code back), or run `claude auth login` or `gh auth login` on that Mac. The second machine checks its Claude and gh logins when it connects and every 10 minutes: `lasagna node ls` names the one that ran out, the rail's `nodes 1/1 !` turns yellow, and `n` notes it when you pick that machine. A work started there still starts; its agent waits for the login.

The second machine only does what's on its allow-list for the main: its works' API calls (read, create, start, resume, edit, links, images, approvals, complete, typing into the agent) and the terminal stream. It always runs Claude in works the main starts there; the main can't choose another command. A machine on an older version answers that it needs `lasagna update`.

## Install

From the folder that holds your repos:

```sh
cd ~/code/my-work-dir
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
```

This downloads one binary to `~/.local/bin/lasagna` and offers to run `lasagna setup`. Setup finds the repos in the folder, checks your machine, offers to fix what it can, and writes `~/.lasagna/config.yaml`. It checks:

- tmux 3.4 or newer, and git
- Claude Code installed and logged in
- `gh` logged in
- each repo's mise config is trusted, and a repo that uses git-crypt has its main checkout unlocked
- a way to reach Jira (see below)

**Jira.** Lasagna uses whatever you already have, and setup finds it once and remembers it:

- **Claude's Atlassian connector**, when `claude mcp list` shows it connected. Each agent makes and reads tickets with its own Atlassian tools and tells Lasagna the key, title and status. Lasagna can't read Jira itself this way, so a ticket's status is what the agent last reported, and the work pane says how old it is (`In Progress · 2h ago`).
- **`acli`**, when it's logged in. Lasagna makes and reads tickets itself and keeps their status fresh. If you have both, acli is used.

With neither, the Jira check fails with both fixes (connect the connector in Claude, or `acli jira auth login --web`). Lasagna still works, and ticket keys in a summary still link, but it can't create tickets. Run `lasagna setup` again after connecting either.

Nothing is installed into Claude Code: no plugin, and no edits to `~/.claude/settings.json`. Everything the agents need is passed to each agent's own process when Lasagna starts it.

| To | Run |
| --- | --- |
| Update | `lasagna update`, or `U` when the rail says a new version is available. Agents keep running. |
| Stop everything | `lasagna stop`. Works are kept; Enter on one resumes it. |
| Remove everything | `lasagna uninstall`. It lists what it removes, and refuses while a work has changes that exist nowhere else. |

Details: [docs/install-and-onboarding.md](docs/install-and-onboarding.md).

## Quick start

```sh
cd ~/code/my-work-dir
lasagna
```

Press `n`, describe the work, and press Enter. Lasagna starts a Claude for it and shows it to you.

## The screen

```
┌ rail ──────────────┬ agent ─────────────────────────┬ work ──────────────────────┐
│ ┏━━━━━━━━━━━━━━━━┓ │ Claude Code, working on the    │ Work w-c136                │
│ ┃▸ Speed up login┃ │ selected piece of work         │ Speed up login             │
│ ┃● done          ┃ │                                │ ● done                     │
│ ┗━━━━━━━━━━━━━━━━┛ │                                │ Tickets                    │
│ ╭────────────────╮ │                                │   B2B-3720 In Progress     │
│ │Fix the alert   │ │                                │ Repos                      │
│ │? asks permissi…│ │                                │   tts-business             │
│ ╰────────────────╯ │                                │ PRs  1 open                │
│                    │                                │   tts-business             │
│                    │                                │     ✓ #4702 · approved · … │
└────────────────────┴────────────────────────────────┴────────────────────────────┘
```

- **Rail (left):** one card per work. The work on screen is a filled card with a heavy border. While you move the cursor with `j`/`k`, the card it's on has a white double border.
- **Agent (middle):** the work's Claude. Click it or move to it to type.
- **Work pane (right):** what the work has: tickets, repos, PRs, docs, screenshots and related works.

### What a card says

The border's colour and the last line say what each work is doing:

| Card | Meaning |
| --- | --- |
| `✻ working` (orange) | Claude is working. |
| `● done` (green) | Claude finished its turn. |
| `? asked you something` (blue) | Claude finished, and its last message asks you a question or offers choices. |
| `? asks permission: Bash` (blue) | Claude is waiting on a permission prompt. |
| `? has a question for you` (blue) | Claude asked with its question tool. |
| `? needs your OK: create ticket in B2B` (blue) | Lasagna wants your y/n before a ticket or PR is created (see below). |
| `▷ queued · enter starts it` | A work waiting to be started, e.g. one Claude spun off. |
| `✓ ready to complete` (green) | All of the work's PRs are merged or closed. |
| `✕ ended · enter resumes` (grey) | The work's Claude has exited. Enter or a click starts it again (see below). |
| `… starting`, `· running` (grey) | Starting up, or an agent Lasagna can't hear from. |

## Working with works

A **work** is one piece of work: a summary you can edit, a folder with one Claude in it, and any number of tickets, repos and PRs.

**Starting one.** `n` opens a box for a summary and an optional Jira space.

- A ticket key in the summary (`B2B-3720 speed up login`) links that ticket.
- With no key, a Jira space gets a ticket titled with the summary: acli creates it, or with the Atlassian connector the agent is asked to create it first thing.
- With neither, the work has no ticket.
- Ctrl+V pastes a screenshot from the clipboard, and dragging an image file onto the terminal attaches it. Claude is told to look at the images first.

**The work pane** lists, top to bottom:

| Section | What's in it |
| --- | --- |
| Needs your OK | Tickets or PRs waiting for your y/n. |
| Tickets | Linked tickets with their Jira status, and how old it is when the agent reported it. |
| Repos | Each repo the work touched, with its branch. |
| PRs | Grouped by repo, the most urgent first. Open PRs show CI (`✓` `✗` `●`) and review state; merged (`◆ merged`) and closed (`✕ closed`) ones are dimmed. |
| Docs | Claude artifacts (`◆`), wiki pages (`≡`), Google docs (`▤`) and other links (`↗`) published for the work. Lasagna records them automatically when Claude publishes them. |
| Attachments | Screenshots you pasted. |
| Related | The work this one was spun off from, and works spun off from it. |

**Changing a work.** `e` edits the summary, `a` attaches more screenshots, and `l` adds a link: a GitHub PR link goes under PRs, a Jira link under Tickets, anything else under Docs. In the work pane, `d` removes a doc or unlinks a PR after a y/n.

**Completing a work.** `x` shows what will happen, then on Enter:

- stops the work's Claude
- removes each repo's worktree, and the local branch when it's pushed or merged (the remote branch and the PR stay)
- removes the work's folder and screenshots, and takes it off the rail

If a worktree has uncommitted changes, or commits that exist nowhere else, it lists them and doesn't complete. Push them first, or press `D` to discard them on purpose. A completed work keeps a record of its summary, tickets, PRs and docs: `h` on the rail, or `lasagna history`, shows them.

## What the agent knows and can do

Each work's Claude starts in its own folder, with:

- **Your whole work dir to read,** including the work dir's own `CLAUDE.md`. Each repo's own `CLAUDE.md` loads when Claude works in it.
- **Edits kept out of your main checkouts.** The first time Claude edits a file in a repo, Lasagna makes this work's worktree and branch for that repo and points Claude at it. Git commands that change a main checkout (`commit`, `push`, `checkout -b`, ...) are refused the same way. Shell commands that write files outside git can't be caught, so Claude is also told to work in its worktrees.
- **Lasagna's tools:**

  | Tool | Does |
  | --- | --- |
  | `work_get` | Reads the work: summary, tickets, repos, PRs, docs, screenshots. |
  | `work_set_summary` | Rewrites the summary as the work becomes clearer. |
  | `ticket_link`, `ticket_create` | Links a ticket (and reports its title and status), or asks to create one in a Jira space. |
  | `pr_create`, `pr_link` | Pushes a work branch and opens a PR, or links an existing PR. |
  | `link_add` | Adds a doc the automatic capture didn't catch. |
  | `attachments_list` | Lists your screenshots. |
  | `work_create` | Spins off a separate piece of work, queued, with a handoff note. |

**You approve tickets and PRs.** When Claude wants to create a ticket or open a PR, the work pane shows what will happen under **Needs your OK** and the card turns blue. `y` goes ahead and `n` declines. This check is Lasagna's own, so it works whatever permission mode Claude runs in, auto mode included. A plain `gh pr create` from Claude is refused with a pointer to `pr_create`, and so is a ticket made with Claude's Atlassian tools unless you approved it (through `ticket_create`, or as the new work's own ticket).

**Spinning off work.** Tell Claude "make a new lasagna work for X". It creates a queued work with a summary and a handoff note: what it knows, files and links. The new card appears on the rail. Select it and press Enter to start it, and its Claude starts from the handoff.

## Keys and mouse

| Where | Key | Does |
| --- | --- | --- |
| Rail | `j` `k` / arrows | Move between works. |
| Rail | Enter | Show the work (starts it if it's queued, resumes its Claude if it ended). |
| Rail | `n` | New work. |
| Rail | `e` / `a` / `l` | Edit the summary / attach a screenshot / add a link. |
| Rail | `x` | Complete the work. |
| Rail | `h` | Completed works. |
| Rail | `w` | Use on web: the web UI's link, start or stop it on the tailnet, open it in Chrome, copy it. |
| Rail | `f` | Fit the window to this terminal, e.g. after the web UI sized it to a browser (the dotted filler round a too-small window goes). |
| Rail | `U` | Update, when a new version is available. |
| Rail | `q` | Leave the UI. Works and their agents keep running; `lasagna` brings you back. |
| Work pane | `j` `k` / arrows | Move between items. |
| Work pane | `o` / Enter | Open the ticket, PR, doc or screenshot, or show the related work. |
| Work pane | `y` / `n` | Approve / decline a ticket or PR. |
| Work pane | `d` | Remove a doc, or unlink a PR. |
| Work pane | `e` `a` `l` `x` | As on the rail. |

**Mouse.** Click a card to show that work. In the work pane, click an item to select it and click it again to open it. The wheel moves through cards and items, and in the agent pane scrolls back through Claude's output. Hold Option while dragging to select text. To leave the mouse to your terminal instead, put `mouse: false` in `~/.lasagna/config.yaml`.

**Leaving and stopping.** Your tmux prefix then `d` (`Ctrl-b d` by default) leaves from any pane, the same as `q`, and everything keeps running.

`lasagna stop` ends everything instead: it lists the agents it will end (how many are working and how many wait on you), any requests for your OK it will decline, the daemon and the tmux server, then asks y/N (`--yes` skips that). Works, worktrees, branches and records are kept.

**Resuming.** A work whose Claude has ended, after `lasagna stop`, a restart or Claude exiting, shows `✕ ended · enter resumes`. Enter or a click starts its Claude again in the work's folder with the same settings. It carries on the last conversation (`claude --continue`) when Claude kept one for that folder, and otherwise starts afresh from the summary.

## How it works

- **One daemon per machine** owns the works. Each work is a folder with git worktrees in it and a tmux session running its Claude. State is in a SQLite file in `~/.lasagna`.
- **One tmux layer.** Each work's session has three real panes: the rail, the agent and the work pane. Switching works switches the tmux client, so nothing is nested and nothing is redrawn more than it has to be. Dialogs are tmux popups.
- **An API** (HTTP, plus a WebSocket for live events and for streaming a work's terminal) is what the UI and the CLI use, and what remote UIs and other agents will use.
- **Claude Code hooks** report each agent's status to the daemon, and **`lasagna mcp`** serves the tools above. Both are passed per agent with `--settings` and `--mcp-config`.

Next: a Mac app on the same API, and updating joined machines from the main.

For scripts and other agents, `lasagna work new|list|show|summary|link-ticket|attach|complete` drive the same API (`lasagna --help`).

## History

The first version of Lasagna was a fork of [Pappardelle](https://github.com/chardigio/pappardelle) by Charlie DiGiovanna. That code is kept on the `archive/pappardelle-fork` branch and the `pappardelle-fork-final` tag. This rewrite shares no code with it.
