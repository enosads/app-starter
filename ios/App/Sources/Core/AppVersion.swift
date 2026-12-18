import Foundation

/// A versão deste app contra a mínima que o servidor aceita (ADR 10).
enum AppVersion {
    static var installed: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"
    }

    /// Número a número: como texto, `1.10` viria antes de `1.9`.
    static func isBelow(_ installed: String, minimum: String) -> Bool {
        let (ours, theirs) = (parts(installed), parts(minimum))
        for index in 0 ..< max(ours.count, theirs.count) {
            let (our, their) = (index < ours.count ? ours[index] : 0, index < theirs.count ? theirs[index] : 0)
            if our != their { return our < their }
        }
        return false
    }

    private static func parts(_ version: String) -> [Int] {
        version.split(separator: ".").map { Int($0) ?? 0 }
    }
}
