import XCTest
@testable import Starter

/// O retrato em disco (ADR 07): grava, lê, corrompe, expira e apaga de verdade.
final class ReadCacheTests: XCTestCase {
    private var directory: URL!
    private var cache: ReadCache!

    private let note = Note(id: UUID(), title: "Meeting", body: "At 7 PM", createdAt: Date(timeIntervalSince1970: 1_790_000_000))

    override func setUpWithError() throws {
        directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        cache = ReadCache(directory: directory)
    }

    override func tearDownWithError() throws {
        try? FileManager.default.removeItem(at: directory)
    }

    func testWhatIsStoredIsWhatIsRead() async {
        await cache.store(notes: [note])
        let saved = await cache.notes()
        XCTAssertEqual(saved?.notes, [note])
    }

    func testStaleSnapshotIsNotServed() async {
        let day: TimeInterval = 24 * 3600
        await cache.store(notes: [note], savedAt: Date().addingTimeInterval(-8 * day))
        let old = await cache.notes()
        XCTAssertNil(old)
        // O futuro também não: é relógio que andou para trás.
        await cache.store(notes: [note], savedAt: Date().addingTimeInterval(8 * day))
        let future = await cache.notes()
        XCTAssertNil(future)
    }

    func testCorruptedFileReadsAsAbsent() async throws {
        await cache.store(notes: [note])
        try Data("{cut in half".utf8).write(to: directory.appendingPathComponent(ReadCache.notesFile))
        let saved = await cache.notes()
        XCTAssertNil(saved)
    }

    func testClearForgets() async {
        await cache.store(notes: [note])
        await cache.clear()
        let saved = await cache.notes()
        XCTAssertNil(saved)
    }

    func testNoticeSaysHowOldTheSnapshotIs() throws {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = try XCTUnwrap(TimeZone(identifier: "America/New_York"))
        let now = try XCTUnwrap(calendar.date(from: DateComponents(year: 2026, month: 9, day: 22, hour: 20)))
        let cases: [(hours: Double, text: String)] = [(1, "today at 19:00"), (25, "yesterday at 19:00"), (49, "on Sep 20 at 19:00")]
        for item in cases {
            let savedAt = now.addingTimeInterval(-item.hours * 3600)
            XCTAssertEqual(
                CacheNotice(offline: true, savedAt: savedAt).text(now: now, calendar: calendar),
                "No connection — showing what you saw \(item.text)"
            )
        }
    }

    /// A lista continua na tela quando a rede cai, com a faixa no lugar do erro (RF-08).
    @MainActor
    func testOfflineListShowsTheSnapshotWithTheNotice() async {
        await cache.store(notes: [note])
        let api = APIClient(
            base: URL(string: "http://test.local")!,
            transport: StubServer.install { _ in throw URLError(.notConnectedToInternet) },
            vault: FakeVault()
        )
        let model = NotesModel(api: api, cache: cache)
        await model.load()
        XCTAssertEqual(model.notes, [note])
        XCTAssertEqual(model.notice?.offline, true)
        XCTAssertNil(model.error)
        XCTAssertNil(model.nextCursor)
    }
}
