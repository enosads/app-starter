import SwiftUI

struct ChangePasswordView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var current = ""
    @State private var new = ""
    @State private var error: String?
    @State private var sending = false

    var body: some View {
        Form {
            Section {
                SecureField("Senha atual", text: $current).textContentType(.password)
                SecureField("Senha nova", text: $new).textContentType(.newPassword)
                if let error { Text(error).foregroundStyle(.red) }
            } footer: {
                Text("Os outros aparelhos em que você entrou vão pedir a senha nova.")
            }
            Button("Trocar senha") { Task { await submit() } }
                .disabled(current.isEmpty || new.isEmpty || sending)
        }
        .navigationTitle("Trocar senha")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func submit() async {
        sending = true
        defer { sending = false }
        do {
            try await session.changePassword(current: current, new: new)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: "Não foi possível trocar a senha.")
        }
    }
}
