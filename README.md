# Lasagna

**Run a stack of Claude Code agents without losing track of any of them.**

You've got five things on the go: a bug, two PRs waiting on review, a ticket nobody's started and a question for the platform team. Lasagna gives each one its own Claude, its own git worktrees and its own branch, then keeps the tickets, PRs, docs and screenshots for each in one place. One glance tells you which agent is working, which one is done, and which one is sitting there waiting for you to say yes.

It runs in your terminal (tmux), in a browser, on your phone, and as a Mac app. Run out of room? Add your other Macs (a Mac mini, a Studio, an old laptop) as Lasagna machines and send work to whichever has room, all from the one window.

![Lasagna for Mac](docs/images/mac-app-dark.png)

## Get started

You'll need macOS or Linux, [Claude Code](https://claude.com/product/claude-code) (logged in), `git`, `tmux` 3.4 or newer and the GitHub CLI `gh` (logged in). Setup checks all of these and tells you how to fix whatever's missing.

**1. Go to your work dir.** That's the folder that holds your repos, side by side:

```sh
cd ~/code/my-work-dir      # e.g. it contains api/, web/, billing-service/
```

**2. Install.** One binary goes to `~/.local/bin/lasagna` (and on a Mac, the app goes to `~/Applications`):

```sh
curl -fsSL https://raw.githubusercontent.com/kaulFam/lasagna/main/install.sh | sh
```

**3. Set up.** The installer offers to run this for you. Run it yourself any time to re-check:

```sh
lasagna setup
```

Setup finds the repos in the folder, checks Claude, `gh`, tmux and git, makes sure each repo's mise config is trusted and any git-crypt repo is unlocked, works out how to reach Jira, and offers to fix what it can. It writes `~/.lasagna/config.yaml` and doesn't touch your Claude settings.

**4. Launch.** Pick either, or use both at once; they show the same works.

On a Mac, open **Lasagna** from your Applications folder (`~/Applications`) or Spotlight, or from the terminal:

```sh
lasagna app
```

Prefer the terminal? Start the TUI:

```sh
lasagna
```

**5. Start your first work.** Press `n` (⌘N in the app), say what the work is, press Enter. A Claude starts on it straight away.

