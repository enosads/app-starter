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

    /// Preenchido quando o servidor recusa esta versão do app (ADR 10).
    private(set) var requiredUpdate: AppRelease?

    /// Os provedores ligados no servidor (ADR 15). Nulo até ele responder.
    private(set) var signInOptions: SignInOptions?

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
            signInOptions = info.signIn
            Notifications.shared.offered = info.pushPlatforms.contains("ios")
            requiredUpdate = info.ios.flatMap {
                AppVersion.isBelow(AppVersion.installed, minimum: $0.minVersion) ? $0 : nil
            }
        }
        guard await api.hasSession else { return }
        if let me: User = try? await api.get("/v1/me", auth: .required) {
            user = me
            await registerDevice()
        }
    }

    // MARK: - Entrar

    private func enter(_ session: Session) async throws {
        try await api.storeSession(session)
        await cache.clear()
        user = session.user
        expired = false
        await registerDevice()
    }

    /// Liga este aparelho à conta (ADR 14). Chamado quando a conta **ou** o token chega: a ordem
    /// entre os dois não é garantida. Falhar aqui não é erro de tela, e a próxima abertura repete.
    func registerDevice() async {
        guard user != nil, let token = Notifications.shared.deviceToken else { return }
        let _: APIClient.Empty? = try? await api.send(
            "PUT", "/v1/me/device", body: DeviceRequest(token: token, platform: "ios")
        )
    }

    func signIn(email: String, password: String) async throws {
        try await enter(api.send(
            "POST", "/v1/auth/login", body: LoginRequest(email: email, password: password), auth: .none
        ))
    }

    func signIn(with identity: SocialAuth.Identity) async throws {
        try await enter(api.send("POST", "/v1/auth/social", body: SocialSignInRequest(
            provider: identity.provider, idToken: identity.token, name: identity.name
        ), auth: .none))
    }

    func signUp(name: String, email: String, password: String) async throws {
        try await enter(api.send(
            "POST", "/v1/auth/register",
            body: RegisterRequest(name: name, email: email, password: password), auth: .none
        ))
    }

    func requestPasswordCode(email: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "POST", "/v1/auth/password/forgot", body: EmailRequest(email: email), auth: .none
        )
    }

    func resetPassword(email: String, code: String, newPassword: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "POST", "/v1/auth/password/reset",
            body: ResetPasswordRequest(email: email, code: code, newPassword: newPassword), auth: .none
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
                "POST", "/v1/auth/logout", body: SignOutRequest(refreshToken: token, deviceToken: Notifications.shared.deviceToken)
            )
        }
        await leave()
    }

    /// Fechou a folha de sessão expirada sem entrar.
    func giveUp() async { await leave() }

    /// O que muda no perfil. A foto sobe antes, e o servidor só recebe a chave dela.
    enum PhotoChange: Equatable {
        case keep, remove
        case replace(Data)
    }

    func updateProfile(name: String, photo: PhotoChange) async throws {
        let key: String? = switch photo {
        case .keep: nil
        case .remove: ""
        case let .replace(jpeg): try await uploadAvatar(jpeg)
        }
        user = try await api.send("PATCH", "/v1/me", body: ProfileRequest(name: name, photoKey: key))
    }

    private func uploadAvatar(_ jpeg: Data) async throws -> String {
        let list: UploadList = try await api.send("POST", "/v1/media/presign", body: UploadRequest(
            purpose: "avatar", files: [UploadFile(contentType: "image/jpeg", size: jpeg.count)]
        ))
        guard let upload = list.uploads.first, let url = URL(string: upload.uploadUrl) else { throw APIError.network }
        try await api.upload(jpeg, to: url, contentType: "image/jpeg")
        return upload.key
    }

    /// Confirmar o e-mail (ADR 12).
    func sendEmailCode() async throws {
        let _: APIClient.Empty = try await api.send("POST", "/v1/me/email/code")
    }

    func confirmEmail(code: String) async throws {
        user = try await api.send("POST", "/v1/me/email/confirm", body: EmailCodeRequest(code: code))
    }

    /// O servidor derruba todas as sessões, inclusive esta: entra de novo com a senha nova.
    /// Quem só entra com Google ou Apple não tem a atual: está criando a primeira.
    func changePassword(current: String?, new: String) async throws {
        let _: APIClient.Empty = try await api.send(
            "PUT", "/v1/me/password", body: ChangePasswordRequest(newPassword: new, currentPassword: current)
        )
        if let email = user?.email { try await signIn(email: email, password: new) }
    }

    func deleteAccount(password: String?) async throws {
        let _: APIClient.Empty = try await api.send("DELETE", "/v1/me", body: PasswordRequest(password: password))
        await leave()
    }

    // MARK: - O test notebook (ADR 03)

    /// O app troca a própria sessão por um código de uso único que vale 60 segundos, e o
    /// navegador o troca por um cookie.
    func testNotebookURL() async throws -> URL {
        let response: TestNotebookSignInCode = try await api.send("POST", "/v1/test-notebook/sign-in-code")
        return Config.apiBaseURL.appendingPathComponent("app/tests/enter")
            .appending(queryItems: [URLQueryItem(name: "code", value: response.code)])
    }
}
