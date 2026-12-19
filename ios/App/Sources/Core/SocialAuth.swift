import AuthenticationServices
import CryptoKit
import Foundation

/// Entrar com Google e Apple (ADR 15). O app só pega o token de identidade com o provedor: quem o
/// confere é o servidor.
enum SocialAuth {
    struct Identity: Equatable {
        let provider: String
        let token: String
        /// A Apple só diz o nome na primeira autorização, e fora do token.
        var name: String?
    }

    struct Failure: Error {}

    static func apple(_ authorization: ASAuthorization) throws -> Identity {
        guard let credential = authorization.credential as? ASAuthorizationAppleIDCredential,
              let token = credential.identityToken.flatMap({ String(data: $0, encoding: .utf8) })
        else { throw Failure() }
        let name = credential.fullName.map { PersonNameComponentsFormatter().string(from: $0) }
        return Identity(provider: "apple", token: token, name: name?.isEmpty == false ? name : nil)
    }

    /// A pessoa desistiu: não é erro de tela.
    static func isCancellation(_ error: Error) -> Bool {
        (error as? ASAuthorizationError)?.code == .canceled
            || (error as? ASWebAuthenticationSessionError)?.code == .canceledLogin
    }
}

/// O login do Google pelo navegador do sistema, com OIDC e PKCE e sem o SDK deles. Cada valor serve
/// para um login só.
struct GoogleSignIn {
    let clientID: String
    /// O endereço de volta que o Google aceita num cliente de iPhone: o client ID ao contrário.
    let callbackScheme: String
    let verifier = randomToken()
    let state = randomToken()

    /// Nulo quando o client ID não tem a forma do Google.
    init?(clientID: String) {
        let suffix = ".apps.googleusercontent.com"
        guard clientID.hasSuffix(suffix), clientID.count > suffix.count else { return nil }
        self.clientID = clientID
        callbackScheme = "com.googleusercontent.apps." + clientID.dropLast(suffix.count)
    }

    private var redirect: String { "\(callbackScheme):/oauthredirect" }

    var url: URL {
        var components = URLComponents(string: "https://accounts.google.com/o/oauth2/v2/auth")!
        components.queryItems = [
            URLQueryItem(name: "client_id", value: clientID),
            URLQueryItem(name: "redirect_uri", value: redirect),
            URLQueryItem(name: "response_type", value: "code"),
            URLQueryItem(name: "scope", value: "openid email profile"),
            URLQueryItem(name: "code_challenge", value: Self.challenge(for: verifier)),
            URLQueryItem(name: "code_challenge_method", value: "S256"),
            URLQueryItem(name: "state", value: state),
        ]
        return components.url!
    }

    /// Troca a volta do navegador pelo token de identidade.
    func identity(from callback: URL, transport: URLSession = .shared) async throws -> SocialAuth.Identity {
        let items = URLComponents(url: callback, resolvingAgainstBaseURL: false)?.queryItems ?? []
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        // Sem o mesmo `state`, a volta é de um login que este app não começou.
        guard value("state") == state, let code = value("code") else { throw SocialAuth.Failure() }

        var request = URLRequest(url: URL(string: "https://oauth2.googleapis.com/token")!)
        request.httpMethod = "POST"
        request.setValue("application/x-www-form-urlencoded", forHTTPHeaderField: "Content-Type")
        var form = URLComponents()
        form.queryItems = [
            URLQueryItem(name: "grant_type", value: "authorization_code"),
            URLQueryItem(name: "client_id", value: clientID),
            URLQueryItem(name: "redirect_uri", value: redirect),
            URLQueryItem(name: "code", value: code),
            URLQueryItem(name: "code_verifier", value: verifier),
        ]
        // O `+` de uma query é espaço num formulário.
        request.httpBody = Data((form.percentEncodedQuery ?? "").replacingOccurrences(of: "+", with: "%2B").utf8)

        struct Reply: Decodable { let id_token: String }
        let (data, _) = try await transport.data(for: request)
        guard let reply = try? JSONDecoder().decode(Reply.self, from: data) else { throw SocialAuth.Failure() }
        return SocialAuth.Identity(provider: "google", token: reply.id_token)
    }

    static func challenge(for verifier: String) -> String {
        base64URL(Data(SHA256.hash(data: Data(verifier.utf8))))
    }

    private static func randomToken() -> String {
        base64URL(SymmetricKey(size: .bits256).withUnsafeBytes { Data($0) })
    }

    private static func base64URL(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}
