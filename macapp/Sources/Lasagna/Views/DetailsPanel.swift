import SwiftUI

/// The work's details, right of the chat: tickets, repos, PRs by repo, docs
/// and attachments, and where it runs.
struct DetailsPanel: View {
    @Environment(AppStore.self) private var store
    let work: Work

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                if !(work.tickets ?? []).isEmpty {
                section("Tickets") {
                    ForEach(work.tickets ?? [], id: \.key) { t in
                        Button { if let u = t.url { store.open(u) } } label: {
                            VStack(alignment: .leading, spacing: 1) {
                                HStack {
                                    Image(systemName: "ticket").font(.system(size: 11)).foregroundStyle(Palette.muted)
                                    Text(t.key).font(.system(size: 13, weight: .semibold))
                                    Spacer()
                                    if let s = t.status, !s.isEmpty {
                                        Text(s).font(.system(size: 11, weight: .medium)).foregroundStyle(Palette.muted)
                                            .padding(.horizontal, 7).frame(height: 18)
                                            .background(Palette.raised, in: Capsule())
                                    }
                                }
                                if let title = t.title, !title.isEmpty {
                                    Text(title).font(.system(size: 12)).foregroundStyle(Palette.muted).lineLimit(2)
                                        .padding(.leading, 19)
                                }
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
                }
                section("Repos") {
                    if (work.repos ?? []).isEmpty { none }
                    ForEach(work.repos ?? [], id: \.name) { r in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 7) {
                                RepoBadge(name: r.name)
                                Text(r.name).font(.system(size: 13, weight: .medium))
                            }
                            if let b = r.branch, !b.isEmpty {
                                HStack(spacing: 5) {
                                    Image(systemName: "arrow.triangle.branch").font(.system(size: 10))
                                    Text(b).font(Theme.mono).textSelection(.enabled).lineLimit(1).truncationMode(.middle)
                                }
                                .foregroundStyle(Palette.muted)
                                .padding(.leading, 23)
                            }
                        }
                    }
                }
                if !work.allPRs.isEmpty {
                section("Pull requests") {
                    let prs = work.allPRs
                    ForEach(Self.byRepo(prs), id: \.repo) { group in
                        Text(group.repo).font(.system(size: 11, weight: .medium)).foregroundStyle(Palette.faint)
                        ForEach(group.prs, id: \.url) { p in
                            Button { store.open(p.url) } label: {
                                HStack(alignment: .firstTextBaseline, spacing: 7) {
                                    Text(Self.glyph(p)).foregroundStyle(Self.glyphColor(p)).frame(width: 12)
                                    Text("#\(p.number)").font(.system(size: 13, weight: .medium).monospacedDigit())
                                    Text(p.title ?? "").foregroundStyle(Palette.text2).lineLimit(1)
                                    Spacer(minLength: 0)
                                }
                                .contentShape(Rectangle())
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
                }
                section("Docs") {
                    if (work.links ?? []).isEmpty && (work.attachments ?? []).isEmpty { none }
                    ForEach(work.links ?? [], id: \.n) { l in
                        Button { store.open(l.url) } label: {
                            HStack(spacing: 7) {
                                Image(systemName: Self.linkIcon(l.kind)).font(.system(size: 11)).foregroundStyle(Palette.muted).frame(width: 12)
                                Text(l.title?.isEmpty == false ? l.title! : l.url).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            .contentShape(Rectangle())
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
                            HStack(spacing: 7) {
                                Image(systemName: "photo").font(.system(size: 11)).foregroundStyle(Palette.muted).frame(width: 12)
                                Text(a.name).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    Button { store.sheet = .addLink(work.id) } label: {
                        HStack(spacing: 7) {
                            Image(systemName: "plus").font(.system(size: 11, weight: .semibold)).frame(width: 12)
                            Text("Add link")
                        }
                        .foregroundStyle(Palette.muted)
                    }
                    .buttonStyle(.plain)
                    .disabled(work.isOffline)
                }
                section("Run on") {
                    HStack(spacing: 7) {
                        Image(systemName: work.isRemote ? "desktopcomputer" : "laptopcomputer")
                            .font(.system(size: 11)).foregroundStyle(work.isRemote ? Palette.node : Palette.muted).frame(width: 12)
                        Text(work.isRemote ? (work.node ?? "") : "This Mac")
                    }
                }
                if let b = work.buildBox {
                    section("Builds run on") {
                        VStack(alignment: .leading, spacing: 6) {
                            HStack(spacing: 7) {
                                Image(systemName: "server.rack")
                                    .font(.system(size: 11)).foregroundStyle(Palette.primary).frame(width: 12)
                                Text(b.title)
                            }
                            let ports = store.buildBoxes.first { $0.cloud?.id == b.id }?.cloud?.sync?.ports ?? []
                            ForEach(ports, id: \.remote) { p in
                                Button {
                                    store.open("http://localhost:\(p.local)")
                                } label: {
                                    Text(verbatim: "localhost:\(p.local)")
                                        .font(.system(size: 12, design: .monospaced)).foregroundStyle(Palette.primary)
                                }
                                .buttonStyle(.plain)
                                .help("Port \(String(p.remote)) on the box")
                            }
                        }
                    }
                }
                if let e = work.error, !e.isEmpty {
                    Text(e).font(.system(size: 12)).foregroundStyle(Palette.danger).textSelection(.enabled)
                }
            }
            .padding(.horizontal, 14)
            .padding(.top, 8)
            .padding(.bottom, 16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollIndicators(.never)
        .padding(.top, Theme.topBar - 8)
        .background(Palette.canvas)
        .overlay(alignment: .leading) { Rectangle().fill(Palette.border).frame(width: 1) }
    }

    private var none: some View {
        Text("None yet").font(.system(size: 13)).foregroundStyle(Palette.faint)
    }

    /// A titled group: its label, then its rows on one card.
    private func section(_ title: String, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            SectionLabel(text: title).padding(.leading, 4)
            VStack(alignment: .leading, spacing: 9) {
                content()
            }
            .font(.system(size: 13))
            .foregroundStyle(Palette.text)
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .surface(Palette.card, radius: 12)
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
        case "◆": return Palette.merged
        case "✕", "◌", "·": return Palette.faint
        case "✓": return Palette.success
        case "✗": return Palette.danger
        default: return Palette.warning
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
