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

    /// If an update is staged beside this app, hands over to it: see
    /// relaunch.
    static func finishStagedUpdate() {
        let bundle = Bundle.main.bundleURL
        guard bundle.pathExtension == "app",
              FileManager.default.fileExists(atPath: staged(beside: bundle).appendingPathComponent("Contents/Info.plist").path)
        else { return }
        relaunch()
    }

    /// Quits and opens the app again, after swapping in an update staged
    /// beside it, through a small script that waits for this app to quit.
    static func relaunch() {
        let bundle = Bundle.main.bundleURL
        guard bundle.pathExtension == "app" else { return }
        let script = """
        while kill -0 "$0" 2>/dev/null; do sleep 0.2; done
        if [ -f "$2/Contents/Info.plist" ]; then
            rm -rf "$1.old" && mv "$1" "$1.old" && mv "$2" "$1" && rm -rf "$1.old"
        fi
        open "$1"
        """
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = ["-c", script, String(ProcessInfo.processInfo.processIdentifier), bundle.path,
                       staged(beside: bundle).path]
        do {
            try p.run()
        } catch {
            return
        }
        NSApp.terminate(nil)
    }
}
