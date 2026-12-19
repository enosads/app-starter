import Foundation

enum APIError: UserFacingError, Equatable {
    case server(code: String, message: String)
    /// O servidor **recusou a credencial** (401). Separado de `.server` porque é o
    /// único erro que autoriza apagar a sessão.
    case unauthorized(code: String, message: String)
    case sessionExpired
    /// Chegou resposta e ela não se entende, ou o servidor não respondeu a tempo.
    case network
    /// O pedido **não saiu do aparelho**. `.timedOut` não entra aqui: dizer "sem
    /// conexão" a quem está com sinal cheio é o app mentindo sobre o que sabe.
    case offline

    var errorDescription: String? {
        switch self {
        case let .server(_, message), let .unauthorized(_, message): message
        case .sessionExpired: String(localized: "Your session expired. Sign in again.")
        case .network: String(localized: "Could not reach the server. Try again in a moment.")
        case .offline: String(localized: "No internet connection.")
        }
    }

    /// A sessão acabou de verdade. Só a recusa explícita do servidor derruba a sessão:
    /// um 500 momentâneo ou um instante sem rede não podem virar logout.
    var isSessionInvalid: Bool {
        switch self {
        case .sessionExpired, .unauthorized: true
        case .server, .network, .offline: false
        }
    }
}

extension URLError {
    var isOffline: Bool {
        switch code {
        case .notConnectedToInternet, .networkConnectionLost, .dataNotAllowed,
             .internationalRoamingOff, .cannotFindHost, .dnsLookupFailed, .cannotConnectToHost:
            true
        default:
            false
        }
    }
}

/// Como a chamada trata a sessão. As palavras são as do portão do backend (ADR 04).
enum AuthMode {
    /// Nunca manda token: login, cadastro, recuperar senha.
    case none
    /// Manda o token se houver. Em 401 **não** renova: leitura pública não pode
    /// derrubar a sessão de ninguém.
    case optional
    /// Manda o token e, em 401, renova uma vez.
    case required
}

extension JSONDecoder {
    /// O backend emite ISO 8601 com fração de segundo de tamanho variável, que o
    /// `.iso8601` do Foundation não aceita.
    static let api: JSONDecoder = {
        let withFraction = ISO8601DateFormatter()
        withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let withoutFraction = ISO8601DateFormatter()
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            if let date = withFraction.date(from: raw) ?? withoutFraction.date(from: raw) { return date }
            throw DecodingError.dataCorrupted(
                .init(codingPath: decoder.codingPath, debugDescription: "date outside ISO 8601: \(raw)")
            )
        }
        return decoder
    }()
}

extension JSONEncoder {
    /// O padrão do Foundation escreve `Date` como número, que o backend recusa.
    static let api: JSONEncoder = {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        return encoder
    }()
}

