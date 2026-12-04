import AppKit
import Foundation

/// `lasagna update` doesn't replace the app while it runs: it leaves the new
/// one beside it, as .Lasagna-next.app (already checked), and the app swaps
/// it in through a helper that waits for it to quit: right away after
/// Install and Relaunch, or when it next starts.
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

    /// The helper: waits for the app ($0, a pid) to quit, swaps the staged
    /// app ($2) in for it ($1) in two renames, putting the old one back if
    /// the second fails, and opens it again. The app is always either the
    /// old one or the new one.
    static let swapScript = """
    while kill -0 "$0" 2>/dev/null; do sleep 0.2; done
    if [ -f "$2/Contents/Info.plist" ]; then
        rm -rf "$1.old"
        if mv "$1" "$1.old"; then
            if mv "$2" "$1"; then rm -rf "$1.old"; else mv "$1.old" "$1"; fi
        fi
    fi
    open "$1"
    """

    /// Quits and opens the app again, after swapping in an update staged
    /// beside it.
    static func relaunch() {
        let bundle = Bundle.main.bundleURL
        guard bundle.pathExtension == "app" else { return }
        let script = swapScript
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
