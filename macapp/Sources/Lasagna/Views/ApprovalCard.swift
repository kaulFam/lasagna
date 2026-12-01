import SwiftUI

/// One of Lasagna's own approvals (a ticket or PR the agent wants to make).
struct ApprovalCard: View {
    @Environment(AppStore.self) private var store
    let approval: Approval

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("APPROVAL NEEDED")
                .font(.system(size: 11, weight: .semibold))
                .kerning(0.6)
                .foregroundStyle(Palette.warning)
            Text(approval.kind == "pr_create" ? "Open a pull request" : "Create a ticket")
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(Palette.text)
            Text(approval.summary)
                .font(.system(size: 13))
                .foregroundStyle(Palette.text2)
                .textSelection(.enabled)
            HStack(spacing: 8) {
                Button("Approve") { store.decide(approval, approve: true) }
                    .buttonStyle(LasagnaButton(kind: .primary))
                Button("Decline") { store.decide(approval, approve: false) }
                    .buttonStyle(LasagnaButton(kind: .danger))
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .surface(Palette.card, radius: 16)
        .overlay(alignment: .leading) {
            RoundedRectangle(cornerRadius: 2).fill(Palette.warning).frame(width: 3).padding(.vertical, 16)
        }
    }
}
