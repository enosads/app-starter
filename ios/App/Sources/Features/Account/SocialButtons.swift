import AuthenticationServices
import SwiftUI

/// Os botões dos provedores que o servidor diz ter (ADR 15). Sem nenhum, não há o que mostrar.
struct SocialButtons: View {
    let signIn: (_ identity: () async throws -> SocialAuth.Identity) async -> Void

    @Environment(AuthSession.self) private var session
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.webAuthenticationSession) private var browser

    var body: some View {
        if session.signInOptions?.apple == true {
            Section {
                // O botão é o da Apple porque a revisão dela pede.
                SignInWithAppleButton(.signIn) { $0.requestedScopes = [.fullName, .email] } onCompletion: { result in
                    Task { await signIn { try SocialAuth.apple(result.get()) } }
                }
                .signInWithAppleButtonStyle(colorScheme == .dark ? .white : .black)
                .frame(height: 46)
                .clipShape(Capsule())
                .listRowInsets(EdgeInsets())
                .listRowBackground(Color.clear)
            }
        }
        if let google = session.signInOptions?.googleIosClientId.flatMap(GoogleSignIn.init) {
            Section {
                Button("Sign in with Google") {
                    Task {
                        await signIn {
                            let callback = try await browser.authenticate(
                                using: google.url, callbackURLScheme: google.callbackScheme
                            )
                            return try await google.identity(from: callback)
                        }
                    }
                }
            }
        }
    }
}
