import XCTest
@testable import Lasagna

/// Pop-out work windows: what is reopened at launch, a work never open in
/// two places, and what the main window shows when a pop-out closes.
@MainActor
final class WorkWindowTests: XCTestCase {
    private func defaults() throws -> UserDefaults {
        let name = "lasagna-work-windows-\(UUID().uuidString)"
        let d = try XCTUnwrap(UserDefaults(suiteName: name))
        addTeardownBlock { d.removePersistentDomain(forName: name) }
        return d
    }

    private func store() throws -> AppStore {
        let s = SampleData.store(selected: "w-324c")
        let d = try defaults()
        s.savedWindows = SavedWorkWindows(defaults: d)
        s.drafts = Drafts(defaults: d)
        s.restoredWorkWindows = true
        return s
    }

    func testRestoreSkipsGoneWorksAndMovesFramesOnScreen() throws {
        let s = try store()
        var completed = SampleData.works[0]
        completed.status = Status.completed
        s.state.works = [completed] + SampleData.works.dropFirst()
        let screen = CGRect(x: 0, y: 0, width: 1440, height: 875)
        let offScreen = CGRect(x: 4000, y: 2000, width: 900, height: 700)
        let onScreen = CGRect(x: 100, y: 100, width: 800, height: 600)
        s.savedWindows.save([
            SavedWorkWindow(work: "w-324c", frame: offScreen, details: true),
            SavedWorkWindow(work: "w-gone", frame: onScreen, details: false),
            SavedWorkWindow(work: completed.id, frame: onScreen, details: false),
            SavedWorkWindow(work: "w-cac8", frame: onScreen, details: false),
        ])
        var opened: [String] = []
        s.openWorkWindow = { opened.append($0) }

        s.restoreWorkWindows(screens: [screen])

        XCTAssertEqual(s.popouts, ["w-324c", "w-cac8"])
        XCTAssertEqual(opened, ["w-324c", "w-cac8"])
        let moved = try XCTUnwrap(s.popoutFrames["w-324c"])
        XCTAssertTrue(screen.contains(moved), "\(moved)")
        XCTAssertEqual(moved.size, offScreen.size)
        XCTAssertEqual(s.popoutFrames["w-cac8"], onScreen)
        XCTAssertTrue(s.popoutPane("w-324c").showDetails)
        XCTAssertFalse(s.popoutPane("w-cac8").showDetails)
        // The main window moved off the work that popped out.
        XCTAssertNotEqual(s.selectedID, "w-324c")
        // What is kept now is what is open.
        XCTAssertEqual(s.savedWindows.load().map(\.work), ["w-324c", "w-cac8"])
    }

    func testAWorkIsNeverInTwoPlaces() throws {
        let s = try store()
        let order = s.works.map(\.id)
        let next = order[try XCTUnwrap(order.firstIndex(of: "w-324c")) + 1]

        s.popOut("w-324c")
        s.popOut("w-324c")

        XCTAssertEqual(s.popouts, ["w-324c"])
        // The main window shows the next work down instead.
        XCTAssertEqual(s.selectedID, next)
        // Picking it (sidebar, ⌘K, a notification) brings its window
        // forward rather than showing it in the main window.
        s.select("w-324c")
        XCTAssertEqual(s.selectedID, next)
        for _ in order { s.selectNext(1); XCTAssertNotEqual(s.selectedID, "w-324c") }
        // Its sheets show in its own window.
        XCTAssertEqual(s.sheetHost(.complete("w-324c")), "w-324c")
        XCTAssertNil(s.sheetHost(.newWork))
    }

    func testClosingAPopoutSelectsItUnlessTheMainWindowIsBeingTypedIn() throws {
        let s = try store()
        s.popOut("w-324c")
        s.workWindowClosed("w-324c")
        XCTAssertEqual(s.popouts, [])
        XCTAssertEqual(s.selectedID, "w-324c")

        s.popOut("w-324c")
        let typing = try XCTUnwrap(s.selectedID)
        s.drafts.set(typing, "half a thought")
        s.workWindowClosed("w-324c")
        XCTAssertEqual(s.popouts, [])
        XCTAssertEqual(s.selectedID, typing)

        // ↙ always moves it back and selects it.
        s.popOut("w-cac8")
        s.popIn("w-cac8")
        XCTAssertEqual(s.selectedID, "w-cac8")
        XCTAssertFalse(s.isPoppedOut("w-cac8"))
    }
}
