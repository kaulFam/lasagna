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
                         steps: [Step(label: "Install", command: "mise use -g github:sddamico/brigade@latest")],
                         docs: "https://github.com/sddamico/brigade")
        case "codex":
            return Guide(what: "OpenAI's CLI, for sol, astra and terra.",
                         steps: [Step(label: "Install", command: "brew install --cask codex"),
                                 Step(label: "Sign in", command: "codex login")],
                         docs: "https://github.com/openai/codex")
        case "agy":
            return Guide(what: "Google's Antigravity CLI, for neon, hydrogen and carbon.",
                         steps: [Step(label: "Install", command: "brew install --cask antigravity-cli"),
                                 Step(label: "Sign in", command: "agy login")],
                         docs: "https://antigravity.google/product/antigravity-cli")
        default:
            return nil
        }
    }

    /// The steps still to do: installing only while it isn't installed (or
    /// brigade is too old), signing in only once it is.
    static func todo(_ t: HelperTool) -> [Step] {
        guard let g = guide(t.name) else { return [] }
        if !t.installed || t.outdated == true { return g.steps.filter { $0.label == "Install" } }
        return g.steps.filter { $0.label != "Install" }
    }

    /// A tool's state in words.
    static func state(_ t: HelperTool) -> String {
        guard t.installed else { return "Not installed" }
        if t.outdated == true { return "Version \(t.version ?? "?") is too old: update it" }
        if t.name == "brigade" { return t.version.map { "Installed, \($0)" } ?? "Installed" }
        switch t.loggedIn {
        case true?: return "Signed in"
        case false?: return "Not signed in"
        case nil: return "Installed, sign-in not checked"
        }
    }

    /// Ready to use: brigade installed and new enough; a model CLI
    /// installed and known to be signed in.
    static func ok(_ t: HelperTool) -> Bool {
        guard t.installed, t.outdated != true else { return false }
        return t.name == "brigade" || t.loggedIn == true
    }

    /// Whether the row should warn (yellow): missing, old or logged out,
    /// as opposed to a login Lasagna can't check (grey).
    static func warn(_ t: HelperTool) -> Bool {
        !t.installed || t.outdated == true || t.loggedIn == false
    }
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
                    Toggle(isOn: Binding(get: { h.enabled }, set: { save(enabled: $0, allowed: h.allowed ?? []) })) {
                        VStack(alignment: .leading, spacing: 3) {
                            Text("Let Claude hand tasks to other models")
                            Text("Claude stays in charge of each work, and can ask the models switched on below for help: a second opinion, a review, some research. You can still turn this off for one work when you create it.")
                                .font(Theme.meta).foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .disabled(busy || preview != nil || h.tool("brigade")?.installed != true)
                    if h.tool("brigade")?.installed != true {
                        Text("Install brigade (below) to see the models.").foregroundStyle(.secondary)
                    } else if h.roster.isEmpty {
                        Text(h.error ?? "brigade lists no models.").foregroundStyle(.secondary)
                    } else {
                        RosterTable(roster: h.roster, enabled: h.enabled && !busy && preview == nil,
                                    allowed: { Self.allowed($0, h.allowed) },
                                    setAllowed: { name, on in save(enabled: h.enabled, allowed: Self.toggle(name, on, h)) })
                    }
                } header: {
                    Text("Models")
                } footer: {
                    Text("Cost is brigade's rough estimate per task.").font(Theme.meta).foregroundStyle(.secondary)
                }
                Section {
                    ForEach(h.tools, id: \.name) { t in ToolRow(tool: t) }
                    HStack {
                        Spacer()
                        Button("Check again") { Task { await load() } }
                            .disabled(preview != nil)
                    }
                } header: {
                    Text("What this needs")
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
                Image(systemName: HelperSetup.ok(tool) ? "checkmark.circle.fill" : HelperSetup.warn(tool) ? "exclamationmark.circle" : "questionmark.circle")
                    .foregroundStyle(HelperSetup.ok(tool) ? Palette.success : HelperSetup.warn(tool) ? Palette.warning : Palette.faint)
                Text(tool.title).fontWeight(.semibold)
                Spacer()
                Text(HelperSetup.state(tool)).font(Theme.meta)
                    .foregroundStyle(HelperSetup.warn(tool) ? Palette.warning : Color.secondary)
            }
            if let guide {
                Text(guide.what).font(Theme.meta).foregroundStyle(.secondary)
                if !HelperSetup.ok(tool) {
                    ForEach(HelperSetup.todo(tool), id: \.self) { step in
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
                        SwiftUI.Link("Its docs", destination: url).font(Theme.meta)
                    }
                }
            }
        }
        .padding(.vertical, 2)
    }
}

