import ImageIO
import SwiftUI
import UIKit

/// A foto da pessoa, ou a inicial dela enquanto não há foto.
struct Avatar: View {
    let url: String?
    let name: String
    var picked: UIImage?
    let size: CGFloat

    var body: some View {
        Group {
            if let picked {
                Image(uiImage: picked).resizable().scaledToFill()
            } else if let url = url.flatMap(URL.init) {
                AsyncImage(url: url) { $0.resizable().scaledToFill() } placeholder: { initial }
            } else {
                initial
            }
        }
        .frame(width: size, height: size)
        .clipShape(.circle)
        .accessibilityHidden(true)
    }

    private var initial: some View {
        ZStack {
            Circle().fill(Color(uiColor: .tertiarySystemFill))
            Text(name.prefix(1).uppercased()).font(.title2)
        }
    }
}

enum AvatarImage {
    /// O lado maior, em pixels: sobra para um círculo de tela e cabe em poucas dezenas de KB.
    static let maxSide = 640

    /// Reduz e regrava em JPEG. Regravar também tira o que a câmera anota no arquivo, como o lugar
    /// da foto.
    static func jpeg(from original: Data) -> Data? {
        guard let source = CGImageSourceCreateWithData(original as CFData, nil),
              let small = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                  kCGImageSourceCreateThumbnailFromImageAlways: true,
                  kCGImageSourceCreateThumbnailWithTransform: true,
                  kCGImageSourceThumbnailMaxPixelSize: maxSide,
              ] as CFDictionary)
        else { return nil }
        return UIImage(cgImage: small).jpegData(compressionQuality: 0.85)
    }
}
