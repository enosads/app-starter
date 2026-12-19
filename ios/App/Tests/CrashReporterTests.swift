import XCTest
@testable import Starter

final class CrashReporterTests: XCTestCase {
    private let report = CrashReport(platform: "ios", appVersion: "1.0 (1)", system: "iOS 26.1", title: "SIGTRAP", stack: "Starter 0x10")

    private func reporter(_ handler: @escaping (URLRequest) throws -> StubServer.Reply) throws -> (CrashReporter, UserDefaults) {
        let store = try XCTUnwrap(UserDefaults(suiteName: "CrashReporterTests"))
        store.removePersistentDomain(forName: "CrashReporterTests")
        let api = APIClient(base: URL(string: "http://api.test")!, transport: StubServer.install(handler), vault: FakeVault([:]))
        return (CrashReporter(api: api, store: store), store)
    }

    /// Cada diagnóstico vem uma vez só: sem rede, ele espera a próxima abertura.
    func testAReportThatDidNotLeaveIsSentNextTime() async throws {
        var online = false
        let (reporter, store) = try reporter { _ in
            if !online { throw URLError(.notConnectedToInternet) }
            return (204, "")
        }
        await reporter.deliver([report])
        XCTAssertNotNil(store.data(forKey: "crash_reports"))

        online = true
        await reporter.deliver([])
        XCTAssertEqual(StubServer.requests.last?.url?.path, "/v1/crashes")
        XCTAssertNil(store.data(forKey: "crash_reports"))
    }

    /// Só a linha que caiu, e o endereço só do código do app.
    func testTheStackIsTheOneThatCrashed() {
        let tree = #"""
        {"callStacks":[
          {"threadAttributed":false,"callStackRootFrames":[{"binaryName":"Other","offsetIntoBinaryTextSegment":1}]},
          {"threadAttributed":true,"callStackRootFrames":[{"binaryName":"libswiftCore.dylib","offsetIntoBinaryTextSegment":9,
            "subFrames":[{"binaryName":"Starter","offsetIntoBinaryTextSegment":7984,
              "subFrames":[{"binaryName":"UIKitCore","offsetIntoBinaryTextSegment":2,
                "subFrames":[{"binaryName":"UIKitCore","offsetIntoBinaryTextSegment":3}]}]}]}]}]}
        """#
        XCTAssertEqual(CrashReport.stack(from: Data(tree.utf8), app: "Starter"), "libswiftCore.dylib\nStarter 0x1f30\nUIKitCore")
        XCTAssertEqual(CrashReport.stack(from: Data("{}".utf8), app: "Starter"), "")
    }
}
