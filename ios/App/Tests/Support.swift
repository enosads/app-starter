import Foundation
@testable import Starter

/// O cofre de mentira: o Keychain não alcança um bundle de teste sem assinatura.
final class FakeVault: TokenVault, @unchecked Sendable {
    private let lock = NSLock()
    private var values: [String: String]
    var refusesToSave = false

    init(_ values: [String: String] = [:]) { self.values = values }

    func read(_ key: String) -> String? { lock.withLock { values[key] } }
    func save(_ value: String, key: String) throws {
        if refusesToSave { throw KeychainError(operation: "test", status: -1) }
        lock.withLock { values[key] = value }
    }

    func delete(_ key: String) { lock.withLock { values[key] = nil } }
}

/// O servidor de mentira: responde cada pedido com o que o teste mandar.
final class StubServer: URLProtocol {
    typealias Reply = (status: Int, body: String)
    nonisolated(unsafe) static var handler: ((URLRequest) throws -> Reply)?
    nonisolated(unsafe) static var requests: [URLRequest] = []

    static func install(_ handler: @escaping (URLRequest) throws -> Reply) -> URLSession {
        self.handler = handler
        requests = []
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [StubServer.self]
        return URLSession(configuration: configuration)
    }

    static func count(_ path: String) -> Int { requests.filter { $0.url?.path == path }.count }

    override class func canInit(with _: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        Self.requests.append(request)
        do {
            guard let reply = try Self.handler?(request), let url = request.url,
                  let response = HTTPURLResponse(url: url, statusCode: reply.status, httpVersion: nil, headerFields: nil)
            else { throw URLError(.badServerResponse) }
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(reply.body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        } catch {
            client?.urlProtocol(self, didFailWithError: error)
        }
    }
}

enum Fixture {
    static let user = """
    {"id":"11111111-2222-3333-4444-555555555555","name":"Ana","email":"ana@example.com","email_verified":false,"has_password":true,"roles":["publish"]}
    """
    static let session = """
    {"access_token":"fresh","refresh_token":"r2","user":\(user)}
    """

    /// O fonte de cada tela, sem os comentários.
    static func screens() throws -> [(name: String, text: String)] {
        let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../Sources/Features").standardizedFileURL
        let files = FileManager.default.enumerator(at: folder, includingPropertiesForKeys: nil)?
            .compactMap { $0 as? URL }.filter { $0.pathExtension == "swift" } ?? []
        guard !files.isEmpty else { throw CocoaError(.fileNoSuchFile) }
        return try files.map { file in
            let lines = try String(contentsOf: file, encoding: .utf8).components(separatedBy: "\n")
            let code = lines.map { $0.trimmingCharacters(in: .whitespaces).hasPrefix("//") ? "" : $0 }
            return (file.lastPathComponent, code.joined(separator: "\n"))
        }
    }

    /// Um arquivo do monorepo, achado subindo a partir deste teste.
    static func repoFile(_ path: String) throws -> String {
        var directory = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while directory.path != "/" {
            let target = directory.appendingPathComponent(path)
            if FileManager.default.fileExists(atPath: target.path) {
                return try String(contentsOf: target, encoding: .utf8)
            }
            directory.deleteLastPathComponent()
        }
        throw CocoaError(.fileNoSuchFile)
    }
}
