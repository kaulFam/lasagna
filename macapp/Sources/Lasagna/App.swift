import AppKit
import SwiftUI

@main
struct LasagnaApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate
    @State private var store = AppStore()

    var body: some Scene {
        Window("Lasagna", id: "main") {
            RootView()
                .environment(store)
                .frame(minWidth: 900, minHeight: 560)
                .onAppear { store.launch() }
        }
        .commands { LasagnaCommands(store: store) }

        Settings {
            SettingsView()
                .environment(store)
        }

        MenuBarExtra {
            MenuBarContent()
                .environment(store)
        } label: {
            MenuBarLabel(count: store.waiting.count)
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // Run as a regular app with a Dock icon and menu bar even when
        // started straight from the binary.
        NSApp.setActivationPolicy(.regular)
        NSApp.activate(ignoringOtherApps: true)
        Updater.finishStagedUpdate()
    }

    // The menu bar item stays when the window is closed.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

struct LasagnaCommands: Commands {
    let store: AppStore

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Work…") { store.sheet = .newWork }
                .keyboardShortcut("n")
        }
        CommandMenu("Work") {
            Button(store.showTerminal ? "Show Chat" : "Show Terminal") { store.showTerminal.toggle() }
                .keyboardShortcut("t")
                .disabled(store.selected == nil)
            Button("Edit Summary") { store.editingSummary = true }
                .keyboardShortcut("e")
                .disabled(store.selected == nil || store.selected?.isOffline == true)
            Button("Add Link…") { if let id = store.selectedID { store.sheet = .addLink(id) } }
                .keyboardShortcut("l")
                .disabled(store.selected == nil || store.selected?.isOffline == true)
            Button("Complete…") { if let id = store.selectedID { store.sheet = .complete(id) } }
                .keyboardShortcut(.delete, modifiers: .command)
                .disabled(store.selected == nil || store.selected?.isOffline == true)
            Divider()
            Button("Previous Work") { store.selectNext(-1) }
                .keyboardShortcut("[")
            Button("Next Work") { store.selectNext(1) }
                .keyboardShortcut("]")
            ForEach(1..<10) { n in
                Button("Work \(n)") { store.selectIndex(n - 1) }
                    .keyboardShortcut(KeyEquivalent(Character(String(n))))
            }
            Divider()
            Button("Find") { NotificationCenter.default.post(name: .focusSearch, object: nil) }
                .keyboardShortcut("k")
            Button("History") { store.sheet = .history }
        }
        CommandGroup(after: .sidebar) {
            Button(store.showDetails ? "Hide Details" : "Show Details") { store.showDetails.toggle() }
                .keyboardShortcut("0", modifiers: [.command, .option])
        }
    }
}

extension Notification.Name {
    static let focusSearch = Notification.Name("LasagnaFocusSearch")
}

struct RootView: View {
    @Environment(AppStore.self) private var store
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        @Bindable var store = store
        VStack(spacing: 0) {
            if let v = store.updateAvailable {
                UpdateBanner(version: v)
            }
            content
        }
        .onAppear { store.openMainWindow = { openWindow(id: "main") } }
        .sheet(item: $store.sheet) { kind in
            switch kind {
            case .newWork: NewWorkSheet()
            case .complete(let id): CompleteSheet(workID: id)
            case .history: HistoryView()
            case .addLink(let id): AddLinkSheet(workID: id)
            }
        }
    }

    @ViewBuilder private var content: some View {
        Group {
            if store.daemonDown {
                OfflineView()
            } else {
                NavigationSplitView {
                    Sidebar()
                        .navigationSplitViewColumnWidth(280)
                } detail: {
                    HStack(spacing: 0) {
                        if let w = store.selected {
                            WorkView(work: w)
                                .id(w.id)
                            if store.showDetails {
                                Divider()
                                DetailsPanel(work: w)
                                    .frame(width: 260)
                            }
                        } else {
                            ContentUnavailableView("No work", systemImage: "square.stack.3d.up",
                                                   description: Text("Make one with ⌘N."))
                        }
                    }
                }
            }
        }
    }
}

/// "Lasagna vX is out · Update", while a newer release is known.
struct UpdateBanner: View {
    @Environment(AppStore.self) private var store
    let version: String

    var body: some View {
        HStack(spacing: Theme.small) {
            Image(systemName: "arrow.down.circle.fill").foregroundStyle(.tint)
            Text("Lasagna \(version) is out")
            Spacer()
            if store.updating {
                ProgressView().controlSize(.small)
                Text("Updating…").foregroundStyle(.secondary)
            } else {
                Button("Update") { store.installUpdate() }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
            }
        }
        .font(.callout)
        .padding(.horizontal, Theme.large)
        .padding(.vertical, Theme.small)
        .background(.tint.opacity(0.1))
    }
}

/// The full-window state while the daemon can't be reached.
struct OfflineView: View {
    @Environment(AppStore.self) private var store

    var body: some View {
        VStack(spacing: 14) {
            Image(systemName: "bolt.horizontal.circle")
                .font(.system(size: 44))
                .foregroundStyle(.secondary)
            Text("Lasagna isn't running")
                .font(.title2.weight(.semibold))
            Text("The app talks to the Lasagna daemon on this Mac. Start it, or run `lasagna` in a terminal.")
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 380)
            HStack {
                Button("Start") { store.startDaemon() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(store.startingDaemon)
                Button("Retry") { store.retry() }
            }
            if store.startingDaemon {
                ProgressView().controlSize(.small)
            } else if case .connecting = store.connection {
                Text("Trying again…").font(.caption).foregroundStyle(.secondary)
            }
            if let e = store.error {
                Text(e).font(.caption).foregroundStyle(.red)
            }
        }
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
