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
        return "Ask anything. Paste or drop a screenshot to attach it."
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ZStack(alignment: .topLeading) {
                if text.isEmpty {
                    Text(placeholder)
                        .font(Theme.body)
                        .foregroundStyle(Palette.faint)
                        .padding(.leading, 5)
                        .padding(.top, 1)
                        .allowsHitTesting(false)
                }
                TextEditor(text: $text)
                    .font(Theme.body)
                    .foregroundStyle(Palette.text)
                    .scrollContentBackground(.hidden)
                    .frame(minHeight: 40, maxHeight: 180)
                    .fixedSize(horizontal: false, vertical: true)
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
            HStack(spacing: 8) {
                IconButton(symbol: "paperclip", help: "Attach an image (or paste or drop one)") { pickFiles() }
                    .disabled(disabled)
                if uploading {
                    ProgressView().controlSize(.small)
                    Text("Attaching…").font(Theme.meta).foregroundStyle(Palette.muted)
                }
                Spacer()
                HStack(spacing: 5) {
                    Circle().fill(agentColor).frame(width: 6, height: 6)
                    Text(agentLine)
                }
                .font(.system(size: 12))
                .foregroundStyle(Palette.muted)
                Button(action: submit) {
                    Image(systemName: "arrow.up")
                        .font(.system(size: 13, weight: .bold))
                        .foregroundStyle(canSend ? Palette.canvas : Palette.faint)
                        .frame(width: 30, height: 30)
                        .background(canSend ? Palette.text : Palette.raised, in: Circle())
                }
                .buttonStyle(.plain)
                .keyboardShortcut(.return, modifiers: .command)
                .disabled(!canSend)
                .help("Send (Return)")
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 14)
        .padding(.bottom, 10)
        .surface(Palette.card, radius: 18, stroke: focused ? Palette.input : Palette.border)
        .shadow(color: .black.opacity(0.06), radius: 1, y: 1)
        .opacity(disabled ? 0.7 : 1)
        .dropDestination(for: URL.self) { urls, _ in
            let files = urls.compactMap { u -> (String, Data)? in
                guard let d = try? Data(contentsOf: u) else { return nil }
                return (u.lastPathComponent, d)
            }
            upload(files)
            return !files.isEmpty
        }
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

    private var canSend: Bool {
        !disabled && !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    /// What the agent is doing, beside the send button.
    private var agentLine: String {
        if work.isOffline { return "Offline" }
        switch work.status {
        case Status.working, Status.starting: return "Claude is working"
        case Status.needsInput: return "Claude is waiting on you"
        case Status.ended: return "Agent ended"
        case Status.queued: return "Queued"
        default: return "Claude is ready"
        }
    }

    private var agentColor: Color {
        if work.isOffline || work.status == Status.ended { return Palette.faint }
        switch work.status {
        case Status.working, Status.starting: return Palette.primary
        case Status.needsInput: return Palette.warning
        default: return Palette.success
        }
    }

    /// Choose images to attach, as pasting or dropping would.
    private func pickFiles() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = [.image, .pdf]
        guard panel.runModal() == .OK else { return }
        upload(panel.urls.compactMap { u in (try? Data(contentsOf: u)).map { (u.lastPathComponent, $0) } })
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
