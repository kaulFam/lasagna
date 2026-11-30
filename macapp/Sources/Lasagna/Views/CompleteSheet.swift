import SwiftUI

/// ⌘⌫: completing a work stops its agent and removes its worktrees and
/// folder; its summary, tickets, PRs and docs stay in History. Work that
/// isn't saved anywhere stops it, unless the user discards it.
struct CompleteSheet: View {
    @Environment(AppStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    let workID: String
    @State private var unsaved: [Unsaved]?
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        let w = store.work(workID)
        VStack(alignment: .leading, spacing: 12) {
            Text("Complete this work?").font(.title3.weight(.semibold))
            Text(w?.summary ?? workID).lineLimit(3)
            Text("This stops the agent and removes:").foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                ForEach(w?.repos ?? [], id: \.name) { r in
                    Text("• the \(r.name) worktree" + (r.branch.map { " (\($0))" } ?? ""))
                }
                Text("• the work's folder and its attachments")
            }
            .font(.callout)
            Text("Its summary, tickets, PRs and docs stay in History.").font(.caption).foregroundStyle(.secondary)
            if let unsaved, !unsaved.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Label("Not completed: work isn't saved anywhere", systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                    ForEach(unsaved, id: \.self) { u in
                        Text("• \(u.repo) (\(u.branch)): \(u.reason)").font(.callout)
                    }
                    Text("Discarding throws this work away for good.").font(.caption).foregroundStyle(.red)
                }
            } else if unsaved == nil {
                ProgressView().controlSize(.small)
            }
            if let error { Text(error).foregroundStyle(.red).font(.callout) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                if let unsaved, !unsaved.isEmpty {
                    Button("Discard and complete", role: .destructive) { complete(discard: true) }
                        .disabled(busy)
                } else {
                    Button("Complete") { complete(discard: false) }
                        .keyboardShortcut(.defaultAction)
                        .disabled(busy || unsaved == nil)
                }
            }
        }
        .padding(20)
        .frame(width: 460)
        .task {
            do {
                unsaved = try await store.client.unsaved(workID)
            } catch {
                unsaved = []
                self.error = error.localizedDescription
            }
        }
    }

    private func complete(discard: Bool) {
        busy = true
        error = nil
        Task {
            do {
                _ = try await store.client.complete(workID, discard: discard)
                store.state.apply(Event(type: "removed", id: workID))
                if store.selectedID == workID { store.select(store.works.first?.id) }
                await store.refreshSide()
                dismiss()
            } catch let e as DaemonError where e.status == 409 {
                if case .http(_, let body) = e, let refused = try? JSON.decoder.decode(CompleteRefused.self, from: Data(body.utf8)) {
                    unsaved = refused.unsaved
                } else {
                    error = e.localizedDescription
                }
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}
