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
                SecureField("Senha", text: $password).textContentType(.password)
                if let error { Text(error).foregroundStyle(.red) }
            } footer: {
                Text("A conta e os seus dados são apagados, e isso não tem volta.")
            }
            Button("Excluir conta", role: .destructive) { confirming = true }
                .disabled(password.isEmpty)
        }
        .navigationTitle("Excluir conta")
        .navigationBarTitleDisplayMode(.inline)
        .confirmationDialog("Excluir a conta de vez?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Excluir conta", role: .destructive) { Task { await submit() } }
        }
    }

    private func submit() async {
        do {
            try await session.deleteAccount(password: password)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: "Não foi possível excluir a conta.")
        }
    }
}
