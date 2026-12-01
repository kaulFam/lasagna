# Chat and dialog fixtures

- `*.jsonl` are slices of real Claude Code transcripts, trimmed and anonymised: each line keeps its type, flags, uuids, parent links, timestamps, message and tool ids and tool names, and every piece of content (prompts, replies, commands, paths, tool output, images) is replaced with neutral text. Lines of kinds the parser skips are cut down to their type. `*.golden.json` is what each reads as; `go test ./internal/chat -update` rewrites them.
- `edits/session.jsonl` is a made-up session (no real data) in today's transcript format: file edits with the patch Claude Code keeps of them, a failed edit, a model switch, and an Agent call whose subagent's own transcript and meta file sit in `edits/session/subagents/`, where Claude Code keeps them.
- `screens/*.txt` are captures (`tmux capture-pane -p -e`) of real Claude Code dialogs, from Pappardelle's agent-screen fixtures, with local paths replaced. `screens/*.prompt.json` is what `GET /works/{id}/prompt` gives for each.

The Mac app's tests (`macapp/Tests`) decode the golden files in place, so the app and the daemon agree on the format.