/// Cliente HTTP da API: anexa o token conforme o `AuthMode` e, num 401 de rota que
/// exige sessão, renova uma vez antes de desistir. É o **único** lugar que decide que a
/// sessão morreu (ADR 05).
actor APIClient {
    static let shared = APIClient()

    /// A sessão guardada morreu **sozinha**. O `APIClient` anuncia e não conhece a UI;
    /// quem escuta é a `AuthSession`. Sair pela porta não passa por aqui.
    static let sessionDidExpire = Notification.Name("Starter.sessionDidExpire")

    private static let accessKey = "access_token"
    private static let refreshKey = "refresh_token"

    private let base: URL
    private let transport: URLSession
    private let vault: TokenVault
    private var refreshing: Task<Void, Error>?

    init(base: URL = Config.apiBaseURL, transport: URLSession = .shared, vault: TokenVault = KeychainStore()) {
        self.base = base
        self.transport = transport
        self.vault = vault
    }

    // MARK: - Sessão

    var hasSession: Bool { vault.read(Self.refreshKey) != nil }

    var refreshToken: String? { vault.read(Self.refreshKey) }

    func storeSession(_ session: Session) throws {
        try vault.save(session.accessToken, key: Self.accessKey)
        try vault.save(session.refreshToken, key: Self.refreshKey)
    }

    /// Apaga a credencial **sem avisar**: é a saída deliberada.
    func clearSession() {
        vault.delete(Self.accessKey)
        vault.delete(Self.refreshKey)
    }

    /// Apaga a credencial **e avisa**. O único caminho da morte involuntária.
    private func expireSession() {
        clearSession()
        NotificationCenter.default.post(name: Self.sessionDidExpire, object: nil)
    }

    // MARK: - Chamadas

    private struct NoBody: Encodable {}
    struct Empty: Decodable {}

    func get<T: Decodable>(_ path: String, query: [String: String] = [:], auth: AuthMode = .optional) async throws -> T {
        try await call("GET", path, query: query, body: NoBody?.none, auth: auth)
    }

    /// Escrita exige sessão por padrão: a exceção (`/v1/auth/*`) é que se escreve à mão.
    func send<T: Decodable, B: Encodable>(
        _ method: String, _ path: String, body: B, auth: AuthMode = .required
    ) async throws -> T {
        try await call(method, path, body: body, auth: auth)
    }

    func send<T: Decodable>(_ method: String, _ path: String, auth: AuthMode = .required) async throws -> T {
        try await call(method, path, body: NoBody?.none, auth: auth)
    }

    private func call<T: Decodable, B: Encodable>(
        _ method: String, _ path: String, query: [String: String] = [:], body: B?,
        auth: AuthMode, alreadyRefreshed: Bool = false
    ) async throws -> T {
        let request = try makeRequest(method, path, query: query, body: body, auth: auth)
        let (data, status) = try await perform(request)

        if status == 401, auth == .required, !alreadyRefreshed {
            try await refreshSession()
            return try await call(method, path, query: query, body: body, auth: auth, alreadyRefreshed: true)
        }
        guard (200 ..< 300).contains(status) else { throw Self.failure(status: status, data: data) }

        if data.isEmpty, let empty = Empty() as? T { return empty }
        do {
            return try JSONDecoder.api.decode(T.self, from: data)
        } catch {
            throw APIError.network
        }
    }

    /// Os bytes vão direto para o armazenamento, com a URL que a API assinou. Sem o token: lá ele
    /// não vale nada, e o endereço é de outra empresa.
    func upload(_ data: Data, to url: URL, contentType: String) async throws {
        var request = URLRequest(url: url)
        request.httpMethod = "PUT"
        request.setValue(contentType, forHTTPHeaderField: "Content-Type")
        request.httpBody = data
        let (answer, status) = try await perform(request)
        guard (200 ..< 300).contains(status) else { throw Self.failure(status: status, data: answer) }
    }

    private func makeRequest<B: Encodable>(
        _ method: String, _ path: String, query: [String: String], body: B?, auth: AuthMode
    ) throws -> URLRequest {
        var parts = URLComponents(url: base.appendingPathComponent(path), resolvingAgainstBaseURL: false)
        if !query.isEmpty {
            parts?.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) }
        }
        guard let url = parts?.url else { throw APIError.network }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let body {
            do {
                request.httpBody = try JSONEncoder.api.encode(body)
            } catch {
                throw APIError.network
            }
        }
        if auth != .none, let access = vault.read(Self.accessKey) {
            request.setValue("Bearer \(access)", forHTTPHeaderField: "Authorization")
        }
        return request
    }

    private func perform(_ request: URLRequest) async throws -> (Data, Int) {
        do {
            let (data, response) = try await transport.data(for: request)
            return (data, (response as? HTTPURLResponse)?.statusCode ?? 0)
        } catch where error.isCancellation {
            // Pedido cancelado não é falha de rede, e a tela precisa calar.
            throw CancellationError()
        } catch let failure as URLError where failure.isOffline {
            throw APIError.offline
        } catch {
            throw APIError.network
        }
    }

    private static func failure(status: Int, data: Data) -> APIError {
        let problem = try? JSONDecoder.api.decode(APIProblem.self, from: data)
        if status == 401 {
            return .unauthorized(
                code: problem?.code ?? "unauthorized",
                message: problem?.screenPhrase ?? String(localized: "Your session expired. Sign in again.")
            )
        }
        // O número do status vai no `code`, para quem lê um relato, e nunca na frase.
        return .server(
            code: problem?.code ?? "http_error_\(status)",
            message: problem?.screenPhrase ?? String(localized: "Could not reach the server. Try again in a moment.")
        )
    }

    /// Serializado: duas renovações ao mesmo tempo usariam o mesmo refresh token, e o
    /// servidor trata o reuso como roubo.
    private func refreshSession() async throws {
        if let inFlight = refreshing { return try await inFlight.value }
        let task = Task { try await renew() }
        refreshing = task
        defer { refreshing = nil }
        try await task.value
    }

    private func renew() async throws {
        guard let refresh = vault.read(Self.refreshKey) else {
            // Sem credencial guardada não há o que renovar: a sessão **está** morta.
            expireSession()
            throw APIError.sessionExpired
        }
        do {
            let session: Session = try await call(
                "POST", "/v1/auth/refresh", body: RefreshRequest(refreshToken: refresh), auth: .none
            )
            try storeSession(session)
        } catch let failure as APIError where failure.isSessionInvalid {
            expireSession()
            throw APIError.sessionExpired
        } catch is KeychainError {
            // A sessão nova veio e o aparelho não a guardou: o próximo pedido não a acharia.
            expireSession()
            throw APIError.sessionExpired
        }
        // Qualquer outra falha é transitória e **não apaga nada**.
    }
}
