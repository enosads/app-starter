import SwiftUI
import UIKit

/// As cores de texto do app (ADR 08). As do sistema não servem de letra: no tema claro, `.red`
/// dá 3,6:1 sobre branco e `.secondary`, 3,4:1, e o piso da WCAG é 4,5:1.
///
/// Cor nova de texto entra aqui e no `ContrastTests`. O `.foregroundStyle` só usa estas.
enum Palette {
    static let errorText = Color(uiColor: UIColor(light: 0xB3261E, dark: 0xFF8A80))
    static let supportingText = Color(uiColor: UIColor(light: 0x5F5F66, dark: 0xB0B0B8))
}

private extension UIColor {
    convenience init(light: Int, dark: Int) {
        self.init { traits in
            let hex = traits.userInterfaceStyle == .dark ? dark : light
            return UIColor(
                red: CGFloat(hex >> 16 & 0xFF) / 255, green: CGFloat(hex >> 8 & 0xFF) / 255,
                blue: CGFloat(hex & 0xFF) / 255, alpha: 1
            )
        }
    }
}

extension View {
    /// O alvo de 44 pt que a Apple pede, para o ícone que é ele mesmo o botão. Vai **dentro** do
    /// rótulo: por fora do botão, o quadro cresce e o toque não.
    func touchTarget() -> some View {
        frame(minWidth: 44, minHeight: 44).contentShape(.rect)
    }
}
