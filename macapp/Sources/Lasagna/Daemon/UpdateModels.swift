import Foundation

/// GET /updates: this Mac's version, the newest one on its channel, and
/// what to show about it.
struct UpdateStatus: Codable, Hashable {
    var current: String
    /// The newest release on the channel when it is newer than current.
    var latest: String?
    var name: String?
    /// The release's notes, in Markdown.
    var notes: String?
    var url: String?
    var prerelease: Bool?
    var published: String?
    /// When the releases were last looked up (Unix seconds), and why that
    /// failed.
    var checked: Int64?
    var checkError: String?
    /// The window should open by itself for latest: once per version.
    var prompt: Bool?
    /// The one-line notices show latest (it wasn't skipped).
    var notice: Bool?
    var skipped: String?
    var snoozedUntil: Int64?
    /// Latest, downloaded and checked: a restart installs it.
    var staged: String?
    var downloading: Bool?
    /// The version the last update replaced, kept to go back to.
    var previous: String?
    var settings: UpdateSettings

    var isStaged: Bool { staged != nil && staged == latest }
    var checkedAt: Date? { checked.map { Date(timeIntervalSince1970: TimeInterval($0)) } }
}

/// Settings > General > Updates. Unset fields are left as they are.
struct UpdateSettings: Codable, Hashable {
    var autoCheck: Bool?
    var autoInstall: Bool?
    var channel: String?

    static let stable = "stable"
    static let beta = "beta"
}

/// One line of `lasagna update --json`.
struct UpdateEvent: Codable, Hashable {
    var stage: String
    var version: String?
    var done: Int64?
    var total: Int64?
    var message: String?
    var error: String?
}

extension DaemonClient {
    func updates() async throws -> UpdateStatus { try await get("/updates") }
    func setUpdates(_ s: UpdateSettings) async throws -> UpdateStatus { try await call("PUT", "/updates", s) }
    func checkUpdates() async throws -> UpdateStatus { try await call("POST", "/updates/check", [String: String]()) }
    func answerUpdate(_ action: String, version: String) async throws -> UpdateStatus {
        try await call("POST", "/updates/answer", ["action": action, "version": version])
    }
}
