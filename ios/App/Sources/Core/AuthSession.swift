import Foundation
import Observation

/// Quem está usando o app. As telas leem daqui; quem fala com o servidor é o `APIClient`.
@MainActor
@Observable
final class AuthSession {
    private(set) var user: User?
    /// A sessão morreu sozinha: a folha de login sobe por cima da tela (ADR 05).
    private(set) var expired = false

    private let api: APIClient
    private let cache: ReadCache
    @ObservationIgnored private var observer: NSObjectProtocol?

    init(api: APIClient = .shared, cache: ReadCache = .shared) {
        self.api = api
        self.cache = cache
        observer = NotificationCenter.default.addObserver(
            forName: APIClient.sessionDidExpire, object: nil, queue: .main
        ) { [weak self] _ in
            // `user` fica: quem esvazia a tela é a saída voluntária, não a expiração.
            MainActor.assumeIsolated { self?.expired = true }
        }
    }

    // MARK: - Boot

    /// Ao abrir e ao voltar do segundo plano. Falha aqui não é erro de tela: as bandeiras
    /// ficam no último valor conhecido, e a conta se carrega na próxima volta.
    func refresh() async {
        if let info: AppInfo = try? await api.get("/v1/app") {
            FeatureFlags.shared.apply(info.features)
        }
        guard await api.hasSession else { return }
        if let me: User = try? await api.get("/v1/me", auth: .required) { user = me }
    }

    // MARK: - Entrar

    private func enter(_ session: Session) async throws {
        try await api.storeSession(session)
        await cache.clear()
        user = session.user
        expired = false
    }

    func signIn(email: String, password: String) async throws {
        try await enter(api.send(
            "POST", "/v1/auth/login", body: ["email": email, "password": password], auth: .none
        ))
    }

    func signUp(name: String, email: String, password: String) async throws {
        try await enter(api.send(
            "POST", "/v1/auth/register",
            body: ["name": name, "email": email, "password": password], auth: .none
        ))
    }

    func requestPasswordCode(email: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "POST", "/v1/auth/password/forgot", body: ["email": email], auth: .none
        )
    }

    func resetPassword(email: String, code: String, newPassword: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "POST", "/v1/auth/password/reset",
            body: ["email": email, "code": code, "new_password": newPassword], auth: .none
        )
    }

    // MARK: - Sair

    private func leave() async {
        await api.clearSession()
        await cache.clear()
        user = nil
        expired = false
    }

    /// Avisar o servidor é gentileza: sem rede, sai do mesmo jeito.
    func signOut() async {
        if let token = await api.refreshToken {
            let _: APIClient.Empty? = try? await api.send(
                "POST", "/v1/auth/logout", body: ["refresh_token": token]
            )
        }
        await leave()
    }

    /// Fechou a folha de sessão expirada sem entrar.
    func giveUp() async { await leave() }

    /// O servidor derruba todas as sessões, inclusive esta: entra de novo com a senha nova.
    func changePassword(current: String, new: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "PUT", "/v1/me/password", body: ["current_password": current, "new_password": new]
        )
        if let email = user?.email { try await signIn(email: email, password: new) }
    }

    func deleteAccount(password: String) async throws {
        let _: APIClient.Empty = try await api.send("DELETE", "/v1/me", body: ["password": password])
        await leave()
    }

    // MARK: - O caderno de testes (ADR 03)

    /// O app troca a própria sessão por um código de uso único que vale 60 segundos, e o
    /// navegador o troca por um cookie.
    func testNotebookURL() async throws -> URL {
        struct Code: Decodable { let code: String }
        let response: Code = try await api.send("POST", "/v1/test-notebook/sign-in-code")
        return Config.apiBaseURL.appendingPathComponent("app/testes/entrar")
            .appending(queryItems: [URLQueryItem(name: "codigo", value: response.code)])
    }
}
