import SwiftUI

/// How long since a moment, as the chat shows it ("6m 32s"), ticking once a
/// second.
struct Elapsed: View {
    let since: Date?

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            Text(Self.text(since, now: ctx.date))
                .monospacedDigit()
        }
    }

    static func text(_ since: Date?, now: Date = Date()) -> String {
        guard let since else { return "" }
        return ToolGroup.took(Int64(max(now.timeIntervalSince(since), 0) * 1000))
    }
}

/// The line at the foot of the chat while the agent works, as the
/// terminal's spinner: "Working · 9m 28s".
struct WorkingLine: View {
    let since: Date?

    var body: some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.mini).scaleEffect(0.8)
            HStack(spacing: 4) {
                Text("Working")
                if since != nil {
                    Text("·").foregroundStyle(Palette.faint)
                    Elapsed(since: since)
                }
            }
        }
        .font(.system(size: 13))
        .foregroundStyle(Palette.muted)
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
    }
}

/// A call still running: "Running Bash: gh pr checks 815 --watch · 6m 32s".
struct RunningCallRow: View {
    let call: ChatCall

    var body: some View {
        HStack(spacing: 6) {
            ProgressView().controlSize(.mini).scaleEffect(0.8)
            Text("Running \(call.tool)\(call.summary.isEmpty ? "" : ":")")
                .foregroundStyle(Palette.text2)
                .layoutPriority(1)
            Text(call.summary)
                .font(Theme.mono)
                .foregroundStyle(Palette.muted)
                .lineLimit(1)
                .truncationMode(.middle)
            if let at = call.date {
                Text("·").foregroundStyle(Palette.faint)
                Elapsed(since: at)
                    .foregroundStyle(Palette.muted)
                    .layoutPriority(1)
            }
        }
        .font(.system(size: 13))
    }
}

/// One tool call on a line: its mark, tool and main input.
struct CallRow: View {
    let call: ChatCall

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: call.isRunning ? "circle.dotted" : call.ok ? "checkmark" : "xmark")
                .font(.system(size: 10, weight: .bold))
                .foregroundStyle(call.isRunning ? Palette.muted : call.ok ? Palette.success : Palette.danger)
                .frame(width: 12)
            Text(call.tool)
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(Palette.text2)
            Text(call.summary)
                .font(Theme.mono)
                .lineLimit(1)
                .truncationMode(.middle)
                .foregroundStyle(Palette.muted)
                .textSelection(.enabled)
            if let a = call.added, let r = call.removed, a + r > 0 {
                LineCounts(added: a, removed: r)
            }
            if call.isRunning, let at = call.date {
                Elapsed(since: at).font(.system(size: 12)).foregroundStyle(Palette.faint)
            }
        }
    }
}

/// "+71 −2", green and red.
struct LineCounts: View {
    let added: Int
    let removed: Int

    var body: some View {
        HStack(spacing: 4) {
            Text("+\(added)").foregroundStyle(Palette.success)
            Text("−\(removed)").foregroundStyle(Palette.danger)
        }
        .font(.system(size: 12, weight: .medium).monospacedDigit())
    }
}

/// A subagent's run under the call that started it: its type and task,
/// how long it ran, and its own calls, indented on a hairline. A running
/// one is open and ticks.
struct SubagentGroup: View {
    let call: ChatCall
    let agent: ChatAgent
    @State private var open: Bool

    init(call: ChatCall, agent: ChatAgent, open: Bool? = nil) {
        self.call = call
        self.agent = agent
        _open = State(initialValue: open ?? Self.isRunning(call, agent))
    }

    static func isRunning(_ call: ChatCall, _ agent: ChatAgent) -> Bool {
        agent.running ?? call.isRunning
    }

