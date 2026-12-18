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
                SecureField("Current password", text: $current).textContentType(.password)
                SecureField("New password", text: $new).textContentType(.newPassword)
                if let error { Text(error).foregroundStyle(Palette.errorText) }
            } footer: {
                Text("The other devices you signed in on will ask for the new password.")
            }
            Button("Change password") { Task { await submit() } }
                .disabled(current.isEmpty || new.isEmpty || sending)
        }
        .navigationTitle("Change password")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func submit() async {
        sending = true
        defer { sending = false }
        do {
            try await session.changePassword(current: current, new: new)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: String(localized: "Could not change the password."))
        }
    }
}
