# ADR 11 — Os textos moram fora do código

> **Status**: aceita

Texto escrito dentro da tela prende o app a um idioma, e tirá-lo depois é mexer em todas as telas de uma vez. O template
nasce com um idioma só, o inglês, e com o caminho do segundo pronto.

## 1. Onde mora cada texto

| onde | arquivo | a chave |
|---|---|---|
| iPhone | `ios/App/Resources/Localizable.xcstrings` | o texto em inglês, como está no código |
| Android | `android/app/src/main/res/values/strings.xml` | um nome |
| API | `backend/internal/i18n/catalogs/<idioma>.json` | o texto em inglês, como está no código |

- **iPhone**: `Text("Sign in")` já se traduz. Fora da tela, `String(localized: "…")`. O `make ios-strings` põe no catálogo
  o que o compilador encontrou.
- **Android**: `stringResource(R.string.sign_in)`. A camada de dados não tem tela, e devolve um `UiText`.
- **API**: o handler escreve em inglês, e a tradução acontece **na saída**, para todo erro, pelo `Accept-Language`. Os
  dois apps mandam o idioma do aparelho.

## 2. Para acrescentar um idioma

1. Android: copie o `strings.xml` para `values-<idioma>/` e traduza.
2. iPhone: no Xcode, abra o `Localizable.xcstrings`, **+**, e o idioma. Ponha-o em `CFBundleLocalizations`, no
   `project.yml`.
3. API: um `<idioma>.json` em `catalogs/`.

Para o app ter **um** idioma que não é o inglês, ele continua sendo só mais um: o código segue em inglês, e quem lê
recebe a tradução.

## 3. O que reprova

- Texto escrito à mão numa tela do Android, ou idioma com texto faltando (`TranslationsTest`).
- Texto que não está no catálogo do iPhone, ou sem tradução num idioma do catálogo (`make ios-strings-check`).
- Tradução da API com `%s` a mais ou a menos.

## 4. Frase inteira, nunca pedaços

"No connection" + "showing what you saw" + "yesterday" não se traduz: a ordem das palavras muda. Cada caso é uma frase,
com o valor dentro.
