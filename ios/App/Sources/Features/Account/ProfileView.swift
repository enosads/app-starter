import SwiftUI

struct ProfileView: View {
    @Environment(AuthSession.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var signingIn = false
    @State private var notebookError: String?

    var body: some View {
        NavigationStack {
            List {
                if let user = session.user {
                    account(user)
                } else {
                    Section {
                        Button("Entrar") { signingIn = true }
                    } footer: {
                        Text("Dá para ler os avisos sem conta.")
                    }
                }
            }
            .navigationTitle("Perfil")
            .sheet(isPresented: $signingIn) { SignInSheet() }
            .alert("Caderno de testes", isPresented: Binding(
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
            VStack(alignment: .leading) {
                Text(user.name).font(.headline)
                Text(user.email).foregroundStyle(.secondary)
            }
        }
        if user.can(.tests) {
            Section {
                Button("Caderno de testes", systemImage: "checklist") { Task { await openNotebook() } }
            }
        }
        Section {
            NavigationLink("Trocar senha") { ChangePasswordView() }
            NavigationLink("Excluir conta") { DeleteAccountView() }
            Button("Sair", role: .destructive) { Task { await session.signOut() } }
        }
    }

    private func openNotebook() async {
        do {
            openURL(try await session.testNotebookURL())
        } catch {
            notebookError = error.screenPhrase(fallback: "Não deu para abrir o caderno agora. Tente de novo.")
        }
    }
}
