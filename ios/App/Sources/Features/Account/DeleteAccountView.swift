import SwiftUI

/// As lojas exigem que a exclusão exista **dentro** do app.
struct DeleteAccountView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var confirming = false
    @State private var error: String?

    /// Quem só entra com Google ou Apple não tem senha para digitar: a sessão basta.
    private var hasPassword: Bool { session.user?.hasPassword != false }

    var body: some View {
        Form {
            Section {
                if hasPassword {
                    SecureField("Password", text: $password).textContentType(.password)
                }
                if let error { Text(error).foregroundStyle(Palette.errorText) }
            } footer: {
                Text("The account and your data are deleted, and this cannot be undone.")
            }
            Button("Delete account", role: .destructive) { confirming = true }
                .disabled(hasPassword && password.isEmpty)
        }
        .navigationTitle("Delete account")
        .navigationBarTitleDisplayMode(.inline)
        .confirmationDialog("Delete the account for good?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Delete account", role: .destructive) { Task { await submit() } }
        }
    }

    private func submit() async {
        do {
            try await session.deleteAccount(password: hasPassword ? password : nil)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: String(localized: "Could not delete the account."))
        }
    }
}
