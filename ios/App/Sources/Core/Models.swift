import Foundation

// As chaves não são convertidas por estratégia: cada modelo declara `CodingKeys` em
// snake_case, para o contrato estar escrito onde se lê.

/// As permissões (ADR 04). `admin` contém as demais. O teste `RoleParityTests` confere
/// esta lista com o `parseRole` do backend.
enum Role: String, CaseIterable {
    case admin
    case publish
    case tests
}

struct User: Codable, Equatable {
    let id: UUID
    let name: String
    let email: String
    /// Texto cru, e não `[Role]`: permissão nova no servidor não pode derrubar a
    /// leitura da conta num app antigo.
    let roles: [String]

    func can(_ role: Role) -> Bool {
        roles.contains(role.rawValue) || roles.contains(Role.admin.rawValue)
    }
}

struct Session: Codable {
    let accessToken: String
    let refreshToken: String
    let user: User

    enum CodingKeys: String, CodingKey {
        case accessToken = "access_token"
        case refreshToken = "refresh_token"
        case user
    }
}

/// O que o app busca no boot, com ou sem conta.
struct AppInfo: Codable {
    let features: [String: Bool]
}

struct Note: Codable, Identifiable, Equatable {
    let id: UUID
    let title: String
    let body: String
    let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, title, body
        case createdAt = "created_at"
    }
}

struct NotePage: Codable {
    let notes: [Note]
    let nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case notes
        case nextCursor = "next_cursor"
    }
}

/// Erro da API no formato RFC 9457 (Problem Details).
struct APIProblem: Codable {
    /// URI do tipo do problema, ex.: `/errors/invalid-credentials`.
    let type: String?
    /// A mensagem em português desta ocorrência: é a que vai para a tela.
    let detail: String?

    /// Código estável, extraído do `type`. Ex.: `invalid_credentials`.
    var code: String {
        guard let slug = type?.split(separator: "/").last else { return "unknown" }
        return slug.replacingOccurrences(of: "-", with: "_")
    }
}
