import SwiftUI

/// A pessoa prova que o e-mail é dela com um código (ADR 12). O código só sai quando ela pede.
struct ConfirmEmailView: View {
    let email: String

    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var code = ""
    @State private var sent = false
    @State private var error: String?
    @State private var sending = false

    var body: some View {
        Form {
            Section {
                if sent {
                    TextField("6-digit code", text: $code)
                        .textContentType(.oneTimeCode)
                        .keyboardType(.numberPad)
                }
                if let error { Text(error).foregroundStyle(Palette.errorText) }
            } footer: {
                Text(sent ? "We sent a code to \(email)." : "We will send a code to \(email).")
            }
            if sent {
                Button("Confirm email") { submit { try await session.confirmEmail(code: code); dismiss() } }
                    .disabled(code.isEmpty || sending)
                Button("Send another code") { send() }.disabled(sending)
            } else {
                Button("Send code") { send() }.disabled(sending)
            }
        }
        .navigationTitle("Confirm email")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func send() {
        submit {
            try await session.sendEmailCode()
            sent = true
            code = ""
        }
    }

    private func submit(_ work: @escaping () async throws -> Void) {
        Task {
            sending = true
            error = nil
            defer { sending = false }
            do { try await work() } catch { self.error = error.screenPhrase() }
        }
    }
}
