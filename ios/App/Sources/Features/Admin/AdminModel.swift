import Foundation
import Observation

/// A administração. Só o servidor decide quem pode: esconder a tela é conforto.
@MainActor
@Observable
final class AdminModel {
    private(set) var accounts: [Account] = []
    private(set) var nextCursor: String?
    private(set) var features: [Feature] = []
    private(set) var crashes: [Crash] = []
    private(set) var loaded = false
    var error: String?

    private let api: APIClient
    private var query = ""

    init(api: APIClient = .shared) { self.api = api }

    // MARK: - Pessoas

    func search(_ text: String) async {
        do {
            let page: AccountPage = try await api.get("/v1/admin/users", query: ["query": text], auth: .required)
            query = text
            accounts = page.accounts
            nextCursor = page.nextCursor
            loaded = true
            error = nil
        } catch {
            report(error, fallback: String(localized: "Could not load the people."))
        }
    }

    func loadMore() async {
        guard let cursor = nextCursor else { return }
        nextCursor = nil
        do {
            let page: AccountPage = try await api.get(
                "/v1/admin/users", query: ["query": query, "cursor": cursor], auth: .required
            )
            accounts += page.accounts
            nextCursor = page.nextCursor
        } catch {
            nextCursor = cursor
            report(error, fallback: String(localized: "Could not load the people."))
        }
    }

    /// A chave da tela lê o que o servidor respondeu: recusado, ela volta sozinha.
    func change(_ role: Role, of account: Account, granted: Bool) async {
        do {
            let path = "/v1/admin/users/\(account.id.uuidString.lowercased())/roles/\(role.rawValue)"
            let updated: Account = try await api.send(granted ? "PUT" : "DELETE", path)
            accounts = accounts.map { $0.id == updated.id ? updated : $0 }
            error = nil
        } catch {
            report(error, fallback: String(localized: "Could not change the permission."))
        }
    }

    // MARK: - Recursos

    func loadFeatures() async {
        do {
            let list: FeatureList = try await api.get("/v1/admin/features", auth: .required)
            features = list.features
            error = nil
        } catch {
            report(error, fallback: String(localized: "Could not load the features."))
        }
    }

    /// O que vale para quem usa o app: sem nada gravado, o valor de fábrica.
    func isOn(_ feature: Feature) -> Bool { feature.enabled ?? Flags.factoryDefaults[feature.key] ?? false }

    func turn(_ feature: Feature, on: Bool) async {
        do {
            let _: APIClient.Empty = try await api.send(
                "PUT", "/v1/features/\(feature.key)", body: FeatureRequest(enabled: on)
            )
            features = features.map { $0.key == feature.key ? Feature(key: $0.key, enabled: on) : $0 }
            error = nil
        } catch {
            report(error, fallback: String(localized: "Could not change the feature."))
        }
    }

    // MARK: - Falhas

    func loadCrashes() async {
        do {
            let list: CrashList = try await api.get("/v1/admin/crashes", auth: .required)
            crashes = list.crashes
            loaded = true
            error = nil
        } catch {
            report(error, fallback: String(localized: "Could not load the crashes."))
        }
    }

    private func report(_ error: Error, fallback: String) {
        if !error.isCancellation { self.error = error.screenPhrase(fallback: fallback) }
    }
}