**6. Add more machines (optional).** Got another Mac? Install Lasagna on it too, then join it to this one in two commands. Its agents show up next to yours, and new work can run on whichever machine has room. See [More than one Mac](#more-than-one-mac).

## What it does

**Each piece of work gets its own agent.** A *work* is a summary you can edit, a folder with one Claude in it, and any number of tickets, repos, PRs and docs. Agents never step on each other: the first time Claude edits a repo, Lasagna gives that work its own worktree and branch, and refuses edits and git commands aimed at your main checkouts.

**Tickets come along for the ride.** Put a key in the summary (`WEB-142 speed up login`) and the ticket is linked. Name a Jira space instead and a ticket is made for you. Lasagna uses whatever you have: `acli` if it's logged in, otherwise the Atlassian connector in Claude.

**Everything the agent touches gets linked.** PRs it opens, pushes to or reviews, tickets it edits, Claude artifacts, wiki pages and Google Docs it publishes: they all appear in the work's details on their own. No copying links around.

**Screenshots go straight in.** Paste one when you start a work (Ctrl+V in the TUI, ⌘V or drag and drop in the app) and Claude looks at it first.

**You stay in charge of what leaves the building.** Creating a ticket or opening a PR waits for your yes, whatever permission mode Claude runs in (auto mode too). A sneaky `gh pr create` gets bounced to the approved path.

**Agents can hand work off.** Tell Claude "make a new lasagna work for the flaky test" and it spins off a queued work with a handoff note. Press Enter on it when you're ready.

**Finishing is tidy.** Complete a work and its agent stops, its worktrees and local branches go, and a record of its summary, tickets, PRs and docs stays in History. If a branch holds work that isn't pushed anywhere, Lasagna says so and doesn't complete it.

**More machines, more agents.** Add your other Macs as Lasagna machines and drive all their agents from one place. The Machines view (⇧⌘M) shows each one's CPU, memory and disk, and roughly how many more agents it has room for, so you know where to send the next piece of work. If a machine drops off, its agents keep running there and catch up when it's back.

**Nothing gets lost when you walk away.** Quit the UI and the agents keep going. Reboot, run `lasagna`, press Enter on a work and its Claude picks up the same conversation.

## The terminal UI

```
┌ rail ──────────────┬ agent ─────────────────────────┬ work ──────────────────────┐
│ ┏━━━━━━━━━━━━━━━━┓ │ Claude Code, working on the    │ Work w-c136                │
│ ┃▸ Speed up login┃ │ selected piece of work         │ Speed up login             │
│ ┃● done          ┃ │                                │ ● done                     │
│ ┗━━━━━━━━━━━━━━━━┛ │                                │ Tickets                    │
│ ╭────────────────╮ │                                │   WEB-142 In Progress      │
│ │Fix the alert   │ │                                │ Repos                      │
│ │? asks permissi…│ │                                │   web                      │
│ ╰────────────────╯ │                                │ PRs  1 open                │
│                    │                                │   web                      │
│                    │                                │     ✓ #4702 · approved · … │
└────────────────────┴────────────────────────────────┴────────────────────────────┘
```

The rail on the left has a card per work. The agent sits in the middle, and the work pane on the right shows the work's tickets, repos, PRs (grouped by repo, most urgent first), docs, screenshots and related works. Each card's colour and last line tell you what that agent is up to:

| Card | Means |
| --- | --- |
| `✻ working` | Claude is on it. |
| `● done` | Claude finished its turn. |
| `? asked you something` | It finished with a question or some choices for you. |
| `? asked a question` | It's waiting on its question tool's choices. |
| `? approval: Bash` | It's waiting at a permission prompt. |
| `? approval: create ticket in AP` | Lasagna wants your y/n before a ticket or PR is made. |
| `▷ queued` | A spun-off work, waiting for you to start it. |
| `✓ ready to complete` | All its PRs are merged or closed. |
| `✕ ended` | Its Claude has exited. Enter brings it back. |

### Keys

| Where | Key | Does |
| --- | --- | --- |
| Rail | `j` `k` | Move between works |
| Rail | Enter | Show the work (starts a queued one, resumes an ended one) |
| Rail | `n` | New work |
| Rail | `e` `a` `l` | Edit the summary, attach a screenshot, add a link |
| Rail | `p` | Pin the work to the top, or unpin it |
| Rail | `x` | Complete the work |
| Rail | `h` | History of completed works |
| Rail | `w` | Use on web: the link, on/off for your tailnet, open, copy |
| Rail | `f` | Fit the window to this terminal |
| Rail | `U` | Update, when a new version is out |
| Rail | `q` | Leave. Everything keeps running; `lasagna` brings you back |
| Work pane | `o` / Enter | Open the ticket, PR, doc or screenshot |
| Work pane | `y` `n` | Approve or decline a ticket or PR |
| Work pane | `d` | Remove a doc or unlink a PR |

The mouse works too: click a card, click an item, scroll the agent's output. Hold Option to select text. Prefer your terminal's own mouse handling? Put `mouse: false` in `~/.lasagna/config.yaml`.

## The Mac app

![Lasagna for Mac, light mode](docs/images/mac-app-light.png)

The same works, with the agent shown as a chat. Lasagna reads Claude's transcript and lays it out as messages, collapsed tool calls ("Worked for 23s") and proper tables. The agents are still the same Claude Code sessions, so the TUI carries on working beside it.

- Type in the composer to talk to the agent. Return sends, Shift-Return adds a line, a pasted or dropped screenshot is attached, and Esc interrupts.
- Type `/` for Claude's commands, with autocomplete: Claude Code's own, your custom commands and skills, the project's, and your plugins'. Arrow keys pick one, Tab or Enter fills it in. Commands with a screen of their own (`/model`, `/mcp`, `/resume`...) switch you to the terminal after sending.
- Permission prompts and questions show up as cards. Press **Allow once**, **Always allow** or **Decline**, or pick an answer. The app checks the prompt is still on the agent's screen before it answers, so an old card can never type into the chat.
- The chat follows the agent as it goes: a long command shows as "Running Bash: … · 6m 32s" with a ticking timer, "Working · 9m 28s" sits at the foot while it works, and a subagent's own calls show nested under the call that started it.
- Chips under the composer show the model and Claude's permission mode. Pick another model (it sends `/model`), or another mode (it presses Shift+Tab until Claude shows it).
- A turn that edited files ends with a card, "3 changed files +71 −2". **Open diff** shows the work's branch against main, per repo and per file.
- **Commit & PR** in the header commits, pushes and opens a PR, after your OK on the same approval card the agent's `pr_create` shows.
- Right-click a work to pin it to the top (the rail shows pins too), edit its summary, add a link, open its folder or terminal, or complete it.
- ⌘T flips to the agent's real terminal for anything the chat can't show.
- Notifications tell you when a work needs you, with Allow and Decline right in the notification. The menu bar and Dock badge count what's waiting, and ⌥⌘L brings Lasagna forward from anywhere.
- Machines (⇧⌘M, or the machine count at the foot of the sidebar) shows this Mac and every joined one: CPU, memory, disk, battery, works, and roughly how many more agents each has room for. New work shows that room under each Run on choice.
- ⌘N new work, ⌘E edit, ⌘L link, ⌘⌫ complete, ⌘K search, ⌘1 to ⌘9 jump between works, ⌘, settings.

The app is ad-hoc signed. Installed by `install.sh` it opens straight away; downloaded in a browser, macOS wants you to click **Open Anyway** once in System Settings > Privacy & Security.

## On the web and your phone

The daemon serves the UI to a browser too. Press `w` on the rail (or run `lasagna web on`) to serve it on your [Tailscale](https://tailscale.com) address, then open the link on any of your devices. It looks and works like the Mac app: works on the left (right-click one to pin, edit, link or complete it), the agent as a chat in the middle with its approval and question cards, the model and mode chips and the `/` menu, and the work's details on the right, with the diff and Commit & PR sheets. On a tablet the works are a drawer. On a phone you get the works list, then a work's chat with a back button, and its details as a sheet. The terminal is one tap away, with the keys a phone keyboard lacks (Esc, Ctrl-C, arrows, Shift-Tab, 1/2/3, y/n). It follows your system's light or dark mode.

The link carries your daemon's token, so opening it signs you in. Treat it like a key and keep it to your own devices. Without Tailscale, the web UI still works on the machine itself at `http://127.0.0.1:7433`.

## More than one Mac

Got a Mac mini under the desk? Let it run some of the work. Set it up while you're sitting at it, then join it to your main Mac:

```sh
# on the mini: install and set up, so its own Claude, gh and repos work
curl -fsSL https://raw.githubusercontent.com/kaulFam/lasagna/main/install.sh | sh
lasagna setup

# on your main Mac: get a one-time join command (valid for 10 minutes)
lasagna node invite

# back on the mini: paste the command it printed
lasagna join mac.tail1234.ts.net:7433 3f9a1c2b7d04
```

The mini dials out to the main and keeps that connection up; the main never needs the mini's address. From then on the mini's works show up on your main Mac with an `on mini` tag, live. Press `n` and pick **run on: mini** to start a work there, then drive it from the main as if it were local: the chat, the terminal, approvals and completing all work across. If the mini drops off, its works go grey and pick up again when it's back. Nothing on the main ever stops an agent on the mini.

The mini's agents use the mini's own Claude and GitHub logins. When one expires, type `/login` in that work's agent pane from the main, or run `claude auth login` on the mini. `lasagna node ls` and the rail warn you when it happens.

`lasagna node ls` lists your machines, `lasagna node remove <name>` cuts one off, and `lasagna join --leave` on the mini disconnects it.

## What the agent knows

Each work's Claude starts in its own folder and can read your whole work dir, including its `CLAUDE.md`. It's told about Lasagna and has a few tools for it:

| Tool | Does |
| --- | --- |
| `work_get` | Reads the work: summary, tickets, repos, PRs, docs, screenshots |
| `work_set_summary` | Rewrites the summary as the work becomes clearer |
| `ticket_link`, `ticket_create` | Links a ticket, or asks you to OK a new one |
| `pr_create`, `pr_link` | Opens a PR (after your OK), or links an existing one |
| `link_add` | Adds a doc the automatic linking missed |
| `attachments_list` | Lists your screenshots |
| `work_create` | Spins off a new work with a handoff note |

Scripts and other agents can drive the same thing from the command line: `lasagna work new|list|show|summary|link-ticket|attach|complete` (see `lasagna --help`).

## Keeping it fresh

| To | Run |
| --- | --- |
| Update | `lasagna update`, or `U` on the rail when it says there's a new version. Agents keep running. The Mac app's new version is put in place for its next start, so quit it (⌘Q, as closing the window leaves it in the menu bar) and open it again. |
| Stop everything | `lasagna stop`. It lists what it will end and asks first. Your works are kept; Enter on one resumes it. |
| Remove everything | `lasagna uninstall`. It lists what goes, and won't run while a work holds changes that exist nowhere else. |

Running more than one Mac? Update each of them.

## How it works

One daemon per machine owns the works. Each work is a folder with git worktrees in it and a tmux session running its Claude; the state lives in SQLite under `~/.lasagna`. The TUI is three real tmux panes per work (rail, agent, work pane), so switching works just switches the tmux client: nothing nested, nothing redrawn for no reason.

The TUI, the web UI, the Mac app and the CLI all talk to the daemon over one API (HTTP, plus WebSockets for live events and terminal streams). Claude Code hooks report each agent's status, and `lasagna mcp` serves its tools. Both are handed to each agent when it starts, so your own `~/.claude/settings.json` is never edited.

More detail: [docs/install-and-onboarding.md](docs/install-and-onboarding.md) and [docs/mac-app.md](docs/mac-app.md).
