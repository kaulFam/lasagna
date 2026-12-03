import AppKit
import SwiftUI

/// ⌘,: the app's settings, and the daemon's web UI, machines and Jira.
struct SettingsView: View {
    @AppStorage(SettingsTab.key) private var tab = SettingsTab.general

    var body: some View {
        TabView(selection: $tab) {
            GeneralSettings().tabItem { Label("General", systemImage: "gearshape") }.tag(SettingsTab.general)
            WebSettings().tabItem { Label("Web", systemImage: "globe") }.tag(SettingsTab.web)
            MachinesSettings().tabItem { Label("Machines", systemImage: "desktopcomputer") }.tag(SettingsTab.machines)
            ModelsSettings().tabItem { Label("Models", systemImage: "cpu") }.tag(SettingsTab.models)
            JiraSettings().tabItem { Label("Jira", systemImage: "ticket") }.tag(SettingsTab.jira)
        }
        .frame(width: 820, height: 600)
    }
}

/// The Settings tabs, remembered so ⇧⌘M can open Machines.
enum SettingsTab {
    static let key = "settingsTab"
    static let general = "general"
    static let web = "web"
    static let machines = "machines"
    static let models = "models"
    static let jira = "jira"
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
                Toggle("Serve the web UI to other devices", isOn: Binding(get: { web.enabled }, set: set))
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
                if let u = web.urlNetwork, !u.isEmpty {
                    Text("Open from your other devices: \(u). Make sure they can reach this machine.")
                        .font(Theme.meta).foregroundStyle(.secondary).textSelection(.enabled)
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
