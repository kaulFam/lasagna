import SwiftUI

/// The left column: the app's name under the window buttons, search and
/// new work, the works, and completed works and machines at the foot.
struct Sidebar: View {
    @Environment(AppStore.self) private var store
    @FocusState private var searching: Bool

    var body: some View {
        @Bindable var store = store
        VStack(spacing: 0) {
            // The window's buttons sit at the top left; the name goes after them.
            HStack(spacing: 8) {
                Spacer().frame(width: 72)
                LasagnaMark()
                Text("Lasagna")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(Palette.text)
                Spacer()
            }
            .frame(height: Theme.topBar)

            HStack(spacing: 2) {
                HStack(spacing: 7) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(Palette.muted)
                    TextField("", text: $store.search, prompt: Text("Search").foregroundStyle(Palette.muted))
                        .textFieldStyle(.plain)
                        .font(.system(size: 13))
                        .focused($searching)
                }
                .padding(.horizontal, 9)
                .frame(height: 30)
                .background(searching ? Palette.hover : .clear, in: RoundedRectangle(cornerRadius: 8))
                IconButton(symbol: "square.and.pencil", help: "New work (⌘N)") { store.sheet = .newWork }
            }
            .padding(.horizontal, 10)
            .padding(.bottom, 6)

            ScrollView {
                LazyVStack(spacing: 2) {
                    ForEach(store.shownWorks) { w in
                        WorkRow(work: w, lastActive: store.activity[w.id], selected: w.id == store.selectedID)
                            .onTapGesture { store.select(w.id) }
                            .help(w.isOffline ? "\(w.node ?? "That machine") is offline" : "")
                            .contextMenu { WorkMenu(work: w) }
                    }
                }
                .padding(.horizontal, 8)
                .padding(.bottom, 8)
            }
            .scrollIndicators(.never)
            .overlay {
                if store.state.works.isEmpty {
                    if case .live = store.connection {
                        EmptyNote(symbol: "square.stack.3d.up", title: "No works yet", detail: "Start one with ⌘N.")
                    } else {
                        ProgressView().controlSize(.small)
                    }
                } else if store.shownWorks.isEmpty {
                    EmptyNote(symbol: "magnifyingglass", title: "No matches", detail: "Nothing matches “\(store.search)”.")
                }
            }

            if let v = store.updateAvailable {
                UpdateBanner(version: v)
            }
            Rectangle().fill(Palette.border).frame(height: 1)
            HStack(spacing: 4) {
                Button { store.sheet = .history } label: {
                    HStack(spacing: 6) {
                        Text("Completed").foregroundStyle(Palette.muted)
                        Text("\(store.completedCount)").foregroundStyle(Palette.faint)
                        Image(systemName: "chevron.right").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.faint)
                    }
                    .font(.system(size: 13))
                    .padding(.horizontal, 8)
                    .frame(height: 28)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                Spacer()
                NodeStatus(nodes: store.nodes)
                SettingsLink {
                    Image(systemName: "gearshape")
                        .font(.system(size: 13, weight: .medium))
                        .foregroundStyle(Palette.muted)
                        .frame(width: 28, height: 28)
                }
                .buttonStyle(.plain)
                .help("Settings (⌘,)")
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
        }
        .background(Palette.sidebar)
        .onReceive(NotificationCenter.default.publisher(for: .focusSearch)) { _ in searching = true }
    }
}

/// A work's right-click menu in the sidebar.
struct WorkMenu: View {
    @Environment(AppStore.self) private var store
    let work: Work

    var body: some View {
        Button(work.isPinned ? "Unpin" : "Pin to Top") { store.pin(work.id, !work.isPinned) }
            .disabled(work.isOffline)
        Divider()
        Button("Edit Summary") {
            store.select(work.id)
            store.showTerminal = false
            store.editingSummary = true
        }
        .disabled(work.isOffline)
        Button("Add Link…") {
            store.select(work.id)
            store.sheet = .addLink(work.id)
        }
        .disabled(work.isOffline)
        Button("Show Terminal") {
            store.select(work.id)
            store.showTerminal = true
        }
        .disabled(work.isOffline)
        Button("Open Folder in Finder") { store.openFolder(work) }
            .disabled(work.isRemote || (work.folder ?? "").isEmpty)
        Divider()
        Button("Complete…") { store.sheet = .complete(work.id) }
            .disabled(work.isOffline)
    }
}

/// Lasagna's mark: three layers.
struct LasagnaMark: View {
    var body: some View {
        VStack(spacing: 1.5) {
            Capsule().fill(Palette.brand).frame(width: 14, height: 3)
            Capsule().fill(Color(hex: 0xf2b632)).frame(width: 14, height: 3)
            Capsule().fill(Palette.brand).frame(width: 14, height: 3)
        }
        .frame(width: 16, height: 16)
    }
}

/// A centred icon, title and line, for empty lists and panes.
struct EmptyNote: View {
    let symbol: String
    let title: String
    var detail = ""

    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: symbol)
                .font(.system(size: 20, weight: .light))
                .foregroundStyle(Palette.faint)
                .padding(.bottom, 4)
            Text(title).font(.system(size: 13, weight: .medium)).foregroundStyle(Palette.text2)
            if !detail.isEmpty {
                Text(detail).font(.system(size: 12)).foregroundStyle(Palette.muted).multilineTextAlignment(.center)
            }
        }
        .padding(24)
    }
}

/// "mini · 1/1", amber when a machine's login ran out.
struct NodeStatus: View {
    let nodes: [Node]

    var body: some View {
        if !nodes.isEmpty {
            let on = nodes.filter(\.connected).count
            let warn = nodes.contains { $0.connected && !($0.logins ?? []).isEmpty }
            HStack(spacing: 5) {
                Circle()
                    .fill(warn ? Palette.warning : on == nodes.count ? Palette.success : Palette.faint)
                    .frame(width: 6, height: 6)
                Text(nodes.count == 1 ? nodes[0].name : "\(on)/\(nodes.count) machines")
            }
            .font(.system(size: 12))
            .foregroundStyle(Palette.muted)
            .padding(.horizontal, 6)
            .help(nodes.map { n in
                "\(n.name): \(n.connected ? "connected" : "offline")" +
                    (n.logins.map { $0.isEmpty ? "" : " · " + $0.joined(separator: ", ") } ?? "")
            }.joined(separator: "\n"))
        }
    }
}
