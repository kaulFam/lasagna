import AppKit
import Foundation

/// `lasagna update` doesn't replace the app while it runs: it leaves the new
/// one beside it, as .Lasagna-next.app, and the app swaps it in when it next
/// starts.
enum Updater {
    static let stagedName = ".Lasagna-next.app"

    static func staged(beside bundle: URL) -> URL {
        bundle.deletingLastPathComponent().appendingPathComponent(stagedName)
    }

    /// If an update is staged beside this app, hands over to a small script
    /// that waits for this app to quit, swaps the new one in and opens it,
    /// and quits.
    static func finishStagedUpdate() {
        let bundle = Bundle.main.bundleURL
        guard bundle.pathExtension == "app" else { return }
        let next = staged(beside: bundle)
        guard FileManager.default.fileExists(atPath: next.appendingPathComponent("Contents/Info.plist").path) else { return }
        let script = """
        while kill -0 "$0" 2>/dev/null; do sleep 0.2; done
        rm -rf "$1.old" && mv "$1" "$1.old" && mv "$2" "$1" && rm -rf "$1.old"
        open "$1"
        """
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = ["-c", script, String(ProcessInfo.processInfo.processIdentifier), bundle.path, next.path]
        do {
            try p.run()
        } catch {
            return
        }
        NSApp.terminate(nil)
    }
}
