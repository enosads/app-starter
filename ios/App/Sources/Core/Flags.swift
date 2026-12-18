import Foundation
import Observation

/// As bandeiras de recurso: o que já está construído e ainda não deve aparecer, ligado
/// sem publicar versão nova.
///
/// A bandeira é de **apresentação**: desligada, ela esconde a tela. Não revoga permissão
/// e não para o servidor de servir a rota.
///
/// # Quem acrescenta ou apaga uma bandeira
///
/// São três arquivos no mesmo commit: `factoryDefaults` aqui, `factoryDefaults` no
/// `Flags.kt` do Android e `knownFlags` no `features.go`. O `FlagParityTest` do Android
/// compara os três. Bandeira que fica ligada para sempre vira dois caminhos de código:
/// quando o recurso entrar de vez, apague-a.
enum Flags {
    /// Chave → valor de fábrica: o que vale antes de o servidor falar, e o que volta a
    /// valer se ele parar de mandar a chave. O teste de paridade lê este literal.
    static let factoryDefaults: [String: Bool] = [
        "note_share": false,
    ]

    /// Compartilhar um aviso.
    static var noteShare: Bool { FeatureFlags.shared.isOn("note_share") }
}

/// O último valor conhecido de cada bandeira, guardado neste aparelho.
///
/// Responde nesta ordem: o que o servidor disse da última vez, senão o valor de fábrica.
/// Não existe "ainda não sei". Chave que o app não conhece é ignorada.
@Observable
final class FeatureFlags {
    static let shared = FeatureFlags()
    private static let storageKey = "feature_flags"

    private let defaults: UserDefaults
    private var remote: [String: Bool]

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        remote = defaults.dictionary(forKey: Self.storageKey) as? [String: Bool] ?? [:]
    }

    func isOn(_ key: String) -> Bool {
        remote[key] ?? Flags.factoryDefaults[key] ?? false
    }

    /// Guarda o mapa inteiro, e não um merge: chave que o servidor deixou de mandar tem
    /// de voltar ao valor de fábrica.
    func apply(_ values: [String: Bool]) {
        remote = values
        defaults.set(values, forKey: Self.storageKey)
    }
}
