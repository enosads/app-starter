import SwiftUI

/// Entrar, criar conta e recuperar a senha, numa folha só.
struct SignInSheet: View {
    enum Mode { case signIn, signUp, askCode, useCode }

    var expired = false

    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var mode = Mode.signIn
    @State private var name = ""
    @State private var email = ""
    @State private var password = ""
    @State private var code = ""
    @State private var error: String?
    @State private var sending = false

    private var title: String {
        switch mode {
        case .signIn: String(localized: "Sign in")
        case .signUp: String(localized: "Create account")
        case .askCode, .useCode: String(localized: "Recover password")
        }
    }

    private var action: String {
        switch mode {
        case .signIn: String(localized: "Sign in")
        case .signUp: String(localized: "Create account")
        case .askCode: String(localized: "Send code")
        case .useCode: String(localized: "Change password and sign in")
        }
    }

    var body: some View {
        NavigationStack {
            Form {
                if expired {
                    Text("Your session expired. Sign in again to continue.")
                }
                Section {
                    if mode == .signUp {
                        TextField("Name", text: $name).textContentType(.name)
                    }
                    TextField("Email", text: $email)
                        .textContentType(.emailAddress)
                        .keyboardType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    if mode == .useCode {
                        TextField("6-digit code", text: $code)
                            .textContentType(.oneTimeCode)
                            .keyboardType(.numberPad)
                    }
                    if mode != .askCode {
                        SecureField(mode == .useCode ? "New password" : "Password", text: $password)
                            .textContentType(mode == .signIn ? .password : .newPassword)
                    }
                    if let error { Text(error).foregroundStyle(Palette.errorText) }
                }
                if mode == .signUp {
                    // As lojas pedem o aceite antes de a conta existir.
                    Section {
                        Text("By creating an account you agree to the terms of use and the privacy policy.")
                        Link("Terms of use", destination: Config.termsURL)
                        Link("Privacy policy", destination: Config.privacyURL)
                    }
                }
                Section {
                    Button(action) { Task { await submit() } }.disabled(sending)
                    switch mode {
                    case .signIn:
                        Button("Create account") { change(to: .signUp) }
                        Button("I forgot my password") { change(to: .askCode) }
                    case .signUp, .askCode, .useCode:
                        Button("I already have an account") { change(to: .signIn) }
                    }
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close") { dismiss() }
                }
            }
        }
    }

    private func change(to next: Mode) {
        mode = next
        error = nil
    }

    private func submit() async {
        sending = true
        error = nil
        defer { sending = false }
        do {
            switch mode {
            case .signIn:
                try await session.signIn(email: email, password: password)
            case .signUp:
                try await session.signUp(name: name, email: email, password: password)
            case .askCode:
                try await session.requestPasswordCode(email: email)
                return change(to: .useCode)
            case .useCode:
                try await session.resetPassword(email: email, code: code, newPassword: password)
                try await session.signIn(email: email, password: password)
            }
            dismiss()
        } catch {
            self.error = error.screenPhrase()
        }
    }
}
