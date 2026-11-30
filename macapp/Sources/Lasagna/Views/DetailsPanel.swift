import SwiftUI

/// The work's details, right of the chat: tickets, repos, PRs by repo, docs
/// and attachments, and where it runs.
struct DetailsPanel: View {
    @Environment(AppStore.self) private var store
    let work: Work

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Theme.large + 2) {
                section("Tickets") {
                    if (work.tickets ?? []).isEmpty { none }
                    ForEach(work.tickets ?? [], id: \.key) { t in
                        Button { if let u = t.url { store.open(u) } } label: {
                            VStack(alignment: .leading, spacing: 1) {
                                HStack {
                                    Text(t.key).font(.callout.weight(.semibold))
                                    if let s = t.status, !s.isEmpty {
                                        Text(s).font(.caption2).padding(.horizontal, 5).padding(.vertical, 1)
                                            .background(.quaternary, in: Capsule())
                                    }
                                }
                                if let title = t.title, !title.isEmpty {
                                    Text(title).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                                }
                            }
                        }
                        .buttonStyle(.plain)
                        .disabled(t.url == nil)
                    }
                }
                section("Repos") {
                    if (work.repos ?? []).isEmpty { none }
                    ForEach(work.repos ?? [], id: \.name) { r in
                        VStack(alignment: .leading, spacing: 1) {
                            Text(r.name).font(.callout)
                            if let b = r.branch, !b.isEmpty {
                                Text(b).font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                                    .textSelection(.enabled)
                            }
                        }
                    }
                }
                section("Pull requests") {
                    let prs = work.allPRs
                    if prs.isEmpty { none }
                    ForEach(Self.byRepo(prs), id: \.repo) { group in
                        Text(group.repo).font(.caption).foregroundStyle(.secondary)
                        ForEach(group.prs, id: \.url) { p in
                            Button { store.open(p.url) } label: {
                                HStack(alignment: .firstTextBaseline, spacing: 5) {
                                    Text(Self.glyph(p)).foregroundStyle(Self.glyphColor(p))
                                    Text("#\(p.number)").font(.callout.monospacedDigit())
                                    Text(p.title ?? "").font(.callout).lineLimit(1)
                                }
                            }
                            .buttonStyle(.plain)
                            .contextMenu {
                                if work.linkedPrs?.contains(where: { $0.url == p.url }) == true {
                                    Button("Remove") {
                                        Task {
                                            do { _ = try await store.client.unlinkPR(work.id, url: p.url) } catch {
                                                store.error = error.localizedDescription
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                section("Docs") {
                    if (work.links ?? []).isEmpty && (work.attachments ?? []).isEmpty { none }
                    ForEach(work.links ?? [], id: \.n) { l in
                        Button { store.open(l.url) } label: {
                            Label(l.title?.isEmpty == false ? l.title! : l.url, systemImage: Self.linkIcon(l.kind))
                                .lineLimit(1)
                        }
                        .buttonStyle(.plain)
                        .help(l.url)
                        .contextMenu {
                            Button("Remove") { store.removeLink(work.id, l) }
                                .disabled(work.isOffline)
                        }
                    }
                    ForEach(work.attachments ?? [], id: \.n) { a in
                        Button { openAttachment(a) } label: {
                            Label(a.name, systemImage: "photo").lineLimit(1)
                        }
                        .buttonStyle(.plain)
                    }
                    Button("+ Link") { store.sheet = .addLink(work.id) }
                        .buttonStyle(.borderless)
                        .disabled(work.isOffline)
                }
                section("Run on") {
                    Text(work.isRemote ? (work.node ?? "") : "This Mac").font(.callout)
                }
                if let e = work.error, !e.isEmpty {
                    Text(e).font(.caption).foregroundStyle(.red).textSelection(.enabled)
                }
            }
            .padding(Theme.large)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(.background.secondary)
    }

    private var none: some View {
        Text("None yet").font(Theme.meta).foregroundStyle(.tertiary)
    }

    private func section(_ title: String, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title.uppercased()).font(Theme.sectionTitle).foregroundStyle(.secondary)
            content()
        }
    }

    private func openAttachment(_ a: Attachment) {
        if !work.isRemote, let f = work.folder, !f.isEmpty {
            NSWorkspace.shared.open(URL(fileURLWithPath: (f as NSString).appendingPathComponent(a.path)))
            return
        }
        Task {
            let req = store.client.request("GET", store.client.work(work.id) + "/attachments/\(a.n)")
            guard let data = try? await store.client.send(req) else { return }
            let url = FileManager.default.temporaryDirectory.appendingPathComponent(a.name)
            try? data.write(to: url)
            NSWorkspace.shared.open(url)
        }
    }

    static func byRepo(_ prs: [(repo: String, pr: PR)]) -> [(repo: String, prs: [PR])] {
        var order: [String] = []
        var by: [String: [PR]] = [:]
        for (r, p) in prs {
            if by[r] == nil { order.append(r) }
            by[r, default: []].append(p)
        }
        return order.map { ($0, by[$0]!) }
    }

    /// The work pane's glyphs: merged ◆, closed ✕, draft ◌, otherwise CI.
    static func glyph(_ p: PR) -> String {
        switch (p.state ?? "").uppercased() {
        case "MERGED": return "◆"
        case "CLOSED": return "✕"
        default: break
        }
        if p.draft == true { return "◌" }
        switch p.ci ?? "" {
        case "passing": return "✓"
        case "failing": return "✗"
        case "pending": return "●"
        default: return "·"
        }
    }

    static func glyphColor(_ p: PR) -> Color {
        switch glyph(p) {
        case "◆": return .purple
        case "✕", "◌", "·": return .gray
        case "✓": return .green
        case "✗": return .red
        default: return .orange
        }
    }

    static func linkIcon(_ kind: String?) -> String {
        switch kind {
        case "artifact": return "sparkles.rectangle.stack"
        case "wiki": return "book"
        case "doc": return "doc.text"
        default: return "link"
        }
    }
}
