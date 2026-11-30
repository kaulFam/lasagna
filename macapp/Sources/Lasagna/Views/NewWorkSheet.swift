import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// ⌘N: a new work. Ticket keys in the summary are linked; without one, a
/// Jira space makes a ticket. Run on picks this Mac or a joined one.
struct NewWorkSheet: View {
    @Environment(AppStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    @State private var summary = ""
    @State private var space = ""
    @State private var node = ""
    @State private var images: [(name: String, data: Data)] = []
    @State private var busy = false
    @State private var error: String?
    @FocusState private var summaryFocused: Bool

    static let keyPattern = try! NSRegularExpression(pattern: #"\b[A-Z][A-Z0-9]+-[0-9]+\b"#)

    /// The ticket keys in a summary, as the daemon finds them.
    static func keys(_ s: String) -> [String] {
        let r = NSRange(s.startIndex..., in: s)
        var seen: [String] = []
        for m in keyPattern.matches(in: s, range: r) {
            if let range = Range(m.range, in: s), !seen.contains(String(s[range])) { seen.append(String(s[range])) }
        }
        return seen
    }

    var body: some View {
        let keys = Self.keys(summary)
        VStack(alignment: .leading, spacing: 12) {
            Text("New work").font(.title3.weight(.semibold))
            TextField("What's the work? Ticket keys are linked.", text: $summary, axis: .vertical)
                .lineLimit(3...8)
                .textFieldStyle(.roundedBorder)
                .focused($summaryFocused)
                .onKeyPress(characters: ["v"], phases: .down) { press in
                    guard press.modifiers.contains(.command), let img = Composer.pastedImage() else { return .ignored }
                    images.append(img)
                    return .handled
                }
            if !keys.isEmpty {
                HStack {
                    Text("Links").foregroundStyle(.secondary)
                    ForEach(keys, id: \.self) { k in
                        Text(k).font(.caption.weight(.semibold)).padding(.horizontal, 6).padding(.vertical, 2)
                            .background(.quaternary, in: Capsule())
                    }
                }
            } else {
                TextField("Jira space for a new ticket (optional)", text: $space)
                    .textFieldStyle(.roundedBorder)
            }
            Picker("Run on", selection: $node) {
                Text("This Mac").tag("")
                ForEach(store.nodes) { n in
                    Text(n.connected ? n.name : "\(n.name) (offline)")
                        .tag(n.name)
                        .selectionDisabled(!n.connected)
                }
            }
            HStack {
                Text(images.isEmpty ? "Paste or drop screenshots here" : "\(images.count) image\(images.count == 1 ? "" : "s")")
                    .foregroundStyle(.secondary)
                if !images.isEmpty { Button("Clear") { images = [] }.buttonStyle(.borderless) }
            }
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(RoundedRectangle(cornerRadius: 8).strokeBorder(style: StrokeStyle(lineWidth: 1, dash: [4])).foregroundStyle(.tertiary))
            .dropDestination(for: URL.self) { urls, _ in
                for u in urls {
                    if let d = try? Data(contentsOf: u) { images.append((u.lastPathComponent, d)) }
                }
                return true
            }
            if let error { Text(error).foregroundStyle(.red).font(.callout) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Create") { create() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(20)
        .frame(width: 480)
        .onAppear {
            space = store.client.config.lastJiraSpace
            summaryFocused = true
        }
    }

    private func create() {
        busy = true
        error = nil
        let keysFound = !Self.keys(summary).isEmpty
        Task {
            do {
                try await store.create(summary: summary.trimmingCharacters(in: .whitespacesAndNewlines),
                                       jiraSpace: keysFound ? "" : space.trimmingCharacters(in: .whitespaces),
                                       node: node.isEmpty ? nil : node,
                                       images: images.map { ($0.name, $0.data) })
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}

struct AddLinkSheet: View {
    @Environment(AppStore.self) private var store
    @Environment(\.dismiss) private var dismiss
    let workID: String
    @State private var url = ""
    @State private var title = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Add a link").font(.title3.weight(.semibold))
            TextField("https://…", text: $url).textFieldStyle(.roundedBorder)
            TextField("Title (optional)", text: $title).textFieldStyle(.roundedBorder)
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Add") {
                    store.addLink(workID, url: url.trimmingCharacters(in: .whitespaces), title: title)
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(URL(string: url.trimmingCharacters(in: .whitespaces))?.scheme == nil)
            }
        }
        .padding(20)
        .frame(width: 420)
    }
}
