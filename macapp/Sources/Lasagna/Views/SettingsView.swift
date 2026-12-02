import AppKit
import SwiftUI

/// ⌘,: the app's settings, and the daemon's web UI, machines and Jira.
struct SettingsView: View {
    var body: some View {
        TabView {
            GeneralSettings().tabItem { Label("General", systemImage: "gearshape") }
            WebSettings().tabItem { Label("Web", systemImage: "globe") }
            MachineSettings().tabItem { Label("Machines", systemImage: "desktopcomputer") }
            ProvidersSettings().tabItem { Label("Providers", systemImage: "cloud") }
            ModelsSettings().tabItem { Label("Models", systemImage: "cpu") }
            JiraSettings().tabItem { Label("Jira", systemImage: "ticket") }
        }
        .frame(width: 780, height: 560)
    }
}

struct GeneralSettings: View {
    @Environment(AppStore.self) private var store
    @State private var loginItem = LoginItem.isOn
    @State private var loginError: String?
    @State private var hotKeyTaken = false

    var body: some View {
        @Bindable var settings = store.settings
        Form {
            Section {
                Toggle("Open Lasagna at login", isOn: Binding(get: { loginItem }, set: { on in
                    do {
                        try LoginItem.set(on)
                        loginError = nil
                    } catch {
                        loginError = error.localizedDescription
                    }
                    loginItem = LoginItem.isOn
                }))
                if LoginItem.needsApproval {
                    Text("Allow it in System Settings → General → Login Items.").font(Theme.meta).foregroundStyle(.secondary)
                }
                if let loginError { Text(loginError).font(Theme.meta).foregroundStyle(.red) }
                Toggle("Start Lasagna's daemon when the app opens", isOn: $settings.startDaemon)
            }
            Section {
                LabeledContent("Bring Lasagna forward") {
                    HotKeyRecorder(combo: $settings.hotKey)
                        .onChange(of: settings.hotKey) { hotKeyTaken = !store.registerHotKey() }
                }
                if hotKeyTaken {
                    Text("Another app holds that shortcut; pick another.").font(Theme.meta).foregroundStyle(.red)
                }
            }
            Section("Notify me when") {
                ForEach(NoteKind.allCases) { k in
                    Toggle(k.title, isOn: Binding(get: { settings.notifies(k) }, set: { settings.notify[k] = $0 }))
                }
            }
        }
        .formStyle(.grouped)
    }
}

/// Records a shortcut: click, then press the keys.
struct HotKeyRecorder: View {
    @Binding var combo: HotKey.Combo
    @State private var recording = false
    @State private var monitor: Any?

    var body: some View {
        HStack(spacing: Theme.small) {
            Button(recording ? "Press the keys…" : combo.display) { recording ? stop() : start() }
                .frame(minWidth: 120)
            Button("Reset") { combo = .default }
                .disabled(combo == .default)
        }
        .onDisappear(perform: stop)
    }

    private func start() {
        recording = true
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
            if e.keyCode == 53 { // Escape
                stop()
            } else if let c = HotKey.Combo(event: e) {
                combo = c
                stop()
            }
            return nil
        }
    }

    private func stop() {
        recording = false
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }
}

