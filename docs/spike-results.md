# Spike: one tmux layer, and a terminal over a WebSocket

Written 2026-11-29. The spike lives in `cmd/lasagna` and `internal/`.

## What was built

- **`lasagna daemon`** owns a machine's spaces. A space is a tmux session on the socket `lasagna-spike`. The HTTP API needs a bearer token, which is created in `~/.lasagna-spike/token` on first run:
  - `GET /spaces`, `POST /spaces`, `DELETE /spaces/{name}`
  - `GET /events`: a WebSocket that sends a snapshot, then `created` / `removed` events
  - `GET /spaces/{name}/attach`: a space's terminal over a WebSocket, sized with a `resize` message
  - `GET /view/{name}`: xterm.js on that stream
- **`lasagna ui`** starts the daemon if needed and attaches to the first space. Each space's window has two real panes: a 34-column rail (`lasagna rail`, a client of `/events`) and the agent.
  - Enter in the rail runs `tmux switch-client`. Nothing is nested, moved or resized.
  - `n` opens `lasagna dialog new` in a `tmux display-popup`.
- **`lasagna bench`** attaches a headless client in a 273×123 PTY and measures what the terminal receives for each action. It compares the single-layer design with two reproductions of the old one.

## Bench (273×123, 5 runs, medians)

Each cell is the bytes the terminal received, then the time from the action to the last byte. The agent pane is a full screen of coloured 200-column text in every design.

| Action       | single-layer   | nested         | nested + re-attach |
| ------------ | -------------- | -------------- | ------------------ |
| open dialog  | 42 KB / 74 ms  | 35 KB / 34 ms  | 35 KB / 29 ms      |
| close dialog | 21 KB / 4 ms   | 22 KB / 29 ms  | 57 KB / 97 ms      |
| switch space | 21 KB / 23 ms  | 16 KB / 23 ms  | 16 KB / 22 ms      |

- **nested:** the agent pane is a client of a second tmux server, and the dialog zooms the rail (`resize-pane -Z`).
- **nested + re-attach:** the same, but closing the dialog also starts the viewer client again, which is what the fork did when it reconciled its layout after a dialog.
- **Opening is slower in the single-layer design** because the popup is a new process, about 40 ms of Go start-up and first paint. Closing is 7–25 times faster, because tmux only removes the popup.

## What this says

- **tmux plumbing alone doesn't cost seconds at this window size.** No design passed 100 ms or 60 KB per action. Nesting by itself was not what made the fork's dialogs slow.
- **The cost was what the fork did around each dialog.** It rendered a full-window dialog in OpenTUI, then reconciled the pane layout and re-attached the space's viewers and companion splits when the dialog closed. The single-layer design has none of these: no viewers to re-attach, no layout to reconcile, and a dialog sized to its content.
- **The most likely big cost is not measured here: resizing the agent's pane.** A real Claude Code pane redraws its whole conversation when its size changes. The fork's log shows several relayouts per dialog. Keeping the agent pane's size fixed through every dialog and switch, as this design does, should be treated as a rule.
- **Streaming a terminal over a WebSocket works.** A test types `echo hello-from-stream` into a space through the stream and reads the echo back. The view page shows a live space in a browser.

## What felt good and bad

- **Good:** the whole daemon is about 400 lines of stdlib Go plus `creack/pty` and `coder/websocket`. Switching spaces is a single tmux command. Popups keep every pane where it is.
- **Bad: Bubble Tea waits about 500 ms after Escape** to tell it apart from the start of a key sequence. Closing with Escape measured 506 ms in both designs, so the bench closes with Ctrl+C. The real UI needs Bubble Tea's escape timeout lowered (or v2), or its own key reader.
- **Bad:** each space runs its own rail process. That's fine for ten spaces. For many, the rail should be one process per client, or the rail pane should follow the client with `join-pane`.

## Risks found

- **tmux runs pane commands through the user's shell.** In zsh a word starting with `=` is expanded as a command path, so `attach -t =name` failed until it was quoted. Pass argv where possible and quote everything else.
- **One window, several clients.** A remote viewer attaching to a space resizes the window for everyone on it, because `window-size latest` is the default. Remote attach should use its own grouped session (`new-session -t <space>`), so local and remote clients can each keep their size.
- **PTY sizing:** the stream starts at 80×24 until the client's `resize` message arrives. Clients have to send it first.
- **Auth:** this is a single shared token, and nothing is encrypted. That's fine on localhost or Tailscale, not on a public interface.
- **tmux versions:** this was tested on tmux 3.8. Popups need 3.2 or newer.

## Proposed design (one page)

**A node** is one machine running `lasagna daemon`. It owns its spaces: worktrees, the agent in each one's tmux session, and their status. Its API:

| Area       | API                                                                          |
| ---------- | ---------------------------------------------------------------------------- |
| Health     | `GET /health`: version, tmux version, readiness (logins, tools, repos)        |
| Spaces     | `GET/POST /spaces`, `DELETE /spaces/{id}`, later `POST /spaces/{id}/repos`    |
| Events     | `GET /events` (WebSocket): snapshot, then created, removed, status, attention |
| Attach     | `GET /spaces/{id}/attach` (WebSocket, PTY bytes plus resize)                  |
| For agents | an MCP endpoint over the same operations                                      |

- **Clients:** a UI keeps a list of nodes (name, URL, token) and opens `/events` on each, so the rail is the merged list labelled by node. Creating a space means choosing a node.
  - Local spaces attach straight to tmux, for the fastest path.
  - Remote spaces attach through `/attach`, rendered by a terminal widget in the TUI (or xterm.js / SwiftTerm in the Mac app).
- **Auth:** each node has a token per client, created on the node and pasted into the UI. The daemon listens on localhost by default, and on a Tailscale address when told to. TLS comes later, if it ever leaves the tailnet.
- **Status:** Claude Code hooks call the node (a tiny `lasagna hook` command that posts to the daemon's socket). The daemon turns hook events into working, waiting, needs-input and done, and pushes them on `/events`. Nothing reads terminal output.
- **Staged plan:**
  1. Node daemon: spaces as worktree + tmux session, a SQLite store, `/events`, `/attach`, hook-driven status.
  2. Rail TUI as the first client: one process per client, popups, never resizing the agent pane.
  3. Work dir: config, `setup` with Claude, readiness, the prefix map, the repo picker.
  4. Ticket spaces across repos.
  5. Several nodes in one UI, and remote boxes over Tailscale.
  6. Mac app on the same API.

## Trying it by hand

```
cd ~/code/lasagna
mise exec -- go build -o bin/lasagna ./cmd/lasagna
./bin/lasagna ui                 # starts the daemon, opens space "main" in the current dir
# in the rail: n new space (popup), j/k move, Enter switch, x end, q detach
./bin/lasagna spaces             # list from another terminal
./bin/lasagna bench              # the table above
```

To view a space in a browser, use the address in `~/.lasagna-spike/addr` and the token in `~/.lasagna-spike/token`:

```
open "http://$(cat ~/.lasagna-spike/addr)/view/main?token=$(cat ~/.lasagna-spike/token)"
```

Clean up with `tmux -L lasagna-spike kill-server` and `pkill -f 'lasagna daemon'`.
