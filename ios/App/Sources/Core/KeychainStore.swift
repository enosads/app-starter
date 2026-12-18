import Foundation
import Security

/// O Keychain recusou a gravação. Gravação que falha calada é um app que parece logado
/// com um token que não existe: por isso `save` lança.
struct KeychainError: UserFacingError, Equatable {
    let operation: String
    let status: OSStatus

    var errorDescription: String? {
        String(localized: "Could not save your session on this device. Try again.")
    }
}

/// Onde o `APIClient` guarda os tokens. Protocolo para o teste trocar o Keychain, que
/// um bundle sem assinatura não alcança, por um dicionário.
protocol TokenVault: Sendable {
    func read(_ key: String) -> String?
    func save(_ value: String, key: String) throws
    func delete(_ key: String)
}

struct KeychainStore: TokenVault {
    private let service = Bundle.main.bundleIdentifier ?? "com.example.starter"

    private func query(_ key: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: key,
        ]
    }

    /// Update primeiro, porque o item quase sempre já existe. Só `errSecItemNotFound`
    /// autoriza o add; qualquer outra resposta é falha de verdade.
    func save(_ value: String, key: String) throws {
        let data = Data(value.utf8)
        let status = SecItemUpdate(
            query(key) as CFDictionary, [kSecValueData as String: data] as CFDictionary
        )
        if status == errSecSuccess { return }
        guard status == errSecItemNotFound else {
            throw KeychainError(operation: "SecItemUpdate", status: status)
        }
        var item = query(key)
        item[kSecValueData as String] = data
        item[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
        let addStatus = SecItemAdd(item as CFDictionary, nil)
        guard addStatus == errSecSuccess else {
            throw KeychainError(operation: "SecItemAdd", status: addStatus)
        }
    }

    func read(_ key: String) -> String? {
        var request = query(key)
        request[kSecReturnData as String] = true
        request[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: AnyObject?
        guard SecItemCopyMatching(request as CFDictionary, &result) == errSecSuccess,
              let data = result as? Data
        else { return nil }
        return String(data: data, encoding: .utf8)
    }

    func delete(_ key: String) {
        SecItemDelete(query(key) as CFDictionary)
    }
}
