import AppKit
import SwiftUI

/// A command Lasagna sent to a work's build box: `lasagna box exec --work
/// <id> -- '<command>'`, the way its guard rewrites heavy commands.
enum BoxCommand {
    static let prefix = "lasagna box exec "

    /// The command inside a routed one, or nil for a command that ran here.
    static func inner(_ command: String) -> String? {
        guard command.hasPrefix(prefix), let sep = command.range(of: " -- ") else { return nil }
        let rest = String(command[sep.upperBound...]).trimmingCharacters(in: .whitespaces)
        return unquote(rest)
    }

    /// Undoes the guard's single quoting: 'a'\''b' is a'b. Anything else is
    /// shown as it is.
    static func unquote(_ s: String) -> String {
        guard s.count >= 2, s.hasPrefix("'"), s.hasSuffix("'") else { return s }
        let body = String(s.dropFirst().dropLast())
        let parts = body.components(separatedBy: #"'\''"#)
        if parts.contains(where: { $0.contains("'") }) { return s }
        return parts.joined(separator: "'")
    }
}

private struct BuildBoxNameKey: EnvironmentKey {
    static let defaultValue: String? = nil
}

extension EnvironmentValues {
    /// The build box of the work whose chat is shown, for the "on <box>"
    /// badge on commands that ran there.
    var buildBoxName: String? {
        get { self[BuildBoxNameKey.self] }
        set { self[BuildBoxNameKey.self] = newValue }
    }
}

/// "on crispy-rigatoni": a command ran on the work's build box.
struct OnBoxBadge: View {
    let name: String?

    var body: some View {
        HStack(spacing: 3) {
            Image(systemName: "server.rack").font(.system(size: 9, weight: .medium))
            Text("on " + ((name ?? "").isEmpty ? "build box" : name!))
        }
        .font(.system(size: 11, weight: .medium))
        .foregroundStyle(Palette.primary)
        .padding(.horizontal, 6)
        .frame(height: 18)
        .background(Palette.primary.opacity(0.12), in: Capsule())
        .fixedSize()
    }
}

/// The work header's "Builds" chip: where the work's heavy commands run,
/// switchable any time, with the ports forwarded from its box.
struct BuildsChip: View {
    @Environment(AppStore.self) private var store
    let work: Work

