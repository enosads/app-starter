import XCTest
@testable import Starter

/// Quando a sessão morre, e quando ela **não** morre (ADR 05).
final class ExpiredSessionTests: XCTestCase {
    private let base = URL(string: "http://teste.local")!

    private func client(_ vault: FakeVault, _ handler: @escaping (URLRequest) throws -> StubServer.Reply) -> APIClient {
        APIClient(base: base, transport: StubServer.install(handler), vault: vault)
    }

    private func expirations(during work: () async -> Void) async -> Int {
        let counter = Counter()
        let token = NotificationCenter.default.addObserver(
            forName: APIClient.sessionDidExpire, object: nil, queue: nil
        ) { _ in counter.increment() }
        await work()
        NotificationCenter.default.removeObserver(token)
        return counter.value
    }

    private final class Counter: @unchecked Sendable {
        private let lock = NSLock()
        private var count = 0
        var value: Int { lock.withLock { count } }
        func increment() { lock.withLock { count += 1 } }
    }

    func testExpiredAccessTokenIsRenewedAndTheCallRepeated() async throws {
        let vault = FakeVault(["access_token": "velho", "refresh_token": "r1"])
        let api = client(vault) { request in
            if request.url?.path == "/v1/auth/refresh" { return (200, Fixture.session) }
            let fresh = request.value(forHTTPHeaderField: "Authorization") == "Bearer novo"
            return fresh ? (200, Fixture.user) : (401, "")
        }
        let me: User = try await api.get("/v1/me", auth: .required)
        XCTAssertEqual(me.name, "Ana")
        XCTAssertEqual(vault.read("refresh_token"), "r2")
    }

    func testRefusedRefreshExpiresTheSessionOnce() async {
        let vault = FakeVault(["access_token": "velho", "refresh_token": "r1"])
        let api = client(vault) { _ in (401, "") }
        let count = await expirations {
            do {
                let _: User = try await api.get("/v1/me", auth: .required)
                XCTFail("devia lançar")
            } catch { XCTAssertEqual(error as? APIError, .sessionExpired) }
        }
        XCTAssertEqual(count, 1)
        XCTAssertNil(vault.read("refresh_token"))
    }

    /// O erro caro: apagar a credencial porque o servidor tropeçou por um instante.
    func testServerErrorDuringRefreshKeepsTheSession() async {
        let vault = FakeVault(["access_token": "velho", "refresh_token": "r1"])
        let api = client(vault) { request in
            request.url?.path == "/v1/auth/refresh" ? (500, "") : (401, "")
        }
        let count = await expirations {
            do {
                let _: User = try await api.get("/v1/me", auth: .required)
                XCTFail("devia lançar")
            } catch { XCTAssertEqual((error as? APIError)?.isSessionInvalid, false) }
        }
        XCTAssertEqual(count, 0)
        XCTAssertEqual(vault.read("refresh_token"), "r1")
    }

    func testOfflineKeepsTheSession() async {
        let vault = FakeVault(["access_token": "velho", "refresh_token": "r1"])
        let api = client(vault) { _ in throw URLError(.notConnectedToInternet) }
        do {
            let _: User = try await api.get("/v1/me", auth: .required)
            XCTFail("devia lançar")
        } catch { XCTAssertEqual(error as? APIError, .offline) }
        XCTAssertEqual(vault.read("refresh_token"), "r1")
    }

    func testSessionThatCannotBeSavedIsADeadSession() async {
        let vault = FakeVault(["access_token": "velho", "refresh_token": "r1"])
        vault.refusesToSave = true
        let api = client(vault) { request in
            request.url?.path == "/v1/auth/refresh" ? (200, Fixture.session) : (401, "")
        }
        let count = await expirations {
            let _: User? = try? await api.get("/v1/me", auth: .required)
        }
        XCTAssertEqual(count, 1)
    }

    func testPublicReadNeverRefreshes() async {
        let api = client(FakeVault(["access_token": "velho", "refresh_token": "r1"])) { _ in (401, "") }
        let _: NotePage? = try? await api.get("/v1/notes")
        XCTAssertEqual(StubServer.count("/v1/auth/refresh"), 0)
    }

    /// Duas renovações ao mesmo tempo usariam o mesmo refresh token, e o servidor leria
    /// a segunda como roubo.
    func testSimultaneousCallsShareOneRefresh() async throws {
        let api = client(FakeVault(["access_token": "velho", "refresh_token": "r1"])) { request in
            if request.url?.path == "/v1/auth/refresh" {
                Thread.sleep(forTimeInterval: 0.2)
                return (200, Fixture.session)
            }
            let fresh = request.value(forHTTPHeaderField: "Authorization") == "Bearer novo"
            return fresh ? (200, Fixture.user) : (401, "")
        }
        async let first: User = api.get("/v1/me", auth: .required)
        async let second: User = api.get("/v1/me", auth: .required)
        _ = try await (first, second)
        XCTAssertEqual(StubServer.count("/v1/auth/refresh"), 1)
    }
}
