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
                .onAppear {
                    delegate.store = store
                    store.launch()
                }
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 1360, height: 860)
        .commands { LasagnaCommands(store: store) }

        Settings {
            SettingsView()
                .environment(store)
        }

        Window("Software Update", id: "update") {
            UpdateWindow()
                .environment(store)
                .onDisappear { store.updates.windowClosed() }
        }
        .windowResizability(.contentSize)
        .windowStyle(.titleBar)
        .defaultPosition(.center)

        Window("About Lasagna", id: "about") {
            AboutView()
                .environment(store)
        }
        .windowResizability(.contentSize)
        .defaultPosition(.center)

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

    /// Set by the window when it first appears.
    weak var store: AppStore?

    /// Clicking the app in the Dock or opening it again from Finder brings
    /// the window back after it was closed.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows {
            MainActor.assumeIsolated { store?.openMainWindow?() }
        }
        return true
    }
}

struct LasagnaCommands: Commands {
    let store: AppStore

    var body: some Commands {
        CommandGroup(replacing: .appInfo) {
            AppMenuItems(store: store)
        }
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
            // ⌥⌘ rather than ⌘ alone: ⌘↑ and ⌘↓ (and ⌥↑ and ⌥↓) move the
            // cursor in the composer. ⌘[ and ⌘] still work too.
            Button("Previous Work") { store.selectNext(-1) }
                .keyboardShortcut(.upArrow, modifiers: [.command, .option])
            Button("Next Work") { store.selectNext(1) }
                .keyboardShortcut(.downArrow, modifiers: [.command, .option])
            ForEach(1..<10) { n in
                Button("Work \(n)") { store.selectIndex(n - 1) }
                    .keyboardShortcut(KeyEquivalent(Character(String(n))))
            }
            Divider()
            Button("Go to Work…") { store.showSwitcher = true }
                .keyboardShortcut("k")
            Button("Search Works") { NotificationCenter.default.post(name: .focusSearch, object: nil) }
                .keyboardShortcut("f")
            Button("History") { store.sheet = .history }
            Button("Workflows") { store.openWorkflows() }
            Button("Teammates") { store.openTeammates() }
            Button("Machines") { store.showMachines() }
                .keyboardShortcut("m", modifiers: [.command, .shift])
        }
        CommandGroup(after: .sidebar) {
            Button(store.sidebarCollapsed ? "Show Sidebar" : "Hide Sidebar") { store.toggleSidebar() }
                .keyboardShortcut("s", modifiers: [.command, .control])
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
    @Environment(\.dismissWindow) private var dismissWindow
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        @Bindable var store = store
        VStack(spacing: 0) {
            content
        }
        .overlay {
            if store.showSwitcher && !store.daemonDown {
                QuickSwitcher()
            }
        }
        .background {
            // ⌘[ and ⌘], the older keys for the previous and next work.
            Group {
                Button("") { store.selectNext(-1) }.keyboardShortcut("[")
                Button("") { store.selectNext(1) }.keyboardShortcut("]")
            }
            .opacity(0)
            .accessibilityHidden(true)
        }
        .background(Palette.canvas)
        .ignoresSafeArea(.container, edges: .top)
        .onAppear {
            store.openMainWindow = { openWindow(id: "main") }
            store.openSettingsWindow = { openSettings() }
            store.updates.openWindow = {
                openWindow(id: "update")
                NSApp.activate(ignoringOtherApps: true)
            }
            store.updates.closeWindow = { dismissWindow(id: "update") }
        }
        .sheet(item: $store.sheet) { kind in
            switch kind {
            case .newWork: NewWorkSheet()
            case .complete(let id): CompleteSheet(workID: id)
            case .history: HistoryView()
            case .addLink(let id): AddLinkSheet(workID: id)
            case .diff(let id): DiffSheet(workID: id)
            case .ship(let id): ShipSheet(workID: id)
            case .move(let id, let machine): MoveSheet(workID: id, machine: machine)
            }
        }
    }

    @ViewBuilder private var content: some View {
        @Bindable var store = store
        if store.daemonDown {
            OfflineView()
        } else {
            HStack(spacing: 0) {
                Sidebar()
                    .frame(width: store.sidebarWidth)
                    .frame(width: store.sidebarCollapsed ? 0 : store.sidebarWidth, alignment: .trailing)
                    .clipped()
                    .allowsHitTesting(!store.sidebarCollapsed)
                    .accessibilityHidden(store.sidebarCollapsed)
                if !store.sidebarCollapsed {
                    ResizeHandle(width: $store.sidebarWidth, pane: .sidebar, direction: 1)
                }
                if store.showTeammates {
                    TeammatesPage()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .overlay(alignment: .topLeading) { ShowSidebarButton() }
                } else if store.showWorkflows {
                    WorkflowsPage()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .overlay(alignment: .topLeading) { ShowSidebarButton() }
                } else if let w = store.selected {
                    WorkView(work: w)
                        .id(w.id)
                    if store.showDetails {
                        ResizeHandle(width: $store.detailsWidth, pane: .details, direction: -1)
                        DetailsPanel(work: w)
                            .frame(width: store.detailsWidth)
                    }
                } else {
                    EmptyNote(symbol: "square.stack.3d.up", title: "No work open",
                              detail: "Pick one on the left, or start one with ⌘N.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .background(Palette.canvas)
            .animation(.easeInOut(duration: 0.22), value: store.sidebarCollapsed)
            .overlay(alignment: .top) {
                if store.reconnecting {
                    ConnectionBanner()
                        .padding(.top, Theme.topBar + 6)
                        .transition(.move(edge: .top).combined(with: .opacity))
                }
            }
            .animation(.easeOut(duration: 0.2), value: store.reconnecting)
        }
    }
}

/// The full-window state while the daemon can't be reached.
struct OfflineView: View {
    @Environment(AppStore.self) private var store

    var body: some View {
        VStack(spacing: 14) {
            LasagnaMark().scaleEffect(2.2).padding(.bottom, 10)
            Text("Lasagna isn't running")
                .font(.ui(size: 20, weight: .semibold))
                .foregroundStyle(Palette.text)
            Text("The app talks to the Lasagna daemon on this Mac. Start it, or run `lasagna` in a terminal.")
                .font(.ui(size: 13))
                .foregroundStyle(Palette.muted)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 380)
            HStack {
                Button("Start Lasagna") { store.startDaemon() }
                    .buttonStyle(LasagnaButton(kind: .primary))
                    .keyboardShortcut(.defaultAction)
                    .disabled(store.startingDaemon)
                Button("Retry") { store.retry() }
                    .buttonStyle(LasagnaButton())
            }
            if store.startingDaemon {
                ProgressView().controlSize(.small)
            } else if case .connecting = store.connection {
                Text("Trying again…").font(.caption).foregroundStyle(.secondary)
            }
            if let e = store.error {
                Text(e).font(.caption).foregroundStyle(Palette.danger)
            }
        }
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
