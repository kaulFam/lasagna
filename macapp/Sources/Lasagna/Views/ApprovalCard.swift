import SwiftUI

/// One of Lasagna's own approvals (a ticket or PR the agent wants to make).
struct ApprovalCard: View {
    @Environment(AppStore.self) private var store
    let approval: Approval

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "checkmark.shield").foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 2) {
                Text(approval.kind == "pr_create" ? "Open a pull request" : "Create a ticket").font(.headline)
                Text(approval.summary).textSelection(.enabled)
            }
            Spacer()
            Button("Decline") { store.decide(approval, approve: false) }
            Button("Approve") { store.decide(approval, approve: true) }
                .buttonStyle(.borderedProminent)
        }
        .card()
        .padding(.horizontal, Theme.medium)
        .padding(.top, Theme.small)
    }
}
