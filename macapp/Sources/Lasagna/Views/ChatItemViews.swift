import MarkdownUI
import SwiftUI

struct ChatItemView: View {
    let item: ChatItem
    let work: Work

    var body: some View {
        switch item.kind {
        case ChatKind.user: UserBubble(item: item, work: work)
        case ChatKind.assistant: AssistantMessage(item: item)
        case ChatKind.tools: ToolGroup(item: item)
        case ChatKind.question: QuestionItem(item: item)
        case ChatKind.approval: ApprovalItem(item: item)
        case ChatKind.note: NoteItem(item: item)
        default: EmptyView()
        }
    }
}

/// What the user said: a soft bubble on the right.
struct UserBubble: View {
    @Environment(AppStore.self) private var store
    let item: ChatItem
    let work: Work

    var body: some View {
        HStack {
            Spacer(minLength: 120)
            VStack(alignment: .trailing, spacing: 6) {
                if let n = item.images, n > 0 {
                    HStack(spacing: 6) {
                        ForEach(0..<n, id: \.self) { _ in
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .fill(Palette.raised)
                                .frame(width: 64, height: 48)
                                .overlay(Image(systemName: "photo").foregroundStyle(Palette.muted))
                                .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Palette.border))
                        }
                    }
                }
                if let t = item.text, !t.isEmpty {
                    Text(t)
                        .font(Theme.body)
                        .foregroundStyle(Palette.text)
                        .lineSpacing(3)
                        .textSelection(.enabled)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .background(Palette.raised, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                }
                Truncated(item: item)
            }
        }
        .padding(.top, 6)
    }
}

/// The agent's reply, as markdown on the canvas.
struct AssistantMessage: View {
    let item: ChatItem

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Markdown(item.markdown ?? "")
                .markdownTheme(.lasagna)
                .textSelection(.enabled)
            Truncated(item: item)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A group of tool calls: one quiet line, "Worked for 2m 14s ›", over a
/// hairline, that opens to a line per call. While a call runs, the line
/// names it with a ticking timer, and a subagent it started shows its own
/// calls as they come.
struct ToolGroup: View {
    let item: ChatItem
    @State private var open: Bool
    @State private var hovering = false
    @Environment(\.buildBoxName) private var boxName

    /// How many of a group's calls ran on a build box, and its name
    /// ("3 on cheesy-fettuccine"), or nil when none did.
    static func onBox(_ calls: [ChatCall], _ workBox: String?) -> (count: Int, box: String)? {
        let boxes = calls.compactMap { $0.ranOn(workBox) }
        guard let first = boxes.first else { return nil }
        return (boxes.count, first)
    }

    init(item: ChatItem, open: Bool = false) {
        self.item = item
        _open = State(initialValue: open)
    }

    static func took(_ ms: Int64?) -> String {
        let s = Int((ms ?? 0) / 1000)
        if s < 60 { return "\(s)s" }
        if s < 3600 { return "\(s / 60)m \(s % 60)s" }
        return "\(s / 3600)h \(s % 3600 / 60)m"
    }

    var body: some View {
        let calls = item.calls ?? []
        let live = calls.last { $0.isRunning }
        let liveAgents = calls.filter { c in c.agent.map { SubagentGroup.isRunning(c, $0) } ?? false }
        let helpers = calls.filter { $0.helper != nil }
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeOut(duration: 0.15)) { open.toggle() }
            } label: {
                HStack(spacing: 6) {
                    if let live {
                        RunningCallRow(call: live)
                        if calls.count > 1 {
                            Text("· \(calls.count) steps").foregroundStyle(Palette.faint)
                        }
                    } else {
                        Text("Worked for \(Self.took(item.tookMs))")
                        if let n = Self.onBox(calls, boxName) {
                            Text("·").foregroundStyle(Palette.faint)
                            Image(systemName: "server.rack").font(.system(size: 10, weight: .semibold)).foregroundStyle(Palette.box)
                            Text("\(n.count) on \(n.box)").foregroundStyle(Palette.box)
                        }
                    }
                    Image(systemName: "chevron.right")
                        .font(.system(size: 9, weight: .semibold))
                        .rotationEffect(.degrees(open ? 90 : 0))
                    Spacer()
                }
                .font(.system(size: 13))
                .foregroundStyle(hovering ? Palette.text2 : Palette.muted)
                .padding(.bottom, 8)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovering = $0 }
            if open {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(Array(calls.enumerated()), id: \.offset) { _, c in
                        if let a = c.agent {
                            SubagentGroup(call: c, agent: a)
                        } else if let h = c.helper {
                            HelperRunGroup(call: c, helper: h)
                        } else {
                            CallRow(call: c)
                        }
                    }
                    Truncated(item: item)
                }
                .padding(.bottom, 10)
            } else if !liveAgents.isEmpty || !helpers.isEmpty {
                // Running subagents, and helper runs with their replies, show
                // while the group is closed too.
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(Array(liveAgents.enumerated()), id: \.offset) { _, c in
                        SubagentGroup(call: c, agent: c.agent!, open: true)
                    }
                    ForEach(Array(helpers.enumerated()), id: \.offset) { _, c in
                        HelperRunGroup(call: c, helper: c.helper!)
                    }
                }
                .padding(.bottom, 10)
            }
            Rectangle().fill(Palette.border).frame(height: 1)
        }
    }
}

struct QuestionItem: View {
    let item: ChatItem

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "questionmark.circle").foregroundStyle(Palette.warning)
                Text(item.prompt ?? "").font(.system(size: 14, weight: .medium)).foregroundStyle(Palette.text)
            }
            Text((item.options ?? []).joined(separator: "  ·  "))
                .font(.system(size: 12))
                .foregroundStyle(Palette.muted)
            Text(item.answered == true ? "Answered" : "Waiting for your answer")
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(item.answered == true ? Palette.faint : Palette.warning)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.card, radius: 12)
    }
}

struct ApprovalItem: View {
    let item: ChatItem

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "checkmark.shield")
            Text(item.tool ?? "").fontWeight(.medium)
            Text(item.input ?? "").font(Theme.mono).lineLimit(1).truncationMode(.middle)
        }
        .font(.system(size: 13))
        .foregroundStyle(item.pending == true ? Palette.warning : Palette.muted)
    }
}

/// A note between turns: "✱ Running scheduled task".
struct NoteItem: View {
    let item: ChatItem

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "asterisk").font(.system(size: 9, weight: .bold))
            Text(item.text ?? "")
        }
        .font(.system(size: 12))
        .foregroundStyle(Palette.faint)
    }
}

struct Truncated: View {
    let item: ChatItem

    var body: some View {
        if item.truncated == true {
            Text("Cut short here; the terminal has the rest.")
                .font(.system(size: 11))
                .foregroundStyle(Palette.faint)
        }
    }
}
