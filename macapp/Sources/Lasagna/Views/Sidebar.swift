import SwiftUI

struct Sidebar: View {
    @Environment(AppStore.self) private var store
    @FocusState private var searching: Bool

    var body: some View {
        @Bindable var store = store
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                TextField("Search", text: $store.search)
                    .textFieldStyle(.roundedBorder)
                    .focused($searching)
                Button { store.sheet = .newWork } label: { Image(systemName: "square.and.pencil") }
                    .buttonStyle(.borderless)
                    .help("New work (⌘N)")
            }
            .padding(.horizontal, Theme.medium)
            .padding(.vertical, Theme.small)

            List(selection: Binding(get: { store.selectedID }, set: { store.select($0) })) {
                ForEach(store.shownWorks) { w in
                    WorkRow(work: w, lastActive: store.activity[w.id])
                        .tag(w.id)
                        .opacity(w.isOffline ? 0.5 : 1)
                        .help(w.isOffline ? "\(w.node ?? "That machine") is offline" : "")
                }
            }
            .listStyle(.sidebar)
            .overlay {
                if store.state.works.isEmpty {
                    if case .live = store.connection {
                        ContentUnavailableView("No works", systemImage: "square.stack.3d.up",
                                               description: Text("Start one with ⌘N."))
                    } else {
                        ProgressView("Connecting…").controlSize(.small)
                    }
                } else if store.shownWorks.isEmpty {
                    ContentUnavailableView.search(text: store.search)
                }
            }

            Divider()
            HStack {
                Button { store.sheet = .history } label: {
                    Text("Completed \(store.completedCount) ›")
                }
                .buttonStyle(.borderless)
                Spacer()
                NodeStatus(nodes: store.nodes)
            }
            .font(.callout)
            .padding(.horizontal, Theme.medium)
            .padding(.vertical, Theme.small)
        }
        .onReceive(NotificationCenter.default.publisher(for: .focusSearch)) { _ in searching = true }
    }
}

/// "nodes 1/2", amber when a node's login ran out.
struct NodeStatus: View {
    let nodes: [Node]

    var body: some View {
        if !nodes.isEmpty {
            let on = nodes.filter(\.connected).count
            let warn = nodes.contains { $0.connected && !($0.logins ?? []).isEmpty }
            Text("nodes \(on)/\(nodes.count)")
                .foregroundStyle(warn ? Color.orange : Color.secondary)
                .help(nodes.map { n in
                    "\(n.name): \(n.connected ? "connected" : "offline")" +
                        (n.logins.map { $0.isEmpty ? "" : " · " + $0.joined(separator: ", ") } ?? "")
                }.joined(separator: "\n"))
        }
    }
}
