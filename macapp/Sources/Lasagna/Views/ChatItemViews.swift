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

struct UserBubble: View {
    @Environment(AppStore.self) private var store
    let item: ChatItem
    let work: Work

    var body: some View {
        HStack {
            Spacer(minLength: 80)
            VStack(alignment: .trailing, spacing: 6) {
                if let n = item.images, n > 0 {
                    HStack(spacing: 4) {
                        ForEach(0..<n, id: \.self) { _ in
                            RoundedRectangle(cornerRadius: 4)
                                .fill(.quaternary)
                                .frame(width: 44, height: 34)
                                .overlay(Image(systemName: "photo").foregroundStyle(.secondary))
                        }
                    }
                }
                if let t = item.text, !t.isEmpty {
                    Text(t)
                        .textSelection(.enabled)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(Color.accentColor.opacity(0.15), in: RoundedRectangle(cornerRadius: 12))
                }
                Truncated(item: item)
            }
        }
    }
}

struct AssistantMessage: View {
    let item: ChatItem

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Markdown(item.markdown ?? "")
                .markdownTheme(.gitHub.text { BackgroundColor(nil) })
                .textSelection(.enabled)
            Truncated(item: item)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A group of tool calls: one line, "Worked for 2m 14s ›", that opens to a
/// line per call.
struct ToolGroup: View {
    let item: ChatItem
    @State private var open = false

    static func took(_ ms: Int64?) -> String {
        let s = Int((ms ?? 0) / 1000)
        if s < 60 { return "\(s)s" }
        if s < 3600 { return "\(s / 60)m \(s % 60)s" }
        return "\(s / 3600)h \(s % 3600 / 60)m"
    }

    var body: some View {
        let calls = item.calls ?? []
        let running = calls.contains { $0.running == true }
        VStack(alignment: .leading, spacing: 4) {
            Button {
                open.toggle()
            } label: {
                HStack(spacing: 6) {
                    if running { ProgressView().controlSize(.mini) }
                    Text(running ? "Working… \(calls.count) call\(calls.count == 1 ? "" : "s")"
                        : "Worked for \(Self.took(item.tookMs))")
                    Image(systemName: open ? "chevron.down" : "chevron.right").font(.caption2)
                }
                .foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            if open {
                ForEach(Array(calls.enumerated()), id: \.offset) { _, c in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Image(systemName: c.running == true ? "circle.dotted" : c.ok ? "checkmark" : "xmark")
                            .foregroundStyle(c.running == true ? Color.secondary : c.ok ? Color.green : Color.red)
                            .font(.caption)
                        Text(c.tool).font(.caption.weight(.semibold))
                        Text(c.summary)
                            .font(.system(.caption, design: .monospaced))
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                    }
                    .padding(.leading, 12)
                }
                Truncated(item: item)
            }
        }
    }
}

struct QuestionItem: View {
    let item: ChatItem

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Label(item.prompt ?? "", systemImage: "questionmark.bubble")
            Text((item.options ?? []).joined(separator: " · "))
                .font(.caption)
                .foregroundStyle(.secondary)
            Text(item.answered == true ? "Answered" : "Waiting for your answer")
                .font(.caption2)
                .foregroundStyle(item.answered == true ? Color.secondary : Color.orange)
        }
        .padding(10)
        .background(.quaternary.opacity(0.5), in: RoundedRectangle(cornerRadius: 8))
    }
}

struct ApprovalItem: View {
    let item: ChatItem

    var body: some View {
        Label("\(item.tool ?? "") \(item.input ?? "")", systemImage: "hand.raised")
            .font(.callout)
            .foregroundStyle(item.pending == true ? Color.orange : Color.secondary)
    }
}

struct NoteItem: View {
    let item: ChatItem

    var body: some View {
        HStack {
            VStack { Divider() }
            Text(item.text ?? "").font(.caption).foregroundStyle(.tertiary)
            VStack { Divider() }
        }
    }
}

struct Truncated: View {
    let item: ChatItem

    var body: some View {
        if item.truncated == true {
            Text("Cut short here; the terminal has the rest.")
                .font(.caption2)
                .foregroundStyle(.tertiary)
        }
    }
}
