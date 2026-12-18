import XCTest
@testable import Starter

/// O app e o servidor em versões diferentes (ADR 10).
final class ServerVersionTests: XCTestCase {
    func testVersionsCompareNumberByNumber() {
        XCTAssertTrue(AppVersion.isBelow("1.3.9", minimum: "1.4.0"))
        XCTAssertTrue(AppVersion.isBelow("1.9.0", minimum: "1.10.0"))
        XCTAssertFalse(AppVersion.isBelow("1.4.0", minimum: "1.4.0"))
        XCTAssertFalse(AppVersion.isBelow("1.4", minimum: "1.4.0"))
        XCTAssertFalse(AppVersion.isBelow("2", minimum: "1.10.0"))
    }

    func testFieldTheServerDoesNotKnowIsNotThePersonsMistake() throws {
        let unknown = #"{"detail":"the data sent is invalid","errors":[{"message":"unexpected property"}]}"#
        let mixed = #"{"detail":"the data sent is invalid","errors":[{"message":"unexpected property"},{"message":"too short"}]}"#
        XCTAssertEqual(try phrase(unknown), APIProblem.outdatedServer)
        XCTAssertEqual(try phrase(mixed), "the data sent is invalid")
        XCTAssertEqual(try phrase(#"{"detail":"wrong password"}"#), "wrong password")
    }

    private func phrase(_ json: String) throws -> String? {
        try JSONDecoder.api.decode(APIProblem.self, from: Data(json.utf8)).screenPhrase
    }
}
