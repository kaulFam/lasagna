# Lasagna

Run many coding agents across many repos and many machines, from one place.

Status: starting over. Nothing here works yet.

## What it will be

- **A daemon on every machine.** Each `lasagna` daemon owns its spaces: git worktrees, the agent running in each, and that agent's status. Your laptop is one node; remote boxes are more nodes.
- **One UI over all of them.** The terminal UI first, a Mac app later. A UI connects to any number of daemons, shows their spaces in one list, and can send work to whichever machine should run it.
- **One tmux layer.** Agents run in plain tmux sessions on their node. A local UI attaches to them directly, and a remote UI gets the session as a stream. Nothing is nested.
- **Work dirs, not one repo.** A work dir holds many repos. A ticket opens in the right repo, and a ticket that spans repos gets one lead agent over all of them.
- **Other agents can drive it** through the same API the UIs use.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
cd ~/code/my-work-dir && lasagna setup && lasagna
```

See [docs/install-and-onboarding.md](docs/install-and-onboarding.md). There's no release yet, so for now build it: `go build -o bin/lasagna ./cmd/lasagna`.

## History

The first version of Lasagna was a fork of [Pappardelle](https://github.com/chardigio/pappardelle) by Charlie DiGiovanna. That code is kept on the `archive/pappardelle-fork` branch and the `pappardelle-fork-final` tag. This rewrite shares no code with it.
