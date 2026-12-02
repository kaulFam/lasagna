import XCTest
@testable import Lasagna

final class MachinesTests: XCTestCase {
    func testDecodeMachines() throws {
        let json = """
        [{"name":"laptop","version":"v0.3.0","this":true,"online":true,"stats":{"name":"laptop","os":"darwin/arm64",
          "cores":12,"load1":4.2,"load5":3.8,"mem_total":38654705664,"mem_used":31138512896,"mem_pressure":"normal",
          "disk_free":440234147840,"disk_total":1067299864576,"battery":{"on_battery":true,"percent":64},
          "works":5,"working":2,"waiting":1,"agents":3,"agent_mem":3221225472,"room":2,"room_reason":"memory 81% used"}},
         {"name":"studio","version":"v0.2.1","online":false,"last_seen":1796000000}]
        """
        let m = try JSON.decoder.decode([Machine].self, from: Data(json.utf8))
        XCTAssertEqual(m.count, 2)
        XCTAssertTrue(m[0].isThis)
        XCTAssertEqual(m[0].stats?.memTotal, 38654705664)
        XCTAssertEqual(m[0].stats?.battery, Battery(onBattery: true, percent: 64))
        XCTAssertEqual(m[0].stats?.roomReason, "memory 81% used")
        XCTAssertNil(m[1].stats)
        XCTAssertEqual(m[1].lastSeen, 1796000000)
    }

    func testRoomHint() {
        XCTAssertEqual(RoomHint(nil).text, "")
        XCTAssertEqual(RoomHint(stats(room: 0)).text, "no room")
        XCTAssertTrue(RoomHint(stats(room: 0)).full)
        XCTAssertEqual(RoomHint(stats(room: 3)).text, "room for 3")
        XCTAssertEqual(MachineFormat.room(stats(room: 1)), "Room for about 1 more agent")
    }

    /// A work that never edited code is named by its linked PRs' repos:
    /// the PR's repo field, else the name in its URL.
    func testRepoNamesFromLinkedPRs() {
        var w = Work(id: "w-1", summary: "Merge the release", status: Status.idle)
        XCTAssertEqual(w.repoNames, [])
        XCTAssertEqual(WorkRow.repoLine(w), "")
        w.linkedPrs = [PR(repo: "acme/billing-service", number: 1, url: "https://github.com/acme/billing-service/pull/1"),
                       PR(number: 2, url: "https://github.com/acme/web/pull/2"),
                       PR(number: 3, url: "https://github.com/acme/web/pull/3")]
        XCTAssertEqual(w.repoNames, ["billing-service", "web"])
        XCTAssertEqual(WorkRow.repoLine(w), "billing-service +1")
        XCTAssertEqual(WorkRow.secondLine(w), "#1 · #2 · #3")
        w.repos = [WorkRepo(name: "api")]
        XCTAssertEqual(w.repoNames, ["api"])
    }

    private func stats(room: Int) -> MachineStats {
        MachineStats(name: "m", cores: 8, load1: 1, memTotal: 1, memUsed: 0, diskFree: 1, diskTotal: 1, room: room)
    }
}

final class NewMachineDraftTests: XCTestCase {
    /// Each step needs its choice before it goes on; the scan's size is
    /// taken in within the provider's limits; skipped needs stay out of
    /// the request.
    func testWizard() {
        let p = SampleData.providersConnected[0]
        var d = NewMachineDraft()
        XCTAssertFalse(d.canContinue([p]), "no provider chosen")
        d.provider = "daytona"
        XCTAssertTrue(d.canContinue([p]))
        XCTAssertFalse(d.canContinue(SampleData.providersEmpty), "a provider that isn't set up")
        d.step = .repos
        XCTAssertFalse(d.canContinue([p]))
        d.repos = ["web", "api"]
        XCTAssertTrue(d.canContinue([p]))

        var big = SampleData.scan
        big.vcpu = 64
        big.memoryGib = 512
        d.apply(big, provider: p)
        XCTAssertEqual(d.vcpu, 16, "kept within the provider's CPU limit")
        XCTAssertEqual(d.memoryGib, 32, "kept within the provider's memory limit")
        XCTAssertEqual(d.name, "", "the daemon suggests a pasta name, not the repos")

        d.skipped = ["service/postgres"]
        let req = d.request()
        XCTAssertEqual(req.repos, ["api", "web"])
        XCTAssertFalse(req.needs.contains { $0.name == "postgres" })
        XCTAssertEqual(req.needs.count, 4)
        XCTAssertEqual(CloudFormat.price(p, vcpu: 8, memoryGib: 16), 8 * 0.0504 + 16 * 0.0162, accuracy: 0.0001)
        XCTAssertEqual(CloudFormat.hourly(0.6624), "$0.66/h")
    }
}
