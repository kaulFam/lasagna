import SwiftUI

/// A workflow's firing in a work's chat: a ⚡ card saying which rule ran,
/// why and what it did, or, for a rule that asks first, an amber "wants to
/// run" card with Run now and Skip.
struct WorkflowChatCard: View {
    @Environment(AppStore.self) private var store
    let run: WorkflowRun
    let work: Work

    var body: some View {
        if run.isPending {
            pending
        } else {
            ran
        }
    }

    private var ran: some View {
        HStack(alignment: .top, spacing: 10) {
            Text("⚡").font(.ui(size: 13)).foregroundStyle(Palette.pasta).padding(.top, 1)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(run.ruleName).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Palette.text)
                    Text(headline).font(.ui(size: 12)).foregroundStyle(Palette.muted).lineLimit(1)
                    Spacer(minLength: 8)
                    Text(RuleText.ago(run.date)).font(.ui(size: 11)).foregroundStyle(Palette.faint)
                }
                if let lines = body(for: run), !lines.isEmpty {
                    Text(lines).font(.ui(size: 12)).foregroundStyle(Palette.text2).textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let e = run.error, !e.isEmpty {
                    Text(e).font(.ui(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.card, radius: 12)
    }

    private var headline: String {
        switch run.state {
        case RunState.running: return "running: " + run.why
        case RunState.skipped: return "skipped: " + run.why
        case RunState.failed: return "ran because " + run.why + ", and stopped"
        default: return "ran because " + run.why
        }
    }

    private func body(for r: WorkflowRun) -> String? {
        if r.state == RunState.running || r.state == RunState.skipped { return (r.plan ?? []).joined(separator: " · ") }
        return (r.did ?? []).joined(separator: " · ")
    }

    private var pending: some View {
        let busy = store.decidingRuns.contains(run.id)
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text("⚡").font(.ui(size: 13)).foregroundStyle(Palette.warning)
                Text(run.ruleName).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Palette.text)
                Text("wants to run: " + run.why).font(.ui(size: 12)).foregroundStyle(Palette.warning).lineLimit(1)
                Spacer(minLength: 8)
                Text(RuleText.ago(run.date)).font(.ui(size: 11)).foregroundStyle(Palette.faint)
            }
            ForEach(Array((run.plan ?? []).enumerated()), id: \.offset) { _, line in
                Text("Will " + lowerFirst(line)).font(.ui(size: 12)).foregroundStyle(Palette.text2)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: 8) {
                Button("Run now") { store.decideRun(work.id, run, run: true) }
                    .buttonStyle(LasagnaButton(kind: .primary))
                Button("Skip") { store.decideRun(work.id, run, run: false) }
                    .buttonStyle(LasagnaButton())
                if busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Edit workflow") { store.openWorkflows() }
                    .buttonStyle(.plain)
                    .font(.ui(size: 12))
                    .foregroundStyle(Palette.muted)
            }
            .disabled(busy || work.isOffline)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.warning.opacity(0.08), radius: 12, stroke: Palette.warning.opacity(0.55))
    }

    private func lowerFirst(_ s: String) -> String {
        guard let f = s.first else { return s }
        return f.lowercased() + s.dropFirst()
    }
}
