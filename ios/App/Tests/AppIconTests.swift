import XCTest

final class AppIconTests: XCTestCase {
    /// Sem ícone o app compila e abre, e é só a App Store que recusa, no envio.
    func testTheAppShipsAnIcon() {
        let icons = Bundle.main.object(forInfoDictionaryKey: "CFBundleIcons") as? [String: Any]
        let primary = icons?["CFBundlePrimaryIcon"] as? [String: Any]
        XCTAssertEqual(primary?["CFBundleIconName"] as? String, "AppIcon")
    }
}
