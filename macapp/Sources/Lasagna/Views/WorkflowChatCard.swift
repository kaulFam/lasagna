import SwiftUI

/// A workflow's firing in a work's chat: a card saying which rule ran,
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

    private var failed: Bool { run.state == RunState.failed }
    private var skipped: Bool { run.state == RunState.skipped }

    private var ran: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: WorkflowSymbol.name).font(.ui(size: 12))
                .foregroundStyle(failed ? Palette.danger : skipped ? Palette.muted : Palette.pasta).padding(.top, 2)
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(run.ruleName).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Palette.text)
                    if failed {
                        Label("Failed", systemImage: "exclamationmark.circle.fill")
                            .font(.ui(size: 12, weight: .semibold)).foregroundStyle(Palette.danger)
                    } else if skipped {
                        Text("Skipped").font(.ui(size: 12, weight: .semibold)).foregroundStyle(Palette.muted)
                    }
                    Spacer(minLength: 8)
                    Text(RuleText.ago(run.date)).font(.ui(size: 11)).foregroundStyle(Palette.faint)
                }
                Text(headline).font(.ui(size: 12)).foregroundStyle(Palette.muted)
                    .fixedSize(horizontal: false, vertical: true)
                ForEach(Array(lines.enumerated()), id: \.offset) { _, l in
                    Text(l).font(.ui(size: 12)).foregroundStyle(skipped ? Palette.muted : Palette.text2)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let e = run.error, !e.isEmpty {
                    Text(e).font(.ui(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .padding(.horizontal, Theme.medium)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(failed ? Palette.dangerSurface : Palette.card, radius: 12,
                 stroke: failed ? Palette.danger.opacity(0.5) : Palette.border)
    }

    private var headline: String {
        switch run.state {
        case RunState.running: return "Running because " + run.why
        case RunState.skipped: return "You skipped it. It would have run because " + run.why
        case RunState.failed: return "Ran because " + run.why + ", and stopped"
        default: return "Ran because " + run.why
        }
    }

    /// What it did, or for a run that didn't, what it would have done.
    private var lines: [String] {
        switch run.state {
        case RunState.running: return (run.plan ?? []).map { "Doing: " + $0 }
        case RunState.skipped: return (run.plan ?? []).map { "Would have: " + lowerFirst($0) }
        default: return (run.did ?? []).map { "✓ " + $0 }
        }
    }

    private var pending: some View {
        let busy = store.decidingRuns.contains(run.id)
        return VStack(alignment: .leading, spacing: Theme.small) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: WorkflowSymbol.name).font(.ui(size: 12)).foregroundStyle(Palette.warning)
                Text(run.ruleName).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Palette.text)
                Spacer(minLength: 8)
                Text(RuleText.ago(run.date)).font(.ui(size: 11)).foregroundStyle(Palette.faint)
            }
            Text("Wants to run: " + run.why).font(.ui(size: 12, weight: .medium)).foregroundStyle(Palette.warning)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Array((run.plan ?? []).enumerated()), id: \.offset) { _, line in
                Text("Will " + lowerFirst(line)).font(.ui(size: 12)).foregroundStyle(Palette.text2)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack(spacing: Theme.small) {
                Group {
                    Button("Run now") { store.decideRun(work.id, run, run: true) }
                        .buttonStyle(LasagnaButton(kind: .primary))
                    Button("Skip") { store.decideRun(work.id, run, run: false) }
                        .buttonStyle(LasagnaButton(kind: .secondary))
                }
                .disabled(busy || work.isOffline)
                if busy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Edit workflow") { store.openWorkflows(rule: run.rule) }
                    .buttonStyle(LasagnaButton(kind: .secondary))
                    .help("Open this workflow on the Workflows page")
            }
        }
        .padding(.horizontal, Theme.medium)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.warning.opacity(0.08), radius: 12, stroke: Palette.warning.opacity(0.55))
    }

    private func lowerFirst(_ s: String) -> String {
        guard let f = s.first else { return s }
        return f.lowercased() + s.dropFirst()
    }
}
