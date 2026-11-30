# Install and onboarding

The aim is one binary and two commands, with nothing installed into Claude Code.

## Install

Run it from the folder that holds your repos:

```sh
cd ~/code/my-work-dir
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
```

`install.sh` downloads the binary for your OS and CPU from the latest GitHub release into `~/.local/bin/lasagna`, and tells you how to add that folder to your `PATH` if it isn't there. When you're at a terminal, it then asks "Run lasagna setup now in <folder>?" and runs [setup](#onboarding) for you (it reads your answers from the terminal even under `curl | sh`). Say no, or run it from a script, and it prints the next step instead. That's the whole install:

- no plugin, marketplace or skills
- no edits to `~/.claude/settings.json`
- no services

`LASAGNA_VERSION=v0.1.0` pins a release, and `LASAGNA_BIN_DIR` picks another folder.

Developers can build from source instead:

```sh
go install github.com/vaibhavkaul/lasagna/cmd/lasagna@latest
```

**Releases.** Pushing a tag like `v0.1.0` runs `.github/workflows/release.yml`. It builds static binaries for darwin-arm64, darwin-amd64, linux-arm64 and linux-amd64 with `CGO_ENABLED=0`, and attaches them and a checksum file to a GitHub release. The same binary runs on a laptop or a remote Linux box.

## Onboarding

```sh
cd ~/code/my-work-dir     # the folder that holds your repos
lasagna setup
lasagna
```

`lasagna setup [workdir]` does four things:

1. **Finds your repos.** It looks two levels down (`--depth` changes that) for main checkouts. It skips worktrees, bare repos, hidden folders, `node_modules` and checkouts inside other checkouts.
2. **Checks the machine.**
   - tmux is 3.4 or newer, and git is installed.
   - Claude Code is installed and logged in (`claude auth status`, which makes no API call).
   - `gh` is logged in.
   - For each repo: its mise config is trusted, and if it uses git-crypt, its main checkout is unlocked.
3. **Offers fixes.** In a terminal it offers to run the ones it can (`claude auth login`, `gh auth login`, `mise trust`) and checks again. The rest are printed with the exact command, for example `git-crypt unlock <key file>`.
4. **Writes the config.** The work dir and its repos go in `~/.lasagna/config.yaml`. Builds before the rename kept their state in `~/.lasagna-spike`; the first start of a newer build moves it to `~/.lasagna` (stop the old daemon first).

A bare `lasagna` on a machine with no config runs setup first, in the current folder. Then it opens the UI. `n` opens a popup for a summary and an optional Jira space: keys in the summary are linked, and with none a ticket is created in the space. The daemon makes the work's folder, pre-trusts it for Claude, starts the lead agent there and switches you to it. You don't run any other commands.

When a work is finished, `x` completes it. A popup says exactly what goes: the agent stops, each repo's worktree and local branch are removed (the remote branch and PRs stay), and the work's folder goes. A work whose worktrees hold uncommitted changes, or commits no remote has, isn't completed: the popup lists them, and `D` discards them only if you mean to. A completed work leaves the rail but keeps a record of its summary, tickets, PRs and docs: `h` on the rail, or `lasagna history`, lists them. A work whose PRs are all merged or closed says "ready to complete" on its card.

**What the agent gets, without a plugin.** The daemon starts each lead agent with three flags, for that one process, so your own settings and other Claude sessions are untouched:

- `--add-dir <work dir>`: it can read every repo, and the work dir's own `CLAUDE.md` is loaded.
- `--mcp-config <state>/mcp/<work>.json`: Lasagna's tools (`work_get`, `work_set_summary`, `ticket_link`, `ticket_create`, `pr_create`, `attachments_list`, `link_add`), served by `lasagna mcp` for that work.
- `--settings <state>/claude-settings.json`: hooks that report the agent's status (`lasagna hook <event>`), a guard (`lasagna hook guard`), and a PostToolUse hook that reports each finished tool call so the docs it publishes are recorded; and permissions that allow every Lasagna tool, so Claude doesn't ask about them.

**You approve tickets and PRs in Lasagna.** `ticket_create` and `pr_create` wait while the work pane shows what will happen under "Needs your OK" and the rail marks the work `?`; `y` approves, `n` declines, and no answer in ten minutes counts as no. This is Lasagna's own check, so it holds in every Claude permission mode, auto included. `gh pr create` typed by the agent is refused with a pointer to `pr_create`. Pending approvals live in the daemon's memory: restarting the daemon drops them, and the waiting tool call fails.

**Edits stay out of your main checkouts.** When the agent edits a file in a repo's main checkout, the guard makes this work's worktree of that repo (on the work's branch, inside the work's folder) and refuses the edit with the path to use instead, so the agent edits there through its normal permissions. It does the same for git commands that change a checkout (`commit`, `push`, `checkout -b`, ...) run in a main checkout. Other shell commands that write files can't be caught this way, so the work's `CLAUDE.md` also tells the agent to work in its worktrees.

**Docs show up on their own.** When the agent publishes a Claude artifact, creates or updates a Confluence page (through an Atlassian tool or a `curl` POST or PUT to the Confluence API), or creates a Google doc, sheet or slides, the daemon finds the address in that tool call and adds it to the work's Docs, with its title. A page the agent only read is not added, and publishing the same page again renames it rather than adding it twice. Anything else can be added by the agent with `link_add`, or by you with `l`. In the work pane, `o` opens a doc and `d` removes it after a y/n.

**PRs and tickets the agent touches join the work too.** When the agent pushes a branch that has an open PR, or merges, edits, comments on, reviews, readies, closes, reopens, checks out or updates a PR with `gh` or the GitHub tools, that PR is linked under PRs. When it edits, transitions, comments on or assigns a ticket with `acli` or the Jira tools, the ticket is linked. Reads are not linked automatically; the agent is told to link a ticket it works from and a doc it reads or writes for the work with `ticket_link` and `link_add`, without being asked, and to skip what is already linked or belongs to other work.

**For scripts and other agents.** `lasagna work new|list|show|summary|link-ticket|attach|end` drive the same API from the command line. You don't need them in the UI.

## Uninstall

```sh
lasagna uninstall
```

It lists what it will remove, asks, then:

- stops the daemon and ends every session on Lasagna's tmux socket
- removes the folders Lasagna pre-trusted from `~/.claude.json`, and only those (everything under `~/.lasagna`)
- removes each work's worktrees with `git worktree remove`, and their branches when git calls them merged (`git branch -d`); a branch that isn't merged is kept and named
- deletes `~/.lasagna`, and the binary when it is install.sh's `~/.local/bin/lasagna`

It refuses while a work holds uncommitted changes or commits that are on no remote and no other branch, and names them. `--keep-works` leaves the works' folders, worktrees and branches and removes everything else; `--force` removes them anyway; `--yes` skips the question (needed without a terminal). Your main checkouts, your Claude settings and your conversations are never touched.

## Later

These are deliberately not in this stage:

- **Per-repo defaults learned with Claude:** setup commands, PR rules, which Jira project. That was the old `setup`'s job.
- **The ticket-prefix → repo map**, to suggest repos for a work.
- **Remote nodes:** pairing a UI with a daemon on another machine (a token, over Tailscale).
- **Homebrew:** a tap, once releases settle.
