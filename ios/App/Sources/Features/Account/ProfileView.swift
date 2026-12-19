import SwiftUI

struct ProfileView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var signingIn = false
    @State private var editing = false
    private let notifications = Notifications.shared
    @State private var notebookError: String?

    var body: some View {
        NavigationStack {
            List {
                if let user = session.user {
                    account(user)
                } else {
                    Section {
                        Button("Sign in") { signingIn = true }
                    } footer: {
                        Text("You can read the notes without an account.")
                    }
                }
                Section {
                    Link("Privacy policy", destination: Config.privacyURL)
                    Link("Terms of use", destination: Config.termsURL)
                }
            }
            .navigationTitle("Profile")
            .sheet(isPresented: $signingIn) { SignInSheet() }
            .sheet(isPresented: $editing) { EditProfileSheet() }
            .alert("Test notebook", isPresented: Binding(
                get: { notebookError != nil }, set: { if !$0 { notebookError = nil } }
            )) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(notebookError ?? "")
            }
        }
    }

    @ViewBuilder
    private func account(_ user: User) -> some View {
        Section {
            HStack(spacing: 12) {
                Avatar(url: user.photoUrl, name: user.name, size: 56)
                VStack(alignment: .leading) {
                    Text(user.name).font(.headline)
                    Text(user.email).foregroundStyle(Palette.supportingText)
                }
            }
            .accessibilityElement(children: .combine)
            Button("Edit profile") { editing = true }
            if !user.emailVerified {
                NavigationLink("Confirm email") { ConfirmEmailView(email: user.email) }
            }
        }
        if notifications.offered, let permission = notifications.permission, permission != .allowed {
            Section {
                Button("Turn on notifications", systemImage: "bell") { Task { await notifications.turnOn() } }
            } footer: {
                Text(permission == .denied
                    ? "They are blocked for this app. The button opens the system settings."
                    : "You are told when there is a new note.")
            }
        }
        if user.can(.tests) {
            Section {
                if user.can(.admin) {
                    NavigationLink { AdminView() } label: { Label("Administration", systemImage: "gearshape") }
                }
                Button("Test notebook", systemImage: "checklist") { Task { await openNotebook() } }
            }
        }
        Section {
            NavigationLink(user.hasPassword ? "Change password" : "Create password") { ChangePasswordView() }
            NavigationLink("Delete account") { DeleteAccountView() }
            Button("Sign out", role: .destructive) { Task { await session.signOut() } }
        }
    }

    private func openNotebook() async {
        do {
            openURL(try await session.testNotebookURL())
        } catch {
            notebookError = error.screenPhrase(fallback: String(localized: "Could not open the notebook right now. Try again."))
        }
    }
}