/// The models Claude can hand tasks to, one row each: whether Claude may
/// use it, which model and where it runs, what it's good for, whether it
/// could take a task now, and its rough cost.
struct RosterTable: View {
    let roster: [HelperAgent]
    var enabled = true
    var allowed: (String) -> Bool = { _ in true }
    var setAllowed: (String, Bool) -> Void = { _, _ in }

    var body: some View {
        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 10) {
            GridRow {
                ForEach(["Use", "Model", "Good for", "Status", "Cost"], id: \.self) {
                    Text($0).font(.system(size: 11, weight: .semibold)).foregroundStyle(.secondary)
                }
            }
            ForEach(roster) { a in
                GridRow(alignment: .firstTextBaseline) {
                    Toggle("", isOn: Binding(get: { allowed(a.name) }, set: { setAllowed(a.name, $0) }))
                        .labelsHidden()
                        .toggleStyle(.switch)
                        .controlSize(.mini)
                        .disabled(!enabled)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(a.name).fontWeight(.medium)
                        Text([a.product ?? HelperRunGroup.harness(a.harness), a.model].compactMap { $0 }.joined(separator: " · "))
                            .font(.system(size: 11)).foregroundStyle(.secondary).lineLimit(1)
                    }
                    Text(a.bestFor ?? a.description ?? "").foregroundStyle(.secondary).lineLimit(2)
                    HStack(spacing: 5) {
                        Circle().fill(HelperStatus.color(a)).frame(width: 6, height: 6)
                        Text(HelperStatus.label(a))
                    }
                    .foregroundStyle(.secondary)
                    .help(a.detail ?? "")
                    Text(HelperStatus.cost(a)).font(Theme.mono).foregroundStyle(.secondary)
                }
                .font(.system(size: 12))
            }
        }
    }
}

/// A helper's status as the roster shows it: whether a run could start
/// now, or what stands in the way, with brigade's cost estimate.
enum HelperStatus {
    static func label(_ a: HelperAgent) -> String {
        switch a.status {
        case "ready"?: return a.detail.map { "Ready · \($0)" } ?? "Ready"
        case "busy"?: return "Busy"
        case "limited"?: return a.detail.map { "Limited · \($0)" } ?? "Limited"
        case "not_installed"?: return "Not installed"
        case "not_signed_in"?: return "Not signed in"
        default: return a.free ? "Ready" : ToolName.state(a.state)
        }
    }

    static func color(_ a: HelperAgent) -> Color {
        switch a.status ?? (a.free ? "ready" : "limited") {
        case "ready": return Palette.success
        case "busy", "limited", "not_signed_in": return Palette.warning
        default: return Palette.faint
        }
    }

    /// "$1.01/task", or a dash when brigade has no estimate.
    static func cost(_ a: HelperAgent) -> String {
        guard let c = a.costPerTask, c > 0 else { return "–" }
        return String(format: "$%.2f/task", c)
    }
}

/// One model Claude can call on: its name, where it runs and on which
/// model, what it's good at, whether it could take a task now and its
/// cost, and whether Claude may use it.
struct HelperRow: View {
    let agent: HelperAgent
    @Binding var allowed: Bool

    var body: some View {
        Toggle(isOn: $allowed) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(agent.name).fontWeight(.semibold)
                    Text([agent.product ?? HelperRunGroup.harness(agent.harness), agent.model].compactMap { $0 }.joined(separator: " · "))
                        .font(Theme.meta).foregroundStyle(.secondary)
                }
                if let best = agent.bestFor ?? agent.description {
                    Text("Good for " + best).font(Theme.meta).foregroundStyle(.secondary)
                }
                HStack(spacing: 5) {
                    Circle().fill(HelperStatus.color(agent)).frame(width: 6, height: 6)
                    Text(HelperStatus.label(agent))
                    if HelperStatus.cost(agent) != "–" {
                        Text("· about " + HelperStatus.cost(agent)).foregroundStyle(.secondary)
                    }
                }
                .font(Theme.meta)
            }
        }
    }
}
