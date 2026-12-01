package commands

import "github.com/vaibhavkaul/lasagna/internal/api"

// builtins are Claude Code's own slash commands. Interactive ones open a
// screen of their own in Claude's terminal (a picker, a dialog, or output
// that isn't part of the conversation), so the Mac app shows the terminal
// after sending them. Claude Code adds and renames commands now and then:
// this list is the one place to keep up to date.
var builtins = []struct {
	name, desc  string
	interactive bool
}{
	{"add-dir", "Add a working directory", false},
	{"agents", "Manage subagents", true},
	{"bug", "Report a bug to Anthropic", true},
	{"clear", "Clear the conversation and start fresh", false},
	{"compact", "Summarise the conversation to free up context", false},
	{"config", "Open settings", true},
	{"context", "Show what's using the context window", true},
	{"cost", "Show this session's cost and duration", true},
	{"doctor", "Check Claude Code's installation", true},
	{"exit", "Exit Claude Code", false},
	{"export", "Export the conversation", true},
	{"help", "Show help and commands", true},
	{"hooks", "Manage hooks", true},
	{"ide", "Connect to an IDE", true},
	{"init", "Write a CLAUDE.md for this project", false},
	{"install-github-app", "Set up the Claude GitHub app for a repo", true},
	{"login", "Sign in to your Anthropic account", true},
	{"logout", "Sign out", true},
	{"mcp", "Manage MCP servers", true},
	{"memory", "Edit Claude's memory files", true},
	{"model", "Choose the model", true},
	{"output-style", "Choose an output style", true},
	{"permissions", "View and edit permission rules", true},
	{"plugin", "Manage plugins", true},
	{"pr-comments", "Get a pull request's comments", false},
	{"release-notes", "Show the release notes", true},
	{"resume", "Resume an earlier conversation", true},
	{"review", "Review a pull request", false},
	{"rewind", "Rewind the conversation or code", true},
	{"security-review", "Review the branch's changes for security issues", false},
	{"status", "Show version, model and account", true},
	{"statusline", "Set up the status line", false},
	{"terminal-setup", "Set up Shift+Enter for newlines", true},
	{"theme", "Change the colour theme", true},
	{"todos", "Show the to-do list", true},
	{"upgrade", "Upgrade your plan", true},
	{"usage", "Show plan usage and limits", true},
	{"vim", "Toggle vim editing mode", false},
}

// Builtins lists Claude Code's own commands.
func Builtins() []api.Command {
	out := make([]api.Command, len(builtins))
	for i, b := range builtins {
		out[i] = api.Command{Name: b.name, Description: b.desc, Source: SourceBuiltin, Interactive: b.interactive}
	}
	return out
}
