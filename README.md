# Lasagna

Run many coding agents across many repos and many machines, from one place.

Status: early. One machine works end to end; several machines and the Mac app are next.

## What it will be

- **A piece of work is the unit.** A work has a one-line summary you can edit, any number of tickets and repos, and one lead agent running in its folder. Each repo it touches is a git worktree in that folder, with its own branch and its own PR.
- **A daemon on every machine.** Each `lasagna` daemon owns its works: their folders, the agent in each, and that agent's status. Your laptop is one node; remote boxes are more nodes.
- **One UI over all of them.** The terminal UI first, a Mac app later. A UI connects to any number of daemons, shows their works in one list, and can send work to whichever machine should run it.
- **One tmux layer.** Agents run in plain tmux sessions on their node. A local UI attaches to them directly, and a remote UI gets the session as a stream. Nothing is nested.
- **Three panes per work.** The rail lists your works, the middle pane is the lead agent, and the right pane shows the work's summary, tickets (with Jira status), repos and branches, PRs (with CI and review state), docs (the artifacts and wiki pages it published) and screenshots.
- **Other agents can drive it** through the same API the UIs use.

## Using it

Run `lasagna` in your work dir. In the UI:

- `n` starts a piece of work: type what you want done (put a ticket key in it to link that ticket, or pick a Jira space to create one) and paste screenshots with Ctrl+V.
- `e` edits the summary, `a` adds screenshots, Enter switches works, and in the right pane `o` opens a ticket, PR or image.

The lead agent can read every repo in your work dir. It knows it is in a Lasagna work and has Lasagna's tools: it sees the work's tickets, repos, PRs and screenshots, keeps the summary current, links or creates tickets, and opens PRs with `gh`. Creating a ticket or opening a PR asks you first. Its edits never touch your main checkouts: the first edit to a repo makes this work's worktree and branch, which then show up in the right pane.

For scripts and other agents, `lasagna work ...` does the same from the command line (`lasagna --help`).

## Install

From the folder that holds your repos:

```sh
cd ~/code/my-work-dir
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh   # installs, then offers to run setup here
lasagna
```

See [docs/install-and-onboarding.md](docs/install-and-onboarding.md). There's no release yet, so for now build it: `go build -o bin/lasagna ./cmd/lasagna`.

## History

The first version of Lasagna was a fork of [Pappardelle](https://github.com/chardigio/pappardelle) by Charlie DiGiovanna. That code is kept on the `archive/pappardelle-fork` branch and the `pappardelle-fork-final` tag. This rewrite shares no code with it.
