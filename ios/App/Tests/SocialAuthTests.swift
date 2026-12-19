import XCTest
@testable import Starter

final class SocialAuthTests: XCTestCase {
    private let clientID = "123-abc.apps.googleusercontent.com"

    func testOnlyAGoogleClientIDWorks() {
        XCTAssertEqual(GoogleSignIn(clientID: clientID)?.callbackScheme, "com.googleusercontent.apps.123-abc")
        for bad in ["", "123-abc", ".apps.googleusercontent.com"] { XCTAssertNil(GoogleSignIn(clientID: bad), bad) }
    }

    /// O exemplo do RFC 7636.
    func testTheChallengeIsTheOneFromTheStandard() {
        XCTAssertEqual(
            GoogleSignIn.challenge(for: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"),
            "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
        )
    }

    func testTheCodeIsExchangedWithTheVerifierOfThisSignIn() async throws {
        let google = try XCTUnwrap(GoogleSignIn(clientID: clientID))
        let sent = try XCTUnwrap(URLComponents(url: google.url, resolvingAgainstBaseURL: false)?.queryItems)
        XCTAssertTrue(sent.contains(URLQueryItem(name: "code_challenge", value: GoogleSignIn.challenge(for: google.verifier))))

        let transport = StubServer.install { _ in (200, #"{"id_token":"from-google"}"#) }
        let identity = try await google.identity(from: callback(state: google.state), transport: transport)
        XCTAssertEqual(identity, SocialAuth.Identity(provider: "google", token: "from-google"))
        XCTAssertNotEqual(google.verifier, GoogleSignIn(clientID: clientID)?.verifier)
    }

    /// A volta de um login que este app não começou não chega a trocar o código.
    func testACallbackWithAnotherStateIsRefused() async throws {
        let google = try XCTUnwrap(GoogleSignIn(clientID: clientID))
        let transport = StubServer.install { _ in (200, #"{"id_token":"from-google"}"#) }
        do {
            _ = try await google.identity(from: callback(state: "someone-else"), transport: transport)
            XCTFail("the callback was accepted")
        } catch {}
        XCTAssertTrue(StubServer.requests.isEmpty)
    }

    private func callback(state: String) -> URL {
        URL(string: "com.googleusercontent.apps.123-abc:/oauthredirect?state=\(state)&code=c1")!
    }
}