    var body: some View {
        let running = Self.isRunning(call, agent)
        VStack(alignment: .leading, spacing: 6) {
            Button {
                withAnimation(.easeOut(duration: 0.15)) { open.toggle() }
            } label: {
                HStack(spacing: 6) {
                    if running {
                        ProgressView().controlSize(.mini).scaleEffect(0.7)
                    } else {
                        Image(systemName: "person.2")
                            .font(.system(size: 10, weight: .semibold))
                            .foregroundStyle(Palette.node)
                    }
                    Text(agent.type ?? call.tool)
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Palette.text2)
                    Text(agent.description ?? call.summary)
                        .font(.system(size: 12))
                        .foregroundStyle(Palette.muted)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Text("·").foregroundStyle(Palette.faint)
                    Group {
                        if running {
                            Elapsed(since: call.date)
                        } else {
                            Text(ToolGroup.took(agent.tookMs))
                        }
                    }
                    .font(.system(size: 12))
                    .foregroundStyle(Palette.faint)
                    Text("\(agent.calls.count + (agent.more ?? 0)) \(agent.calls.count + (agent.more ?? 0) == 1 ? "call" : "calls")")
                        .font(.system(size: 12))
                        .foregroundStyle(Palette.faint)
                    Image(systemName: "chevron.right")
                        .font(.system(size: 8, weight: .semibold))
                        .foregroundStyle(Palette.faint)
                        .rotationEffect(.degrees(open ? 90 : 0))
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if open {
                VStack(alignment: .leading, spacing: 5) {
                    if let more = agent.more, more > 0 {
                        Text("\(more) earlier \(more == 1 ? "call" : "calls")")
                            .font(.system(size: 11))
                            .foregroundStyle(Palette.faint)
                    }
                    ForEach(Array(agent.calls.enumerated()), id: \.offset) { _, c in
                        CallRow(call: c)
                    }
                    if agent.calls.isEmpty {
                        Text(running ? "Starting…" : "No tool calls")
                            .font(.system(size: 12))
                            .foregroundStyle(Palette.faint)
                    }
                }
                .padding(.leading, 12)
                .overlay(alignment: .leading) {
                    Rectangle().fill(Palette.node.opacity(0.35)).frame(width: 2)
                }
                .padding(.leading, 5)
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.card, radius: 10)
    }
}

/// The files a turn edited: "3 changed files +71 −2", opening to the list,
/// with the work's whole diff a click away.
struct ChangesCard: View {
    @Environment(AppStore.self) private var store
    let changes: [FileChange]
    let work: Work
    @State private var open: Bool

    init(changes: [FileChange], work: Work, open: Bool = false) {
        self.changes = changes
        self.work = work
        _open = State(initialValue: open)
    }

    /// A path as the work sees it: inside its folder, relative to it.
    static func shortPath(_ path: String, folder: String?) -> String {
        if let f = folder, !f.isEmpty, path.hasPrefix(f + "/") { return String(path.dropFirst(f.count + 1)) }
        return path
    }

    var body: some View {
        let added = changes.reduce(0) { $0 + $1.added }
        let removed = changes.reduce(0) { $0 + $1.removed }
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Button {
                    withAnimation(.easeOut(duration: 0.15)) { open.toggle() }
                } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "doc.on.doc")
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(Palette.muted)
                        Text("\(changes.count) changed \(changes.count == 1 ? "file" : "files")")
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(Palette.text)
                        LineCounts(added: added, removed: removed)
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9, weight: .semibold))
                            .foregroundStyle(Palette.faint)
                            .rotationEffect(.degrees(open ? 90 : 0))
                        Spacer(minLength: 8)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                Button("Open diff") { store.sheet = .diff(work.id) }
                    .buttonStyle(LasagnaButton(kind: .quiet))
                    .controlSize(.small)
                    .disabled(work.isOffline)
            }
            .padding(.leading, 12)
            .padding(.trailing, 4)
            .frame(height: 38)
            if open {
                Rectangle().fill(Palette.border).frame(height: 1)
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(changes, id: \.path) { c in
                        let p = Self.shortPath(c.path, folder: work.folder)
                        HStack(spacing: 6) {
                            Text((p as NSString).lastPathComponent)
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(Palette.text2)
                            Text((p as NSString).deletingLastPathComponent)
                                .font(.system(size: 12))
                                .foregroundStyle(Palette.faint)
                                .lineLimit(1)
                                .truncationMode(.head)
                            Spacer(minLength: 8)
                            LineCounts(added: c.added, removed: c.removed)
                        }
                        .help(p)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
            }
        }
        .surface(Palette.card, radius: 12)
    }
}

/// News about the last action, such as the PR it opened.
struct NoticeBar: View {
    let message: String
    let dismiss: () -> Void

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "checkmark.circle.fill").foregroundStyle(Palette.success)
            Text(message).lineLimit(2).textSelection(.enabled).foregroundStyle(Palette.text)
            Spacer()
            Button("Dismiss", action: dismiss).buttonStyle(LasagnaButton(kind: .quiet))
        }
        .font(.system(size: 13))
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(Palette.success.opacity(0.1))
    }
}
