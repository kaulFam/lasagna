import AppKit
import SwiftUI

/// What it takes to set up each CLI helpers use, as their docs give it.
enum HelperSetup {
    struct Step: Hashable {
        var label: String
        var command: String
    }

    struct Guide: Hashable {
        var what: String
        var steps: [Step]
        var docs: String
    }

    static func guide(_ name: String) -> Guide? {
        switch name {
        case "brigade":
            return Guide(what: "Runs a task on another model in its own CLI and hands back the reply.",
                         steps: [Step(label: "Install", command: "mise use -g github:sddamico/brigade")],
                         docs: "https://github.com/sddamico/brigade")
        case "codex":
            return Guide(what: "OpenAI's CLI, for sol, astra and terra.",
                         steps: [Step(label: "Install", command: "npm install -g @openai/codex"),
                                 Step(label: "Log in", command: "codex login")],
                         docs: "https://github.com/openai/codex")
        case "agy":
            return Guide(what: "Google's Antigravity CLI, for neon, hydrogen, carbon and argon.",
                         steps: [], docs: "https://antigravity.google")
        default:
            return nil
        }
    }

    /// A tool's state in words.
    static func state(_ t: HelperTool) -> String {
        guard t.installed else { return "Not installed" }
        switch t.loggedIn {
        case true?: return "Installed, logged in"
        case false?: return "Installed, not logged in"
        case nil: return "Installed"
        }
    }

    static func ok(_ t: HelperTool) -> Bool { t.installed && t.loggedIn != false }
}

/// Settings > Models: what helpers need and whether this Mac has it, who
/// does what in brigade's roster, and which helpers works may use.
struct ModelsSettings: View {
    @Environment(AppStore.self) private var store
    /// Set by previews and the snapshot test; the tab then asks nothing.
    var preview: Helpers?
    @State private var helpers: Helpers?
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        Form {
            if let h = helpers ?? preview {
                Section {
                    ForEach(h.tools, id: \.name) { t in ToolRow(tool: t) }
                    HStack {
                        Text("Claude leads each work and hands tasks to these models through brigade.")
                            .font(Theme.meta).foregroundStyle(.secondary)
                        Spacer()
                        Button("Check again") { Task { await load() } }
                            .disabled(preview != nil)
                    }
                } header: {
                    Text("Set up")
                }
                Section("Who does what") {
                    if h.tool("brigade")?.installed != true {
                        Text("Install brigade to see its helpers.").foregroundStyle(.secondary)
                    } else if h.roster.isEmpty {
                        Text(h.error ?? "brigade lists no helpers.").foregroundStyle(.secondary)
                    } else {
                        RosterTable(roster: h.roster)
                    }
                }
                Section("Use") {
                    Toggle("Works use helpers by default", isOn: Binding(get: { h.enabled }, set: { save(enabled: $0, allowed: h.allowed ?? []) }))
                        .disabled(busy || preview != nil)
                    ForEach(h.roster) { a in
                        Toggle(a.name, isOn: Binding(get: { Self.allowed(a.name, h.allowed) },
                                                     set: { save(enabled: h.enabled, allowed: Self.toggle(a.name, $0, h)) }))
                            .disabled(busy || !h.enabled || preview != nil)
                    }
                    Text("A new work can turn them off for itself in New work.")
                        .font(Theme.meta).foregroundStyle(.secondary)
                }
            } else if error == nil {
                ProgressView()
            }
            if let error { Text(error).foregroundStyle(.red) }
        }
        .formStyle(.grouped)
        .task { if preview == nil { await load() } }
    }

    /// Whether a helper is allowed: an empty list allows all.
    static func allowed(_ name: String, _ list: [String]?) -> Bool {
        let l = list ?? []
        return l.isEmpty || l.contains(name)
    }

    /// The allowed list after one helper is switched; all on is empty.
    static func toggle(_ name: String, _ on: Bool, _ h: Helpers) -> [String] {
        var set = Set((h.allowed ?? []).isEmpty ? h.roster.map(\.name) : h.allowed ?? [])
        if on { set.insert(name) } else { set.remove(name) }
        return set.count == h.roster.count ? [] : set.sorted()
    }

    private func load() async {
        do {
            helpers = try await store.client.helpers()
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func save(enabled: Bool, allowed: [String]) {
        busy = true
        Task {
            do { helpers = try await store.client.setHelpers(enabled: enabled, allowed: allowed) } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}

/// One CLI: whether it is ready, and the commands to install and log in.
struct ToolRow: View {
    let tool: HelperTool

    var body: some View {
        let guide = HelperSetup.guide(tool.name)
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: HelperSetup.ok(tool) ? "checkmark.circle.fill" : "circle.dashed")
                    .foregroundStyle(HelperSetup.ok(tool) ? Palette.success : Palette.faint)
                Text(tool.title).fontWeight(.semibold)
                Spacer()
                Text(HelperSetup.state(tool)).font(Theme.meta)
                    .foregroundStyle(HelperSetup.ok(tool) ? Color.secondary : Palette.warning)
            }
            if let guide {
                Text(guide.what).font(Theme.meta).foregroundStyle(.secondary)
                if !HelperSetup.ok(tool) {
                    ForEach(guide.steps, id: \.self) { step in
                        HStack(spacing: 8) {
                            Text(step.label).font(Theme.meta).foregroundStyle(.secondary).frame(width: 44, alignment: .leading)
                            Text(step.command).font(Theme.mono).textSelection(.enabled).lineLimit(1)
                            Spacer()
                            Button("Copy") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(step.command, forType: .string)
                            }
                            .controlSize(.small)
                        }
                    }
                    if let url = URL(string: guide.docs) {
                        SwiftUI.Link(guide.steps.isEmpty ? "How to install it" : "Its docs", destination: url).font(Theme.meta)
                    }
                }
            }
        }
        .padding(.vertical, 2)
    }
}

/// brigade's roster: each helper, the CLI and model it runs on, what it's
/// best for, and whether it could take a run now.
struct RosterTable: View {
    let roster: [HelperAgent]

    var body: some View {
        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 8) {
            GridRow {
                ForEach(["Helper", "Runs in", "Model", "Best for", "Now"], id: \.self) {
                    Text($0).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                }
            }
            ForEach(roster) { a in
                GridRow {
                    Text(a.name).fontWeight(.medium)
                    Text(a.product ?? HelperRunGroup.harness(a.harness) ?? "").foregroundStyle(.secondary)
                    Text(a.model ?? "").font(Theme.mono).foregroundStyle(.secondary).lineLimit(1)
                    Text(a.bestFor ?? a.description ?? "").foregroundStyle(.secondary).lineLimit(2)
                    HStack(spacing: 5) {
                        Circle().fill(a.free ? Palette.success : Palette.warning).frame(width: 6, height: 6)
                        Text(a.free ? "Free" : ToolName.state(a.state))
                    }
                    .foregroundStyle(.secondary)
                }
                .font(.system(size: 12))
            }
        }
    }
}