struct WebSettings: View {
    @Environment(AppStore.self) private var store
    @State private var web: WebStatus?
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        Form {
            if let web {
                Toggle("Serve the web UI on the tailnet", isOn: Binding(get: { web.enabled }, set: set))
                    .disabled(busy)
                LabeledContent("Link") {
                    HStack {
                        Text(web.url).font(Theme.mono).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                        Button("Copy") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(web.url, forType: .string)
                        }
                        Button("Open") { store.open(web.url) }
                    }
                }
                Text("The link holds the daemon's token: keep it to your own devices.")
                    .font(Theme.meta).foregroundStyle(.secondary)
                if let e = web.error, !e.isEmpty { Text(e).font(Theme.meta).foregroundStyle(.red) }
            } else if error == nil {
                ProgressView()
            }
            if let error { Text(error).foregroundStyle(.red) }
        }
        .formStyle(.grouped)
        .task { await load() }
    }

    private func load() async {
        do {
            web = try await store.client.web()
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func set(_ on: Bool) {
        busy = true
        Task {
            do { web = try await store.client.setWeb(on) } catch { self.error = error.localizedDescription }
            busy = false
        }
    }
}

struct MachineSettings: View {
    @Environment(AppStore.self) private var store
    @State private var invite: NodeInvite?
    @State private var removing: Node?
    @State private var error: String?

    var body: some View {
        Form {
            Section("Joined to this Mac") {
                if store.nodes.isEmpty {
                    Text("No other machine has joined.").foregroundStyle(.secondary)
                }
                ForEach(store.nodes) { n in
                    HStack {
                        Circle().fill(n.connected ? Color.green : Color.secondary).frame(width: 8, height: 8)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(n.name)
                            Text(([n.connected ? "connected" : "offline", n.version] + (n.logins ?? []) + [n.warning])
                                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(Theme.meta).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button("Remove…") { removing = n }
                    }
                }
            }
            Section("Add a machine") {
                Button("Invite") { makeInvite() }
                if let invite {
                    Text("On the other machine, run:").font(Theme.meta)
                    HStack {
                        Text(invite.command).font(Theme.mono).textSelection(.enabled)
                        Spacer()
                        Button("Copy") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(invite.command, forType: .string)
                        }
                    }
                    if let w = invite.warning, !w.isEmpty { Text(w).font(Theme.meta).foregroundStyle(.orange) }
                }
            }
            if let error { Text(error).foregroundStyle(.red) }
        }
        .formStyle(.grouped)
        .task { await store.refreshSide() }
        .confirmationDialog("Remove \(removing?.name ?? "")?", isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } })) {
            Button("Remove", role: .destructive) {
                guard let n = removing else { return }
                Task {
                    do {
                        try await store.client.removeNode(n.id)
                        await store.refreshSide()
                    } catch {
                        self.error = error.localizedDescription
                    }
                }
            }
        } message: {
            Text("Its works leave this Mac's list, and it can no longer connect until it joins again.")
        }
    }

    private func makeInvite() {
        Task {
            do { invite = try await store.client.invite() } catch { self.error = error.localizedDescription }
        }
    }
}

struct JiraSettings: View {
    @Environment(AppStore.self) private var store

    var body: some View {
        let via = JiraConfig.via(home: store.client.config.home)
        Form {
            LabeledContent("Jira through", value: JiraConfig.describe(via))
            Text("`lasagna setup` finds this and keeps it in config.yaml. Run it again after connecting Claude's Atlassian connector or logging in to acli.")
                .font(Theme.meta).foregroundStyle(.secondary)
        }
        .formStyle(.grouped)
    }
}

/// jira.via from the daemon's config.yaml, read without a YAML library: the
/// file is Lasagna's own, with `via:` indented under `jira:`.
enum JiraConfig {
    /// "acli", "connector", "none", or nil when there is no config yet. A
    /// config from before setup looked means acli, as in the daemon.
    static func via(home: URL) -> String? {
        guard let text = try? String(contentsOf: home.appendingPathComponent("config.yaml"), encoding: .utf8) else { return nil }
        return via(yaml: text)
    }

    static func via(yaml: String) -> String {
        var inJira = false
        for line in yaml.split(separator: "\n", omittingEmptySubsequences: false) {
            let indented = line.first == " " || line.first == "\t"
            let t = line.trimmingCharacters(in: .whitespaces)
            if !indented { inJira = t == "jira:" }
            if inJira, indented, t.hasPrefix("via:") {
                let v = t.dropFirst(4).trimmingCharacters(in: CharacterSet(charactersIn: " \"'"))
                return v.isEmpty ? "acli" : v
            }
        }
        return "acli"
    }

    static func describe(_ via: String?) -> String {
        switch via {
        case "acli": return "acli (Lasagna reads and makes tickets)"
        case "connector": return "Claude's Atlassian connector (the agents do)"
        case "none": return "Not set up"
        case nil: return "Not set up: run lasagna setup"
        case let v?: return v
        }
    }
}
