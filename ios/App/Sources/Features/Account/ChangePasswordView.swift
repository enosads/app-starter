import SwiftUI

struct ChangePasswordView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var current = ""
    @State private var new = ""
    @State private var error: String?
    @State private var sending = false

    private var hasPassword: Bool { session.user?.hasPassword != false }
    private var title: String { hasPassword ? String(localized: "Change password") : String(localized: "Create password") }

    var body: some View {
        Form {
            Section {
                if hasPassword {
                    SecureField("Current password", text: $current).textContentType(.password)
                }
                SecureField("New password", text: $new).textContentType(.newPassword)
                if let error { Text(error).foregroundStyle(Palette.errorText) }
            } footer: {
                Text("The other devices you signed in on will ask for the new password.")
            }
            Button(title) { Task { await submit() } }
                .disabled((hasPassword && current.isEmpty) || new.isEmpty || sending)
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
    }

    private func submit() async {
        sending = true
        defer { sending = false }
        do {
            try await session.changePassword(current: hasPassword ? current : nil, new: new)
            dismiss()
        } catch {
            self.error = error.screenPhrase(fallback: String(localized: "Could not change the password."))
        }
    }
}
