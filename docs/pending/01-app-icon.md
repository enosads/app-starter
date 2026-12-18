# Pendência 1 — O ícone do app

**Estado: aberta.** Índice em [README](README.md).

**O que falta:** a arte do ícone nos dois apps. Enquanto falta, eles compilam e rodam com o ícone padrão do sistema,
mas a App Store Connect recusa o envio.

**Quem destrava:** o dono do produto, com a arte em 1024 × 1024, sem transparência.

**Como retomar:**

- **iOS:** ponha o PNG em `ios/App/Resources/Assets.xcassets/AppIcon.appiconset/` e acrescente `"filename"` à
  imagem do `Contents.json`.
- **Android:** gere o ícone adaptável pelo *Image Asset Studio* do Android Studio e declare `android:icon` no
  `AndroidManifest.xml`.
