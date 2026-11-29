# Lasagna

Run many coding agents across many repos and many machines, from one place.

Status: early. One machine works end to end; several machines and the Mac app are next.

## What it will be

- **A piece of work is the unit.** A work has a one-line summary you can edit, any number of tickets and repos, and one lead agent running in its folder. Each repo it touches is a git worktree in that folder, with its own branch and its own PR.
- **A daemon on every machine.** Each `lasagna` daemon owns its works: their folders, the agent in each, and that agent's status. Your laptop is one node; remote boxes are more nodes.
- **One UI over all of them.** The terminal UI first, a Mac app later. A UI connects to any number of daemons, shows their works in one list, and can send work to whichever machine should run it.
- **One tmux layer.** Agents run in plain tmux sessions on their node. A local UI attaches to them directly, and a remote UI gets the session as a stream. Nothing is nested.
- **Three panes per work.** The rail lists your works, the middle pane is the lead agent, and the right pane shows the work's summary, tickets (with Jira status), repos and branches, and PRs (with CI and review state).
- **Other agents can drive it** through the same API the UIs use.

## Using it

```sh
lasagna work new "B2B-3720 speed up the login"     # links B2B-3720
lasagna work new "Rotate the keys" --jira PLAT      # creates a ticket in PLAT
lasagna work add-repo tts-business                  # the agent does this itself
lasagna work show
```

In the UI, `n` starts a work (a summary, and an optional Jira space), `e` edits the summary, Enter switches works, and in the right pane `o` opens a ticket or PR.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
cd ~/code/my-work-dir && lasagna setup && lasagna
```

See [docs/install-and-onboarding.md](docs/install-and-onboarding.md). There's no release yet, so for now build it: `go build -o bin/lasagna ./cmd/lasagna`.

## History

The first version of Lasagna was a fork of [Pappardelle](https://github.com/chardigio/pappardelle) by Charlie DiGiovanna. That code is kept on the `archive/pappardelle-fork` branch and the `pappardelle-fork-final` tag. This rewrite shares no code with it.
