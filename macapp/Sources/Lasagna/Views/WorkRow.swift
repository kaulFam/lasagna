import SwiftUI

struct WorkRow: View {
    let work: Work
    var lastActive: Date?

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 4) {
                    ForEach(work.repos ?? [], id: \.name) { r in
                        Text(Self.initials(r.name))
                            .font(.system(size: 9, weight: .semibold, design: .monospaced))
                            .padding(.horizontal, 3)
                            .padding(.vertical, 1)
                            .background(.quaternary, in: RoundedRectangle(cornerRadius: 3))
                    }
                    Text(work.summary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                HStack(spacing: 6) {
                    Text(Self.secondLine(work))
                        .lineLimit(1)
                        .foregroundStyle(.secondary)
                    Spacer(minLength: 4)
                    Text(Self.age(work, last: lastActive))
                        .foregroundStyle(.tertiary)
                }
                .font(.caption)
            }
            StatusPill(work: work)
        }
        .padding(.vertical, 2)
    }

    /// A repo's two-letter badge: the initials of its name's words, or its
    /// first two letters.
    static func initials(_ name: String) -> String {
        let words = name.split { "-_. ".contains($0) }
        if words.count >= 2 {
            return String(words.prefix(2).compactMap(\.first)).uppercased()
        }
        return String(name.prefix(2)).uppercased()
    }

    static func secondLine(_ w: Work) -> String {
        if w.isRemote { return "⇢ \(w.node ?? "")" }
        if let t = w.tickets?.first { return t.key + (t.title.map { " · " + $0 } ?? "") }
        if let b = w.repos?.first?.branch, !b.isEmpty { return b }
        return w.statusDetail ?? ""
    }

    /// How long since the work last did something: what the app heard,
    /// or else when it was made.
    static func age(_ w: Work, last: Date? = nil, now: Date = Date()) -> String {
        let at = last?.timeIntervalSince1970 ?? TimeInterval(w.created ?? 0)
        guard at > 0 else { return "" }
        let s = Int(now.timeIntervalSince1970 - at)
        switch s {
        case ..<60: return "now"
        case ..<3600: return "\(s / 60)m"
        case ..<86400: return "\(s / 3600)h"
        default: return "\(s / 86400)d"
        }
    }
}

/// The status pill: amber when the work waits on the user, a spinner while
/// it works, green when done, red on an error, grey when offline.
struct StatusPill: View {
    let work: Work

    enum Kind: Equatable { case asked, working, done, error, offline, other }

    static func kind(_ w: Work) -> Kind {
        if w.isOffline { return .offline }
        if w.waitsOnUser { return .asked }
        if w.isWorking { return .working }
        if w.error != nil && !(w.error ?? "").isEmpty { return .error }
        if w.status == Status.ended { return .error }
        if w.status == Status.idle { return .done }
        return .other
    }

    var body: some View {
        switch Self.kind(work) {
        case .asked:
            pill(work.approvals?.isEmpty == false ? "Approval" : "Asked", .orange)
        case .working:
            ProgressView().controlSize(.mini)
        case .done:
            pill("Done", .green)
        case .error:
            pill(work.status == Status.ended ? "Ended" : "Error", .red)
                .help(work.error ?? "The agent ended")
        case .offline:
            pill("Offline", .gray)
        case .other:
            pill(work.status.capitalized, .secondary)
        }
    }

    private func pill(_ text: String, _ color: Color) -> some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
    }
}
