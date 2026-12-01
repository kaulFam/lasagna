import AppKit
import SwiftTerm
import SwiftUI

/// One frame of the agent's pane on GET /works/{id}/screen.
struct ScreenFrame: Codable, Equatable {
    var t: String?
    var cols: Int
    var rows: Int
    var lines: [String]
    var cx: Int
    var cy: Int
    var cursor: Bool
    var fitted: Bool?

    /// The escape sequences that draw the frame over the whole terminal,
    /// without scrolling: each line from the top, the rest cleared, then
    /// the cursor.
    var drawing: String {
        var s = "\u{1b}[?25l\u{1b}[H"
        for (i, l) in lines.enumerated() {
            s += "\u{1b}[0m" + l + "\u{1b}[0m\u{1b}[K"
            if i < lines.count - 1 { s += "\r\n" }
        }
        s += "\u{1b}[0m\u{1b}[J\u{1b}[\(cy + 1);\(cx + 1)H"
        if cursor { s += "\u{1b}[?25h" }
        return s
    }
}

/// The work's agent pane, live: frames down, keys up. While it shows, the
/// work's window is fitted to it through the screen stream's fit, and given
/// back (unfit, then the stream closed) when it hides, so the daemon's
/// viewer counting hands the window back to the TUI.
struct TerminalPane: View {
    @Environment(AppStore.self) private var store
    let work: Work
    @State private var ended: String?

    var body: some View {
        ZStack(alignment: .top) {
            if work.isOffline {
                EmptyNote(symbol: "wifi.slash", title: "\(work.node ?? "That machine") is offline",
                          detail: "Its terminal comes back when it reconnects.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                TerminalRepresentable(client: store.client, workID: work.id, ended: $ended)
                    .id(work.id)
                    .padding(10)
            }
            if let ended {
                Text(ended)
                    .font(.system(size: 12))
                    .foregroundStyle(Palette.text2)
                    .padding(.horizontal, 10)
                    .frame(height: 26)
                    .surface(Palette.raised, radius: 13)
                    .padding(10)
            }
        }
        .surface(Palette.card, radius: 14)
    }
}

struct TerminalRepresentable: NSViewRepresentable {
    /// The terminal sits on the same card as the rest of the app.
    static let background = NSColor(name: nil) { a in
        a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(hex: 0x111113) : NSColor(hex: 0xffffff)
    }
    static let foreground = NSColor(name: nil) { a in
        a.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(hex: 0xe4e4e7) : NSColor(hex: 0x18181b)
    }

    let client: DaemonClient
    let workID: String
    @Binding var ended: String?

    func makeCoordinator() -> ScreenStream {
        ScreenStream(client: client, workID: workID) { why in
            DispatchQueue.main.async { ended = why }
        }
    }

    func makeNSView(context: Context) -> SwiftTerm.TerminalView {
        let view = SwiftTerm.TerminalView(frame: NSRect(x: 0, y: 0, width: 640, height: 400))
        view.terminalDelegate = context.coordinator
        view.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
        // The window's own colours, so it reads in light and dark mode.
        view.nativeBackgroundColor = Self.background
        view.nativeForegroundColor = Self.foreground
        context.coordinator.attach(view)
        return view
    }

    func updateNSView(_ nsView: SwiftTerm.TerminalView, context: Context) {}

    static func dismantleNSView(_ nsView: SwiftTerm.TerminalView, coordinator: ScreenStream) {
        coordinator.close()
    }
}

/// The screen stream of one work, drawn into a SwiftTerm view.
final class ScreenStream: NSObject, TerminalViewDelegate, @unchecked Sendable {
    private let client: DaemonClient
    private let workID: String
    private let onEnd: (String?) -> Void
    private var task: URLSessionWebSocketTask?
    private weak var view: SwiftTerm.TerminalView?
    private var size: (cols: Int, rows: Int) = (0, 0)
    private var closed = false

    init(client: DaemonClient, workID: String, onEnd: @escaping (String?) -> Void) {
        self.client = client
        self.workID = workID
        self.onEnd = onEnd
    }

    func attach(_ view: SwiftTerm.TerminalView) {
        self.view = view
        let t = client.webSocket(client.work(workID) + "/screen")
        t.maximumMessageSize = 16 << 20
        task = t
        t.resume()
        // The view's size comes with its first layout, in sizeChanged.
        fit()
        receive()
    }

    private func receive() {
        task?.receive { [weak self] result in
            guard let self else { return }
            switch result {
            case .success(let msg):
                var data: Data?
                switch msg {
                case .string(let s): data = Data(s.utf8)
                case .data(let d): data = d
                @unknown default: break
                }
                if let data, let frame = try? JSONDecoder().decode(ScreenFrame.self, from: data) {
                    DispatchQueue.main.async { self.view?.feed(text: frame.drawing) }
                }
                self.receive()
            case .failure:
                if !self.closed {
                    let why = self.task?.closeReason.flatMap { String(data: $0, encoding: .utf8) }
                    self.onEnd(why?.isEmpty == false ? why : "The terminal stream ended")
                }
            }
        }
    }

    private func write(_ obj: [String: Any]) {
        guard let task, let data = try? JSONSerialization.data(withJSONObject: obj),
              let s = String(data: data, encoding: .utf8) else { return }
        task.send(.string(s)) { _ in }
    }

    private func fit() {
        guard size.cols >= 20, size.rows >= 5 else { return }
        write(["t": "fit", "cols": size.cols, "rows": size.rows])
    }

    /// Gives the window back and closes the stream.
    func close() {
        guard !closed else { return }
        closed = true
        write(["t": "unfit"])
        let t = task
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
            t?.cancel(with: .normalClosure, reason: nil)
        }
    }

    // MARK: TerminalViewDelegate

    func sizeChanged(source: SwiftTerm.TerminalView, newCols: Int, newRows: Int) {
        size = (newCols, newRows)
        fit()
    }

    func send(source: SwiftTerm.TerminalView, data: ArraySlice<UInt8>) {
        write(["t": "input", "data": String(decoding: Array(data), as: UTF8.self)])
    }

    func clipboardCopy(source: SwiftTerm.TerminalView, content: Data) {
        guard let s = String(data: content, encoding: .utf8) else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(s, forType: .string)
    }

    func clipboardRead(source: SwiftTerm.TerminalView) -> Data? {
        NSPasteboard.general.string(forType: .string).map { Data($0.utf8) }
    }

    func requestOpenLink(source: SwiftTerm.TerminalView, link: String, params: [String: String]) {
        if let u = URL(string: link) { NSWorkspace.shared.open(u) }
    }

    func setTerminalTitle(source: SwiftTerm.TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: SwiftTerm.TerminalView, directory: String?) {}
    func scrolled(source: SwiftTerm.TerminalView, position: Double) {}
    func bell(source: SwiftTerm.TerminalView) {}
    func iTermContent(source: SwiftTerm.TerminalView, content: ArraySlice<UInt8>) {}
    func rangeChanged(source: SwiftTerm.TerminalView, startY: Int, endY: Int) {}
}
