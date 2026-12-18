import Foundation

// Os modelos da API saem do contrato do backend, em `GeneratedModels.swift` (ADR 09). Aqui
// mora o que o app acrescenta a eles.

/// As permissões (ADR 04). `admin` contém as demais. O teste `RoleParityTests` confere
/// esta lista com o `parseRole` do backend.
enum Role: String, CaseIterable {
    case admin
    case publish
    case tests
}

extension User {
    /// `roles` é texto cru, e não `[Role]`: permissão nova no servidor não pode derrubar a
    /// leitura da conta num app antigo.
    func can(_ role: Role) -> Bool {
        roles.contains(role.rawValue) || roles.contains(Role.admin.rawValue)
    }
}

/// Erro da API no formato RFC 9457 (Problem Details).
struct APIProblem: Codable {
    /// URI do tipo do problema, ex.: `/errors/invalid-credentials`.
    let type: String?
    /// A mensagem desta ocorrência: é a que vai para a tela.
    let detail: String?
    var errors: [FieldError]?

    struct FieldError: Codable {
        let message: String?
    }

    /// O texto do Huma. O `TestUnknownFieldMessage` do backend o prende.
    static let unknownField = "unexpected property"
    static var outdatedServer: String {
        String(localized: "The server does not know part of this screen yet. Try again later.")
    }


    /// A frase para a tela. Quando **tudo** o que o servidor recusou é campo que ele não
    /// conhece, o dado está certo e quem está atrasado é ele.
    var screenPhrase: String? {
        guard let errors, !errors.isEmpty, errors.allSatisfy({ $0.message == Self.unknownField }) else { return detail }
        return Self.outdatedServer
    }

    /// Código estável, extraído do `type`. Ex.: `invalid_credentials`.
    var code: String {
        guard let slug = type?.split(separator: "/").last else { return "unknown" }
        return slug.replacingOccurrences(of: "-", with: "_")
    }
}
