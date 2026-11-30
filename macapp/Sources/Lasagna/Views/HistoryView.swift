import SwiftUI

/// Completed works, newest first. A row opens its first PR, or else its
/// first ticket, in the browser.
struct HistoryView: View {
    @Environment(AppStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var works: [Work]?
    @State private var error: String?

    static func link(_ w: Work) -> String? {
        w.allPRs.first?.pr.url ?? w.tickets?.first(where: { $0.url != nil })?.url
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("History").font(.title3.weight(.semibold))
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            if let works {
                if works.isEmpty {
                    Text("No completed work yet.").foregroundStyle(.secondary)
                }
                List(works) { w in
                    Button {
                        if let l = Self.link(w) { store.open(l) }
                    } label: {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(w.summary).lineLimit(1)
                                Text(([w.tickets?.first?.key] + w.allPRs.prefix(3).map { "#\($0.pr.number)" })
                                    .compactMap { $0 }.joined(separator: " · "))
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer()
                            if let c = w.completed, c > 0 {
                                Text(Date(timeIntervalSince1970: TimeInterval(c)), style: .date)
                                    .font(.caption).foregroundStyle(.tertiary)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    .disabled(Self.link(w) == nil)
                }
            } else if let error {
                Text(error).foregroundStyle(.red)
            } else {
                ProgressView()
            }
        }
        .padding(20)
        .frame(width: 560, height: 480)
        .task {
            do {
                works = try await store.client.completed().sorted { ($0.completed ?? 0) > ($1.completed ?? 0) }
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
