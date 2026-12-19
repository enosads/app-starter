# ADR 16 — O app que cai avisa, sem SDK de terceiro

> **Status**: aceita

O vigia do servidor ([ADR 02](02-observability.md)) não vê o app fechar na cara da pessoa. As lojas mostram as falhas, mas
com um dia ou mais de atraso, só de quem aceitou compartilhar, e num painel que ninguém abre.

## 1. A decisão

O app conta ao **próprio servidor**, na abertura seguinte, por `POST /v1/crashes`.

- **iPhone:** quem percebe a queda é o sistema, pelo MetricKit. Ele entrega cada diagnóstico uma vez, e o que não saiu do
  aparelho fica guardado. **No simulador não vem nada.**
- **Android:** o app escreve a pilha num arquivo ao cair, e o sistema segue com a vez dele.

O servidor soma as iguais. A falha **nova** vira `log.Error`, e é ele que toca o alarme; a repetida só conta. A lista fica em
Perfil → Administration → Crashes, e some depois de 90 dias sem acontecer.

## 2. O que vai, e o que não vai

Vão o tipo da falha, a pilha, a versão do app e a do sistema. **Não vai a mensagem do erro**, que pode levar o que a pessoa
digitou, **nem quem é a pessoa**.

Só as linhas do app levam posição. As do sistema mudam a cada versão dele, e separariam a mesma falha em várias.

## 3. Ler a pilha

- **Android:** já vem com arquivo e linha, porque o build não troca os nomes (`proguard-rules.pro`).
- **iPhone:** vem o endereço dentro do app. Com o arquivo do build (Xcode → *Organizer* → *Archives*):

  ```bash
  atos -arch arm64 -o Starter.app.dSYM/Contents/Resources/DWARF/Starter -offset 0x1f30
  ```

## 4. O que se aceita

- **A rota é aberta**, porque o app cai também sem conta. Um estranho pode inventar relatos: há limite por IP e um teto de
  50 falhas novas por dia, o que segura a tabela e o alarme.
- **Quem cai ao abrir e nunca mais abre não é contado.** Esse caso fica com o painel das lojas.
- **Travamento (ANR) e falha de código nativo no Android** também só aparecem no Google Play.

## 5. O que foi descartado

Sentry ou Crashlytics nos apps. Dão a pilha já traduzida e mais contexto, e custam um SDK, um terceiro que recebe dado das
pessoas, a declaração dele nas lojas e mais uma conta para criar a cada app. Se o seu app precisar, o ponto de troca é um
arquivo por app: `CrashReporter`.
