import AppKit
import Foundation

/// The update prompt: the daemon keeps the latest release it found in
/// latest-release.json, and when that is newer than the app, the app offers
/// `lasagna update`, then opens again on the new version.
enum UpdateCheck {
    /// A version's numbers ("v1.2.3" or "1.2.3"), or nil when it isn't one.
    static func parse(_ v: String) -> [Int]? {
        let s = v.hasPrefix("v") ? String(v.dropFirst()) : v
        let parts = s.split(separator: ".").map { Int($0) }
        guard parts.count == 3, parts.allSatisfy({ $0 != nil }) else { return nil }
        return parts.map { $0! }
    }

    /// Whether a is a newer version than b. A version that can't be read
    /// (a dev build) is never older.
    static func newer(_ a: String, than b: String) -> Bool {
        guard let x = parse(a), let y = parse(b) else { return false }
        return x.lexicographicallyPrecedes(y) == false && x != y
    }

    /// The newer release the daemon knows of, or nil.
    static func available(home: URL, appVersion: String) -> String? {
        struct Cache: Decodable { var tag: String }
        guard let data = try? Data(contentsOf: home.appendingPathComponent("latest-release.json")),
              let c = try? JSONDecoder().decode(Cache.self, from: data), newer(c.tag, than: appVersion) else { return nil }
        return c.tag
    }

    static var appVersion: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "dev"
    }

    /// Runs `lasagna update` and returns what it printed, throwing when it
    /// failed.
    static func runUpdate() async throws -> String {
        guard let bin = DaemonLauncher.binary() else {
            throw DaemonError.http(0, "Can't find the lasagna command to update with.")
        }
        return try await Task.detached {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: bin)
            p.arguments = ["update"]
            let pipe = Pipe()
            p.standardOutput = pipe
            p.standardError = pipe
            try p.run()
            let out = pipe.fileHandleForReading.readDataToEndOfFile()
            p.waitUntilExit()
            let text = String(decoding: out, as: UTF8.self)
            if p.terminationStatus != 0 { throw DaemonError.http(Int(p.terminationStatus), text) }
            return text
        }.value
    }
}
