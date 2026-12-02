import AppKit
import SwiftUI
import XCTest
@testable import Lasagna

/// Renders the app's main views with SampleData to PNG files, light and
/// dark, so their look can be checked without opening the app. The window
/// is drawn offscreen and never shown. Set LASAGNA_SNAPSHOTS to a folder to
/// keep the images; without it the test only checks the views render.
@MainActor
final class SnapshotTests: XCTestCase {
    private var folder: URL? {
        ProcessInfo.processInfo.environment["LASAGNA_SNAPSHOTS"].map { URL(fileURLWithPath: $0) }
    }

    func testRenderMainWindow() throws {
        _ = NSApplication.shared
        let cases: [(String, AppStore)] = [
            ("chat", SampleData.store()),
            ("permission", SampleData.store(prompt: SampleData.permission)),
            ("question", SampleData.store(prompt: SampleData.question)),
            ("live-progress", SampleData.store(selected: "mini:w-92fa")),
            ("asking", SampleData.store(selected: "w-1a2b")),
        ]
        let down = SampleData.store()
        down.daemonDown = true
        let sheets: [(String, AnyView, CGSize)] = [
            ("offline", AnyView(RootView().environment(down)), CGSize(width: 1100, height: 700)),
            ("new-work", AnyView(NewWorkSheet().environment(SampleData.store())), CGSize(width: 520, height: 420)),
            ("history-empty", AnyView(HistoryView().environment(SampleData.store())), CGSize(width: 600, height: 520)),
            ("machines", AnyView(MachinesSheet(live: false).environment(SampleData.store())), CGSize(width: 640, height: 820)),
            ("new-machine-where-setup", AnyView(MachinesSheet(live: false, wizard: NewMachineDraft(), wizardRepos: SampleData.repoNames)
                .environment(SampleData.store(providers: SampleData.providersEmpty))), CGSize(width: 640, height: 620)),
            ("new-machine-repos", AnyView(MachinesSheet(live: false, wizard: SampleData.draft(.repos), wizardRepos: SampleData.repoNames)
                .environment(SampleData.store())), CGSize(width: 640, height: 620)),
            ("new-machine-needs", AnyView(MachinesSheet(live: false, wizard: SampleData.draft(.needs), wizardRepos: SampleData.repoNames)
                .environment(SampleData.store())), CGSize(width: 640, height: 620)),
            ("new-machine-size", AnyView(MachinesSheet(live: false, wizard: SampleData.draft(.size), wizardRepos: SampleData.repoNames)
                .environment(SampleData.store())), CGSize(width: 640, height: 620)),
            ("new-machine-review", AnyView(MachinesSheet(live: false, wizard: SampleData.draft(.review), wizardRepos: SampleData.repoNames)
                .environment(SampleData.store())), CGSize(width: 640, height: 620)),
            ("cloud-cards", AnyView(VStack(spacing: 10) {
                ForEach(SampleData.machines.filter { $0.cloud != nil }) { m in CloudMachineCard(machine: m, box: m.cloud!) }
                CloudMachineCard(machine: Machine(name: "broken-box", online: true), box: CloudBox(
                    id: "sb-3", provider: "daytona", state: "running", phase: "failed", vcpu: 2, memoryGib: 4, diskGib: 20,
                    repos: ["web"], pricePerHour: 0.17, costSoFar: 0, error: "the install stopped with exit code 100",
                    logTail: "==> base packages\nE: Unable to locate package nope"))
            }.padding(20).background(Palette.card).environment(SampleData.store())), CGSize(width: 640, height: 600)),
            ("providers-empty", AnyView(ProvidersSettings(live: false).environment(SampleData.store(providers: SampleData.providersEmpty))),
             CGSize(width: 780, height: 420)),
            ("providers-connected", AnyView(ProvidersSettings(live: false).environment(SampleData.store())), CGSize(width: 780, height: 420)),
            ("new-work-room", AnyView(NewWorkSheet().environment(SampleData.store())), CGSize(width: 520, height: 470)),
            ("slash-menu", AnyView(VStack {
                Spacer()
                Composer(work: SampleData.works[1], blocked: false, draft: "/re")
            }
            .padding(24)
            .background(Palette.canvas)
            .environment(SampleData.store())), CGSize(width: 760, height: 560)),
            ("changes-card", AnyView(VStack(alignment: .leading, spacing: 18) {
                ToolGroup(item: SampleData.chat[7], open: true)
                ChatItemView(item: SampleData.chat[8], work: SampleData.works[1])
                ChangesCard(changes: StoreState.turnChanges(SampleData.chat)["c9"] ?? [], work: SampleData.works[1], open: true)
                Spacer()
            }
            .padding(24)
            .background(Palette.canvas)
            .environment(SampleData.store())), CGSize(width: 760, height: 560)),
            ("subagent", AnyView(VStack(alignment: .leading, spacing: 18) {
                ToolGroup(item: SampleData.liveChat[1])
                ToolGroup(item: SampleData.liveChat[3])
                ToolGroup(item: SampleData.liveChat[3], open: true)
                WorkingLine(since: Date().addingTimeInterval(-568))
                Spacer()
            }
            .padding(24)
            .background(Palette.canvas)
            .environment(SampleData.store(selected: "mini:w-92fa"))), CGSize(width: 760, height: 560)),
            ("composer-chips", AnyView(VStack {
                Spacer()
                Composer(work: SampleData.works[1], blocked: false)
            }
            .padding(24)
            .background(Palette.canvas)
            .environment(SampleData.store())), CGSize(width: 760, height: 220)),
            ("diff", AnyView(DiffSheet(workID: "w-324c").environment(SampleData.store())), CGSize(width: 1100, height: 720)),
            ("ship", AnyView(ShipSheet(workID: "w-cac8").environment(SampleData.store())), CGSize(width: 520, height: 560)),
            ("models-settings", AnyView(ModelsSettings(preview: SampleData.helpers, previewSelection: "codex").environment(SampleData.store())),
             CGSize(width: 780, height: 560)),
            ("models-settings-missing", AnyView(ModelsSettings(preview: SampleData.helpers, previewSelection: "agy").environment(SampleData.store())),
             CGSize(width: 780, height: 560)),
            ("helper-run", AnyView(VStack(alignment: .leading, spacing: 18) {
                ToolGroup(item: SampleData.helperChat)
                Spacer()
            }
            .padding(24)
            .background(Palette.canvas)
            .environment(SampleData.store())), CGSize(width: 760, height: 420)),
            ("new-work-helpers", AnyView(NewWorkSheet(previewHelpers: SampleData.helpers).environment(SampleData.store())),
             CGSize(width: 520, height: 540)),
        ]
        for (name, view, size) in sheets {
            for dark in [true, false] {
                let png = try render(view, size: size, dark: dark)
                if let folder {
                    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                    try png.write(to: folder.appendingPathComponent("\(name)-\(dark ? "dark" : "light").png"))
                }
            }
        }
        for (name, store) in cases {
            for dark in [true, false] {
                let png = try render(RootView().environment(store), size: CGSize(width: 1440, height: 900), dark: dark)
                XCTAssertGreaterThan(png.count, 10_000, name)
                if let folder {
                    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                    try png.write(to: folder.appendingPathComponent("\(name)-\(dark ? "dark" : "light").png"))
                }
            }
        }
    }

    private func render(_ view: some View, size: CGSize, dark: Bool) throws -> Data {
        let host = NSHostingView(rootView: view.frame(width: size.width, height: size.height))
        host.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        let window = NSWindow(contentRect: CGRect(origin: .zero, size: size),
                              styleMask: [.titled, .fullSizeContentView], backing: .buffered, defer: false)
        window.titlebarAppearsTransparent = true
        window.appearance = host.appearance
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        // Let SwiftUI lay out, load fonts and settle lists.
        for _ in 0..<5 { RunLoop.main.run(until: Date().addingTimeInterval(0.1)) }
        host.layoutSubtreeIfNeeded()
        let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        return try XCTUnwrap(rep.representation(using: .png, properties: [:]))
    }
}
