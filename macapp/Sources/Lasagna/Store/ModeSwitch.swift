import Foundation

/// Claude Code's permission modes as the app shows them, and stepping
/// between them with Shift+Tab.
enum ModeSwitch {
    /// The most presses a change makes before giving up: one more than
    /// the modes there are.
    static let maxPresses = 6

    /// The modes the menu offers, in Shift+Tab's order.
    static let offered = [PermissionMode.normal, PermissionMode.acceptEdits, PermissionMode.plan, PermissionMode.auto]

    static func label(_ mode: String?) -> String {
        switch mode {
        case PermissionMode.normal: return "Default"
        case PermissionMode.acceptEdits: return "Accept edits"
        case PermissionMode.plan: return "Plan"
        case PermissionMode.auto: return "Auto"
        case PermissionMode.bypass: return "Bypass"
        default: return "Mode"
        }
    }

    static func symbol(_ mode: String?) -> String {
        switch mode {
        case PermissionMode.acceptEdits: return "chevron.right.2"
        case PermissionMode.plan: return "pause"
        case PermissionMode.auto, PermissionMode.bypass: return "bolt"
        default: return "hand.raised"
        }
    }

    /// Reads the mode until it moves off `from`, for up to about a second:
    /// the screen takes a moment to redraw after a key.
    static func settle(from: String, poll: UInt64 = 150_000_000, tries: Int = 8,
                       read: () async throws -> String) async throws -> String {
        var now = from
        for _ in 0..<tries {
            try await Task.sleep(nanoseconds: poll)
            now = try await read()
            if now != from && !now.isEmpty { return now }
        }
        return now
    }
}

/// Claude models as the app shows them, and the aliases /model takes.
enum ModelName {
    static let aliases: [(alias: String, label: String)] = [
        ("opus", "Opus"), ("sonnet", "Sonnet"), ("haiku", "Haiku"), ("default", "Default"),
    ]

    /// "claude-opus-5-5" reads "Opus 5.5"; a date at its end is dropped.
    static func short(_ model: String?) -> String {
        guard var m = model, !m.isEmpty else { return "Model" }
        if let r = m.range(of: "[") { m = String(m[..<r.lowerBound]) }
        var parts = m.split(separator: "-").map(String.init)
        if parts.first == "claude" { parts.removeFirst() }
        if let last = parts.last, last.count == 8, Int(last) != nil { parts.removeLast() }
        guard let family = parts.first else { return model ?? "Model" }
        let version = parts.dropFirst().filter { Int($0) != nil }.joined(separator: ".")
        return family.prefix(1).uppercased() + family.dropFirst() + (version.isEmpty ? "" : " " + version)
    }
}
