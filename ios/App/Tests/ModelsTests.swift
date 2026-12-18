import XCTest
@testable import Starter

final class ModelsTests: XCTestCase {
    func testDatesWithAndWithoutFraction() throws {
        for raw in ["2026-12-18T14:34:08.10199-03:00", "2026-12-18T14:34:08Z"] {
            let json = #"{"id":"11111111-2222-3333-4444-555555555555","title":"a","body":"","created_at":"\#(raw)"}"#
            XCTAssertNoThrow(try JSONDecoder.api.decode(Note.self, from: Data(json.utf8)), raw)
        }
    }

    func testAdminContainsEveryPermission() throws {
        let json = Fixture.user.replacingOccurrences(of: "publish", with: "admin")
        let admin = try JSONDecoder.api.decode(User.self, from: Data(json.utf8))
        XCTAssertTrue(Role.allCases.allSatisfy(admin.can))
        let publisher = try JSONDecoder.api.decode(User.self, from: Data(Fixture.user.utf8))
        XCTAssertTrue(publisher.can(.publish))
        XCTAssertFalse(publisher.can(.tests))
    }

    func testProblemCodeComesFromTheType() throws {
        let json = #"{"type":"/errors/invalid-credentials","detail":"e-mail ou senha incorretos"}"#
        let problem = try JSONDecoder.api.decode(APIProblem.self, from: Data(json.utf8))
        XCTAssertEqual(problem.code, "invalid_credentials")
    }

    func testServerPhraseReachesTheScreenAndSystemTextDoesNot() {
        XCTAssertEqual(APIError.server(code: "x", message: "título vazio").screenPhrase(), "título vazio")
        XCTAssertEqual(CocoaError(.fileReadNoSuchFile).screenPhrase(fallback: "Não deu."), "Não deu.")
        XCTAssertNil(CancellationError().screenPhrase())
    }

    /// A lista de permissões do app é a mesma do `parseRole` do backend (ADR 04).
    func testRolesMatchTheBackend() throws {
        let source = try Fixture.repoFile("backend/internal/api/dev.go")
        let pattern = try Regex(#"case sqlc\.Role(\w+):"#, as: (Substring, Substring).self)
        let backend = Set(source.matches(of: pattern).map { $0.output.1.lowercased() })
        XCTAssertFalse(backend.isEmpty, "o parser não achou nenhum papel no dev.go")
        XCTAssertEqual(backend, Set(Role.allCases.map(\.rawValue)))
    }

    func testFlagsFallBackToTheFactoryDefault() throws {
        let defaults = try XCTUnwrap(UserDefaults(suiteName: UUID().uuidString))
        let flags = FeatureFlags(defaults: defaults)
        XCTAssertFalse(flags.isOn("note_share"))
        flags.apply(["note_share": true, "chave_do_futuro": true])
        XCTAssertTrue(FeatureFlags(defaults: defaults).isOn("note_share"), "o último valor sobrevive ao app fechado")
        flags.apply([:])
        XCTAssertFalse(flags.isOn("note_share"), "chave que o servidor parou de mandar volta ao valor de fábrica")
    }
}
