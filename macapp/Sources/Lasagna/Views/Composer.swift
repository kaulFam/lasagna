import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// Where the user writes to the agent. Return sends, Shift-Return makes a
/// new line. A pasted or dropped image is uploaded to the work and its path
/// put in the message. Esc interrupts the agent.
struct Composer: View {
    @Environment(AppStore.self) private var store
    let work: Work
    /// A dialog is up: typing would go into it.
    let blocked: Bool
    @State private var text = ""
    @State private var uploading = false
    @State private var askInterrupt = false
    @AppStorage("interruptConfirmed") private var interruptConfirmed = false
    @FocusState private var focused: Bool

    var disabled: Bool { blocked || work.isOffline || work.status == Status.ended || work.status == Status.queued }

    var placeholder: String {
        if blocked { return "Waiting for your answer above" }
        if work.isOffline { return "\(work.node ?? "That machine") is offline" }
        if work.status == Status.ended { return "The agent ended. Resume it from the ⋯ menu." }
        if work.status == Status.queued { return "Queued: start it from the TUI's rail" }
        return "Message the agent"
    }

    var body: some View {
        HStack(alignment: .bottom, spacing: 8) {
            ZStack(alignment: .topLeading) {
                if text.isEmpty {
                    Text(placeholder)
                        .foregroundStyle(.tertiary)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 8)
                        .allowsHitTesting(false)
                }
                TextEditor(text: $text)
                    .font(.body)
                    .scrollContentBackground(.hidden)
                    .frame(minHeight: 22, maxHeight: 160)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.vertical, 6)
                    .focused($focused)
                    .disabled(disabled)
                    .onKeyPress(.return, phases: .down) { press in
                        if press.modifiers.contains(.shift) || press.modifiers.contains(.option) { return .ignored }
                        submit()
                        return .handled
                    }
                    .onKeyPress(.escape) {
                        interrupt()
                        return .handled
                    }
                    .onKeyPress(characters: ["v"], phases: .down) { press in
                        guard press.modifiers.contains(.command), let image = Self.pastedImage() else { return .ignored }
                        upload([(image.name, image.data)])
                        return .handled
                    }
            }
            .padding(.horizontal, 8)
            .background(.background, in: RoundedRectangle(cornerRadius: Theme.corner))
            .overlay(RoundedRectangle(cornerRadius: Theme.corner).strokeBorder(focused ? Color.accentColor.opacity(0.6) : Color.secondary.opacity(0.25)))
            .dropDestination(for: URL.self) { urls, _ in
                let files = urls.compactMap { u -> (String, Data)? in
                    guard let d = try? Data(contentsOf: u) else { return nil }
                    return (u.lastPathComponent, d)
                }
                upload(files)
                return !files.isEmpty
            }
            if uploading { ProgressView().controlSize(.small).padding(.bottom, 8) }
            Button("Send", action: submit)
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(disabled || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                .padding(.bottom, 6)
        }
        .padding(Theme.medium)
        .onAppear { focused = true }
        .confirmationDialog("Interrupt the agent?", isPresented: $askInterrupt) {
            Button("Interrupt") {
                interruptConfirmed = true
                store.interrupt()
            }
        } message: {
            Text("Esc stops what the agent is doing, as Esc does in the terminal.")
        }
    }

    private func submit() {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, !disabled else { return }
        store.send(t)
        text = ""
    }

    private func interrupt() {
        guard !work.isOffline else { return }
        if interruptConfirmed {
            store.interrupt()
        } else {
            askInterrupt = true
        }
    }

    private func upload(_ files: [(String, Data)]) {
        guard !files.isEmpty, !disabled else { return }
        uploading = true
        Task {
            for (name, data) in files {
                if let path = await store.attach(name: name, data: data) {
                    text += (text.isEmpty || text.hasSuffix(" ") || text.hasSuffix("\n") ? "" : " ") + path + " "
                }
            }
            uploading = false
        }
    }

    /// An image on the clipboard, as PNG.
    static func pastedImage() -> (name: String, data: Data)? {
        let pb = NSPasteboard.general
        if let url = (pb.readObjects(forClasses: [NSURL.self]) as? [URL])?.first,
           let type = UTType(filenameExtension: url.pathExtension), type.conforms(to: .image),
           let data = try? Data(contentsOf: url) {
            return (url.lastPathComponent, data)
        }
        if let data = pb.data(forType: .png) { return ("screenshot.png", data) }
        if let tiff = pb.data(forType: .tiff), let rep = NSBitmapImageRep(data: tiff),
           let png = rep.representation(using: .png, properties: [:]) {
            return ("screenshot.png", png)
        }
        return nil
    }
}
