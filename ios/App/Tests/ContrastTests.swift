import SwiftUI
import XCTest
@testable import Starter

/// O piso da WCAG para texto, 4,5:1, nos dois temas, e o alvo de toque (ADR 08). O gêmeo do
/// Android é o `ContrastTest.kt`.
final class ContrastTests: XCTestCase {
    private let texts: [(String, UIColor)] = [
        ("accent", UIColor(named: "AccentColor")!),
        ("error", UIColor(Palette.errorText)),
        ("supporting text", UIColor(Palette.supportingText)),
    ]
    private let backgrounds: [(String, UIColor)] = [
        ("screen", .systemBackground), ("list", .systemGroupedBackground), ("row", .secondarySystemGroupedBackground),
    ]

    func testEveryTextColorIsReadable() {
        for (theme, style) in [("light", UIUserInterfaceStyle.light), ("dark", .dark)] {
            let traits = UITraitCollection(userInterfaceStyle: style)
            for (name, text) in texts {
                for (place, background) in backgrounds {
                    let ratio = contrast(text.resolvedColor(with: traits), background.resolvedColor(with: traits))
                    XCTAssertGreaterThanOrEqual(ratio, 4.5, "\(theme), \(name) on \(place)")
                }
            }
        }
    }

    /// Cor do sistema escrita à mão escapa da medição de cima.
    func testScreensOnlyUsePaletteColors() throws {
        let other = try Regex(#"(foregroundStyle|foregroundColor)\((?!Palette\.)"#)
        XCTAssertNotNil("x.foregroundStyle(.red)".firstMatch(of: other), "the pattern broke")
        for (name, text) in try Fixture.screens() {
            XCTAssertNil(text.firstMatch(of: other), "\(name) uses a color that is not in the Palette")
        }
    }

    /// O botão que é só o ícone precisa do alvo de 44 pt, e ele não vem sozinho.
    func testIconOnlyButtonsHaveATouchTarget() throws {
        for (name, text) in try Fixture.screens() {
            XCTAssertFalse(text.contains(".labelStyle(.iconOnly)"), "\(name): put the icon in the label, with .touchTarget()")
            let lines = text.components(separatedBy: "\n")
            for (index, line) in lines.enumerated() where line.contains("Image(systemName:") {
                let next = index + 1 < lines.count ? lines[index + 1] : ""
                XCTAssertTrue((line + next).contains(".touchTarget()"), "\(name):\(index + 1)")
            }
        }
    }

    private func contrast(_ first: UIColor, _ second: UIColor) -> Double {
        let levels = [luminance(first), luminance(second)].sorted()
        return (levels[1] + 0.05) / (levels[0] + 0.05)
    }

    private func luminance(_ color: UIColor) -> Double {
        var (red, green, blue, alpha) = (CGFloat(0), CGFloat(0), CGFloat(0), CGFloat(0))
        color.getRed(&red, green: &green, blue: &blue, alpha: &alpha)
        let linear = [red, green, blue].map { $0 <= 0.04045 ? $0 / 12.92 : pow(($0 + 0.055) / 1.055, 2.4) }
        return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
    }
}
