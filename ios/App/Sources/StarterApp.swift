import SwiftUI

@main
struct StarterApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var session = AuthSession()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(session)
                // Ao abrir e a cada volta do segundo plano: é assim que uma bandeira
                // ligada agora chega a quem já está com o app aberto.
                .onChange(of: scenePhase, initial: true) { _, phase in
                    if phase == .active {
                        Task { await session.refresh() }
                        Task { await Notifications.shared.refresh() }
                    }
                }
        }
    }
}

struct RootView: View {
    private enum Tab { case notes, profile }

    @Environment(AuthSession.self) private var session
    @State private var tab = Tab.notes
    private let notifications = Notifications.shared

    var body: some View {
        if let release = session.requiredUpdate {
            UpdateRequiredView(storeURL: release.storeUrl.flatMap { URL(string: $0) })
        } else {
            tabs
        }
    }

    private var tabs: some View {
        TabView(selection: $tab) {
            NotesView()
                .tabItem { Label("Notes", systemImage: "megaphone") }
                .tag(Tab.notes)
            ProfileView()
                .tabItem { Label("Profile", systemImage: "person.crop.circle") }
                .tag(Tab.profile)
        }
        .onChange(of: notifications.deviceToken) { Task { await session.registerDevice() } }
        // A notificação tocada (ADR 14). Tela nova que se abra por ela entra aqui; nome que este
        // app não conhece só abre o app.
        .onChange(of: notifications.screenToOpen, initial: true) { _, screen in
            if screen == "notes" { tab = .notes }
            notifications.screenToOpen = nil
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
