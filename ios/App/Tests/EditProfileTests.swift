import UIKit
import XCTest
@testable import Starter

@MainActor
final class EditProfileTests: XCTestCase {
    private func session(_ handler: @escaping (URLRequest) throws -> StubServer.Reply) async throws -> AuthSession {
        let api = APIClient(
            base: URL(string: "http://api.test")!, transport: StubServer.install(handler),
            vault: FakeVault(["access_token": "a", "refresh_token": "r"])
        )
        return AuthSession(api: api)
    }

    /// O token é da API: mandá-lo ao armazenamento entregaria a sessão a outra empresa.
    func testThePhotoGoesToStorageWithoutTheToken() async throws {
        let session = try await session { request in
            switch request.url?.path {
            case "/v1/media/presign":
                (200, #"{"uploads":[{"key":"signed","upload_url":"http://storage.test/avatar.jpg"}]}"#)
            case "/avatar.jpg": (200, "")
            default: (200, Fixture.user)
            }
        }
        try await session.updateProfile(name: "Ana", photo: .replace(Data("jpeg".utf8)))

        XCTAssertEqual(StubServer.requests.map { $0.url?.path }, ["/v1/media/presign", "/avatar.jpg", "/v1/me"])
        XCTAssertNil(StubServer.requests[1].value(forHTTPHeaderField: "Authorization"))
        XCTAssertEqual(StubServer.requests[1].value(forHTTPHeaderField: "Content-Type"), "image/jpeg")
        XCTAssertEqual(session.user?.name, "Ana")
    }

    func testAFailedUploadDoesNotTouchTheProfile() async throws {
        let session = try await session { request in
            request.url?.path == "/v1/media/presign"
                ? (200, #"{"uploads":[{"key":"signed","upload_url":"http://storage.test/avatar.jpg"}]}"#) : (403, "")
        }
        do {
            try await session.updateProfile(name: "Ana", photo: .replace(Data("jpeg".utf8)))
            XCTFail("the failure was swallowed")
        } catch {}
        XCTAssertEqual(StubServer.count("/v1/me"), 0)
    }

    func testThePhotoIsReduced() throws {
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let large = UIGraphicsImageRenderer(size: CGSize(width: 3000, height: 1500), format: format).pngData { context in
            context.fill(CGRect(x: 0, y: 0, width: 3000, height: 1500))
        }
        let small = try XCTUnwrap(AvatarImage.jpeg(from: large).flatMap(UIImage.init))
        XCTAssertEqual(small.size, CGSize(width: 640, height: 320))
        XCTAssertNil(AvatarImage.jpeg(from: Data("not an image".utf8)))
    }
}
