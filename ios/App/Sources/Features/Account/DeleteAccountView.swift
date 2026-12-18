import SwiftUI

/// As lojas exigem que a exclusão exista **dentro** do app.
struct DeleteAccountView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var confirming = false
    @State private var error: String?

    var body: some View {
        Form {
            Section {
                SecureField("Password", text: $password).textContentType(.password)
                if let error { Text(error).foregroundStyle(Palette.errorText) }
            } footer: {
                Text("The account and your data are deleted, and this cannot be undone.")
            }
            Button("Delete account", role: .destructive) { confirming = true }
                .disabled(password.isEmpty)
        }
        .navigationTitle("Delete account")
        .navigationBarTitleDisplayMode(.inline)
        .confirmationDialog("Delete the account for good?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Delete account", role: .destructive) { Task { await submit() } }
        }
    }

    private func submit() async {
        do {
            try await session.deleteAccount(password: password)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: String(localized: "Could not delete the account."))
        }
    }
}
