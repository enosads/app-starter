# Pendência 1 — A arte do ícone

**Estado: aberta.** Índice em [README](README.md).

**O que falta:** a arte do ícone nos dois apps. Hoje eles levam um provisório, que a App Store Connect aceita no envio e
que não serve para publicar.

**Quem destrava:** o dono do produto, com a arte em 1024 × 1024, sem transparência.

**Como retomar:**

- **iOS:** troque o `AppIcon.png` em `ios/App/Resources/Assets.xcassets/AppIcon.appiconset/`. O `AppIconTests` confere o
  tamanho e a falta de transparência.
- **Android:** troque o `ic_launcher_foreground.xml` e a cor em `values/colors.xml`, à mão ou pelo *Image Asset Studio*.
