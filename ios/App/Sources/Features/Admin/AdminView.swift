import SwiftUI

/// Gestão é destino, e não tarefa: tudo aqui é tela empilhada (ADR 08).
struct AdminView: View {
    var body: some View {
        List {
            NavigationLink { PeopleView() } label: { Label("People", systemImage: "person.2") }
            NavigationLink { FeaturesView() } label: { Label("Features", systemImage: "switch.2") }
            NavigationLink { CrashesView() } label: { Label("Crashes", systemImage: "exclamationmark.triangle") }
        }
        .navigationTitle("Administration")
    }
}

private struct PeopleView: View {
    @State private var model = AdminModel()
    @State private var query = ""

    var body: some View {
        List {
            if let error = model.error { Text(error).foregroundStyle(Palette.errorText) }
            ForEach(model.accounts) { account in
                NavigationLink { PersonView(model: model, id: account.id) } label: { row(account) }
            }
            if model.nextCursor != nil {
                Button("Load more") { Task { await model.loadMore() } }
            }
        }
        .overlay {
            if model.loaded, model.accounts.isEmpty { ContentUnavailableView.search }
        }
        .navigationTitle("People")
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Name or email")
        .textInputAutocapitalization(.never)
        .autocorrectionDisabled()
        .refreshable { await model.search(query) }
        .task(id: query) {
            // Uma busca por palavra, e não por letra.
            if model.loaded { try? await Task.sleep(for: .milliseconds(300)) }
            if !Task.isCancelled { await model.search(query) }
        }
    }

    private func row(_ account: Account) -> some View {
        HStack(spacing: 12) {
            Avatar(url: account.photoUrl, name: account.name, size: 40)
            VStack(alignment: .leading) {
                Text(account.name)
                Text(account.email).font(.footnote).foregroundStyle(Palette.supportingText)
                if !account.roles.isEmpty {
                    Text(Role.allCases.filter { account.roles.contains($0.rawValue) }.map(\.title).formatted(.list(type: .and)))
                        .font(.footnote).foregroundStyle(Palette.supportingText)
                }
            }
        }
        .accessibilityElement(children: .combine)
    }
}

private struct PersonView: View {
    let model: AdminModel
    let id: Account.ID

    @Environment(AuthSession.self) private var session

    var body: some View {
        List {
            if let error = model.error { Text(error).foregroundStyle(Palette.errorText) }
            if let account = model.accounts.first(where: { $0.id == id }) {
                Section {
                    ForEach(Role.allCases, id: \.self) { role in
                        Toggle(isOn: Binding(
                            get: { account.roles.contains(role.rawValue) },
                            set: { on in Task { await model.change(role, of: account, granted: on) } }
                        )) {
                            Text(role.title)
                            Text(role.explanation)
                        }
                        // O servidor também recusa: o app nunca fica sem nenhum admin.
                        .disabled(role == .admin && account.id == session.user?.id)
                    }
                } header: {
                    Text(account.email).textCase(nil)
                } footer: {
                    Text("Changes take effect right away.")
                }
                .navigationTitle(account.name)
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .onDisappear { model.error = nil }
    }
}

private struct FeaturesView: View {
    @Environment(AuthSession.self) private var session
    @State private var model = AdminModel()

    var body: some View {
        List {
            if let error = model.error { Text(error).foregroundStyle(Palette.errorText) }
            Section {
                ForEach(model.features, id: \.key) { feature in
                    Toggle(feature.key, isOn: Binding(
                        get: { model.isOn(feature) },
                        set: { on in
                            Task {
                                await model.turn(feature, on: on)
                                await session.refresh()
                            }
                        }
                    ))
                }
            } footer: {
                Text("Shows or hides the feature for everyone, the next time they open the app.")
            }
        }
        .navigationTitle("Features")
        .refreshable { await model.loadFeatures() }
        .task { await model.loadFeatures() }
    }
}

extension Role {
    var title: String {
        switch self {
        case .admin: String(localized: "Administrator")
        case .publish: String(localized: "Publish notes")
        case .tests: String(localized: "Test the app")
        }
    }

    var explanation: String {
        switch self {
        case .admin: String(localized: "Can do everything, including changing permissions.")
        case .publish: String(localized: "Writes and deletes notes.")
        case .tests: String(localized: "Opens the test notebook.")
        }
    }
}
