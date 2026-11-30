import SwiftUI

/// The centre of the window for one work: its header, then its chat or its
/// terminal, with the pending dialog and the composer under the chat.
struct WorkView: View {
    @Environment(AppStore.self) private var store
    let work: Work

    var body: some View {
        VStack(spacing: 0) {
            WorkHeader(work: work)
            Divider()
            if store.showTerminal {
                TerminalPane(work: work)
            } else {
                ChatView(work: work)
                if let p = store.prompt(work.id) {
                    PromptCard(work: work, prompt: p)
                }
                ForEach(work.approvals ?? []) { a in
                    ApprovalCard(approval: a)
                }
                Composer(work: work, blocked: store.prompt(work.id) != nil)
            }
            if let e = store.error {
                ErrorBar(message: e) { store.error = nil }
            }
        }
    }
}

struct WorkHeader: View {
    @Environment(AppStore.self) private var store
    let work: Work
    @State private var draft = ""
    @FocusState private var editing: Bool

    var body: some View {
        HStack(spacing: 10) {
            if store.editingSummary {
                TextField("Summary", text: $draft)
                    .textFieldStyle(.roundedBorder)
                    .focused($editing)
                    .onSubmit { store.setSummary(work.id, draft) }
                    .onExitCommand { store.editingSummary = false }
                    .onAppear {
                        draft = work.summary
                        editing = true
                    }
            } else {
                Text(work.summary)
                    .font(.headline)
                    .lineLimit(1)
                    .onTapGesture(count: 2) { if !work.isOffline { store.editingSummary = true } }
                    .help("Double-click or ⌘E to edit")
            }
            if work.isRemote {
                Text("⇢ \(work.node ?? "")")
                    .font(.caption)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.quaternary, in: Capsule())
            }
            Spacer()
            Picker("", selection: Binding(get: { store.showTerminal }, set: { store.showTerminal = $0 })) {
                Text("Chat").tag(false)
                Text("Terminal").tag(true)
            }
            .pickerStyle(.segmented)
            .frame(width: 150)
            .help("⌘T")
            Menu {
                Button("Resume") { store.resume(work.id) }
                    .disabled(work.status != Status.ended || work.isOffline)
                Button("Open Folder in Finder") { store.openFolder(work) }
                    .disabled(work.isRemote || (work.folder ?? "").isEmpty)
                Divider()
                Button("Complete…") { store.sheet = .complete(work.id) }
                    .disabled(work.isOffline)
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
        }
        .padding(.horizontal, Theme.large)
        .padding(.vertical, Theme.small)
    }
}

struct ChatView: View {
    @Environment(AppStore.self) private var store
    let work: Work
    @State private var atBottom = true
    @State private var unseen = false

    var body: some View {
        let thread = store.thread(work.id)
        ScrollViewReader { proxy in
            ZStack(alignment: .bottom) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: Theme.medium) {
                        if thread.cursor != nil {
                            ProgressView()
                                .controlSize(.small)
                                .frame(maxWidth: .infinity)
                                .onAppear { Task { await store.loadOlder(work.id) } }
                        }
                        ForEach(thread.items) { item in
                            ChatItemView(item: item, work: work)
                                .id(item.id)
                        }
                        if let e = thread.error {
                            ContentUnavailableView {
                                Label("Can't read this chat", systemImage: "exclamationmark.bubble")
                            } description: {
                                Text(e)
                            } actions: {
                                Button("Show the terminal") { store.showTerminal = true }
                            }
                        } else if !thread.loaded {
                            VStack(spacing: Theme.small) {
                                ProgressView().controlSize(.small)
                                Text("Loading the conversation…").font(Theme.meta).foregroundStyle(.secondary)
                            }
                            .frame(maxWidth: .infinity)
                            .padding(.top, 60)
                        } else if thread.items.isEmpty {
                            ContentUnavailableView("Nothing said yet", systemImage: "bubble.left.and.bubble.right",
                                                   description: Text("The agent's conversation shows here as it goes."))
                        }
                        Color.clear.frame(height: 1).id("bottom")
                            .onAppear {
                                atBottom = true
                                unseen = false
                            }
                            .onDisappear { atBottom = false }
                    }
                    .padding(Theme.large)
                }
                .onAppear { proxy.scrollTo("bottom", anchor: .bottom) }
                .onChange(of: thread.items.last) { old, new in
                    guard old != new else { return }
                    if atBottom {
                        withAnimation(.easeOut(duration: 0.15)) { proxy.scrollTo("bottom", anchor: .bottom) }
                    } else if old?.id != new?.id {
                        unseen = true
                    }
                }
                if unseen && !atBottom {
                    Button {
                        withAnimation { proxy.scrollTo("bottom", anchor: .bottom) }
                        unseen = false
                    } label: {
                        Label("New messages", systemImage: "arrow.down")
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .padding(.bottom, 10)
                }
            }
        }
    }
}

struct ErrorBar: View {
    let message: String
    let dismiss: () -> Void

    var body: some View {
        HStack {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            Text(message).lineLimit(3).textSelection(.enabled)
            Spacer()
            Button("Dismiss", action: dismiss).buttonStyle(.borderless)
        }
        .font(.callout)
        .padding(.horizontal, Theme.large)
        .padding(.vertical, Theme.small)
        .background(.orange.opacity(0.12))
    }
}