    var body: some View {
        let boxes = store.buildBoxes
        let current = work.buildBox.flatMap { b in boxes.first { $0.cloud?.id == b.id } }
        let ports = current?.cloud?.sync?.ports ?? []
        Menu {
            Section("Builds run on") {
                Toggle(isOn: Binding(get: { work.buildBox == nil }, set: { if $0 { store.setBuildBox(work.id, nil) } })) {
                    Label("This Mac", systemImage: "laptopcomputer")
                }
                ForEach(boxes) { m in
                    Toggle(isOn: Binding(get: { work.buildBox?.id == m.cloud?.id },
                                         set: { if $0 { store.setBuildBox(work.id, m) } })) {
                        Label(m.name, systemImage: "server.rack")
                    }
                }
            }
            if !ports.isEmpty {
                Section("Forwarded from \(current?.name ?? "the box")") {
                    ForEach(ports, id: \.remote) { p in
                        Button(String("localhost:\(p.local)") + (p.local == p.remote ? "" : String("  (box :\(p.remote))"))) {
                            store.open("http://localhost:\(p.local)")
                        }
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: work.buildBox == nil ? "laptopcomputer" : "server.rack")
                    .font(.system(size: 10, weight: .medium))
                Text(work.buildBox.map { "Builds: " + $0.title } ?? "Builds: This Mac")
                if !ports.isEmpty {
                    Text("· \(ports.count) port\(ports.count == 1 ? "" : "s")").foregroundStyle(Palette.muted)
                }
            }
            .font(.system(size: 12, weight: .medium))
            .foregroundStyle(work.buildBox == nil ? Palette.muted : Palette.primary)
            .padding(.horizontal, 7)
            .frame(height: 20)
            .background((work.buildBox == nil ? Palette.raised : Palette.primary.opacity(0.12)), in: Capsule())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .help("Where this work's builds and tests run")
    }
}

/// New work's "Builds run on": this Mac or one of the build boxes.
struct BuildsRunOnPicker: View {
    let boxes: [Machine]
    @Binding var chosen: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            SectionLabel(text: "Builds run on")
            HStack(spacing: 6) {
                Chip(title: "This Mac", symbol: "laptopcomputer", on: chosen.isEmpty) { chosen = "" }
                ForEach(boxes) { m in
                    Chip(title: m.name, symbol: "server.rack", on: chosen == m.cloud?.id) { chosen = m.cloud?.id ?? "" }
                }
            }
            Text(chosen.isEmpty ? "Claude runs everything here."
                 : "Claude stays here; builds and tests run on the box, which wakes when needed.")
                .font(.system(size: 11)).foregroundStyle(Palette.faint)
        }
    }
}

/// A build box's detail: the works building on it, each sync session's
/// health, and the ports forwarded from it.
struct BoxSyncSection: View {
    @Environment(AppStore.self) private var store
    let sync: BoxSync

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let works = sync.works, !works.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    heading("Works building here" + ((sync.busy ?? 0) > 0 ? " · \(sync.busy!) running" : ""))
                    ForEach(works, id: \.self) { id in
                        Button {
                            store.select(id)
                        } label: {
                            HStack(spacing: 6) {
                                if let r = store.work(id)?.repoNames.first { RepoBadge(name: r) }
                                Text(store.work(id)?.summary ?? id).lineLimit(1)
                                Spacer()
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .font(.system(size: 12)).foregroundStyle(Palette.text2)
                    }
                }
            }
            if let health = sync.health, !health.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    heading("Sync")
                    ForEach(health, id: \.name) { h in
                        HStack(spacing: 6) {
                            Circle().fill(Self.color(h)).frame(width: 6, height: 6)
                            Text(Self.repo(h.name)).foregroundStyle(Palette.text2)
                            Text(Self.state(h)).foregroundStyle(Palette.muted).lineLimit(1)
                        }
                        .font(.system(size: 12))
                    }
                }
            }
            if let ports = sync.ports, !ports.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    heading("Forwarded ports")
                    HStack(spacing: 6) {
                        ForEach(ports, id: \.remote) { p in
                            Button(String("localhost:\(p.local)")) { store.open("http://localhost:\(p.local)") }
                                .buttonStyle(.plain)
                                .font(.system(size: 12, design: .monospaced))
                                .foregroundStyle(Palette.primary)
                                .padding(.horizontal, 7).frame(height: 20)
                                .background(Palette.raised, in: Capsule())
                                .help("Port \(String(p.remote)) on the box")
                        }
                    }
                }
            }
        }
    }

    private func heading(_ s: String) -> some View {
        Text(s).font(.system(size: 11, weight: .semibold)).foregroundStyle(Palette.muted)
    }

    /// "web" from "lasagna-w-cac8-web".
    static func repo(_ session: String) -> String {
        let parts = session.split(separator: "-")
        return parts.count >= 4 ? parts.dropFirst(3).joined(separator: "-") : session
    }

    static func state(_ h: SyncHealth) -> String {
        if let e = h.error, !e.isEmpty { return e }
        if h.paused == true { return "Paused" }
        let c = h.conflicts ?? 0
        return h.status + (c > 0 ? " · \(c) conflict\(c == 1 ? "" : "s") (this Mac's copy kept)" : "")
    }

    static func color(_ h: SyncHealth) -> Color {
        if !(h.error ?? "").isEmpty { return Palette.danger }
        if h.paused == true { return Palette.faint }
        if (h.conflicts ?? 0) > 0 { return Palette.warning }
        return Palette.success
    }
}
