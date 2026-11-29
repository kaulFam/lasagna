# Install and onboarding

The aim is one binary and two commands, with nothing installed into Claude Code.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/vaibhavkaul/lasagna/main/install.sh | sh
```

`install.sh` downloads the binary for your OS and CPU from the latest GitHub release into `~/.local/bin/lasagna` and tells you if that folder isn't on your `PATH`. That's the whole install:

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
4. **Writes the config.** The work dir and its repos go in `~/.lasagna/config.yaml` (`~/.lasagna-spike` while this is a spike).

A bare `lasagna` on a machine with no config runs setup first, in the current folder. Then it opens the UI. `n` opens a popup to pick a repo (←/→) and type a key. The daemon makes the worktree, starts Claude in it, and switches you there.

**Status without a plugin.** The daemon starts Claude with `--settings <state>/claude-settings.json`. That file adds hooks that run `lasagna hook <event>`. They are loaded on top of your own settings for that one process, so other Claude sessions are untouched.

## Later

These are deliberately not in this stage:

- **Per-repo defaults learned with Claude:** setup commands, PR rules, which Jira project. That was the old `setup`'s job.
- **Jira:** creating and reading issues, and the ticket-prefix → repo map.
- **Ticket spaces:** one lead agent across several repos.
- **Remote nodes:** pairing a UI with a daemon on another machine (a token, over Tailscale).
- **Homebrew:** a tap, once releases settle.
- **Claude's folder trust:** each new worktree is a new folder, and Claude asks whether to trust it. See `docs/spike-results.md`.
