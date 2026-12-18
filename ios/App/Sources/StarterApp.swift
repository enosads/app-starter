import SwiftUI

@main
struct StarterApp: App {
    @State private var session = AuthSession()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(session)
                // Ao abrir e a cada volta do segundo plano: é assim que uma bandeira
                // ligada agora chega a quem já está com o app aberto.
                .onChange(of: scenePhase, initial: true) { _, phase in
                    if phase == .active { Task { await session.refresh() } }
                }
        }
    }
}

struct RootView: View {
    @Environment(AuthSession.self) private var session

    var body: some View {
        if let release = session.requiredUpdate {
            UpdateRequiredView(storeURL: release.storeUrl.flatMap { URL(string: $0) })
        } else {
            tabs
        }
    }

    private var tabs: some View {
        TabView {
            NotesView()
                .tabItem { Label("Notes", systemImage: "megaphone") }
            ProfileView()
                .tabItem { Label("Profile", systemImage: "person.crop.circle") }
        }
        // A sessão expirada sobe **por cima** da tela, e mora aqui para valer em todas
        // (ADR 05). Fechar sem entrar é desistir da conta neste aparelho.
        .sheet(isPresented: Binding(
            get: { session.expired },
            set: { if !$0, session.expired { Task { await session.giveUp() } } }
        )) {
            SignInSheet(expired: true)
        }
    }
}
