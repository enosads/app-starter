import XCTest
@testable import Starter

@MainActor
final class AdminTests: XCTestCase {
    private let maria = "11111111-2222-3333-4444-555555555555"

    private func model(_ handler: @escaping (URLRequest) throws -> StubServer.Reply) -> AdminModel {
        AdminModel(api: APIClient(
            base: URL(string: "http://api.test")!, transport: StubServer.install(handler),
            vault: FakeVault(["access_token": "a", "refresh_token": "r"])
        ))
    }

    private func account(_ roles: String) -> String {
        #"{"id":"\#(maria)","name":"Maria","email":"maria@example.com","roles":[\#(roles)]}"#
    }

    func testThePermissionShownIsTheOneTheServerConfirmed() async throws {
        var refuses = false
        let model = model { [self] request in
            if request.httpMethod == "GET" { return (200, #"{"accounts":[\#(account(""))]}"#) }
            return refuses ? (422, #"{"detail":"refused"}"#) : (200, account(#""publish""#))
        }
        await model.search("ma")
        let found = try XCTUnwrap(model.accounts.first)

        await model.change(.publish, of: found, granted: true)
        XCTAssertEqual(model.accounts.first?.roles, ["publish"])
        XCTAssertEqual(StubServer.requests.last?.url?.path, "/v1/admin/users/\(maria)/roles/publish")

        refuses = true
        await model.change(.publish, of: found, granted: false)
        XCTAssertEqual(StubServer.requests.last?.httpMethod, "DELETE")
        XCTAssertEqual(model.accounts.first?.roles, ["publish"])
        XCTAssertEqual(model.error, "refused")
    }

    /// "Carregar mais" continua a busca que está na tela.
    func testLoadingMoreKeepsTheSearch() async {
        let model = model { [self] _ in (200, #"{"accounts":[\#(account(""))],"next_cursor":"c1"}"#) }
        await model.search("ma")
        await model.loadMore()
        let items = StubServer.requests.last?.url.flatMap { URLComponents(url: $0, resolvingAgainstBaseURL: false)?.queryItems } ?? []
        XCTAssertEqual(Set(items), [URLQueryItem(name: "query", value: "ma"), URLQueryItem(name: "cursor", value: "c1")])
    }

    /// A bandeira que ninguém gravou aparece com o valor de fábrica, que é o que as pessoas veem.
    func testAnUnsetFeatureShowsTheFactoryValue() {
        let model = model { _ in (200, "{}") }
        for (key, factory) in Flags.factoryDefaults {
            XCTAssertEqual(model.isOn(Feature(key: key)), factory)
            XCTAssertEqual(model.isOn(Feature(key: key, enabled: !factory)), !factory)
        }
        XCTAssertFalse(model.isOn(Feature(key: "from_the_future")))
    }
}
