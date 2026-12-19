# Starter — guia para o agente

Monorepo: backend Go + Postgres (Fly.io), app iOS (SwiftUI) e Android (Compose).

> Este arquivo entra no contexto de **toda** chamada. Mantenha-o curto (< 150 linhas, cobrado pelo
> `make docs-check`). Detalhe vai nos `docs/`.

## Regras de leitura

1. **`Grep -n` antes de `Read`.** Ache a linha, depois leia a faixa.
2. **Arquivo > 800 linhas: sempre com `offset`/`limit`.**
3. **Não releia o que já leu nesta sessão.** Só o trecho que mudou.
4. **Screenshot só quando a resposta é visual.** A imagem fica no contexto até o fim da sessão.

## Onde está cada coisa nos docs

**Comece por `docs/04-current-slice.md`**: é um painel, com onde estamos e para onde ir. Dele, leia **só** o
que a tarefa pede:

- **Fatia em andamento** → `docs/slices/<n>-<slug>.md`.
- **Pendências** → `docs/pending/README.md` (índice) e **um arquivo por pendência**. Leia só o da tarefa.
- **Convenções** → `docs/conventions.md` (o detalhe do que este arquivo resume).
- **Plano** → `docs/03-roadmap.md`, uma linha por fatia.
- **Requisitos e permissões** → `docs/01-requirements.md`. **Arquitetura** → `docs/02-architecture.md`.
- **`docs/history/`** é arquivo morto: não leia por padrão.

**Tetos, cobrados pelo `make docs-check`**: CLAUDE.md e `04` 150 linhas, roadmap 300, índice de pendências
120, pendência 80. Passou do teto, o excesso vai para o roteiro ou para `history/`, nunca o teto para cima.

**ADRs** (`docs/adr/`, leia quando a decisão for o assunto): `01-pr-and-cicd` (fluxo de PR, o que o CI
verifica, o gate do deploy) · `02-observability` (liveness e readiness, o alarme, a sonda de fora) ·
`03-test-notebook` (o test notebook) · `04-roles` (permissões) · `05-expired-session` (a sessão morre num
lugar só) · `06-homolog` (o ensaio roda `ENV=prod`) · `07-read-cache` (a última tela sem internet) ·
`08-ui` (tela ou folha; vale para toda tela nova) · `09-generated-models` (os modelos saem do contrato) ·
`10-minimum-version` (aposentar versão antiga do app) · `11-translations` (texto de tela fora do código) ·
`12-email-confirmation` (confirmar o e-mail não tranca a porta) · `13-legal-pages` (privacidade e termos; dado novo
entra na política e no manifesto da Apple) ·
`14-push` (notificações: aviso novo se enfileira depois de gravar; sem credencial, o app nem oferece).

## Mapa do código

- **`backend/internal/api/`**: handlers HTTP. Cada domínio registra as próprias rotas (`<domínio>Routes`, no arquivo dele);
  o `router.go` só as chama.
- **`backend/internal/`**: `auth`, `authz` (permissões), `db/queries` (SQL) e `db/sqlc` (gerado, **não
  editar**), `health` (o vigia), `testfix` (a fila do notebook), `media`, `mail`, `alert`.
- **`backend/testnotebook/`**: os casos do notebook (`cases/`) e o que cada PR pede para retestar (`touched/`).
- **`backend/migrations/`**: SQL numerado. Migração nova nunca reescreve uma existente.
- **`ios/App/Sources/`**: `Core/` (`APIClient`, `AuthSession`, `ReadCache`, `Flags`) e `Features/<Domínio>/`.
- **`android/app/src/main/java/com/example/starter/`**: `data/` e `ui/`.
- **`scripts/smoke.sh`**: os fluxos principais. A regra de cada rota é testada em Go (`newAPI(t)`). **`ops/probe/`**: a sonda de fora.

**Mexeu no contrato, rode `make api-gen`**: os modelos dos dois apps são gerados (ADR 09). Schema novo entra em
`backend/app-models.json`. No app, chame os gerados com **argumento nomeado**: a ordem segue a struct do Go.

## Operação (fatos que custam caro redescobrir)

- **`make smoke` não sobe o servidor.** Sem o `make be-run`, tudo responde `000` e parece regressão.
- **Matar o servidor local:** `lsof -ti:8080 | xargs kill`. Sem isso o smoke roda contra um build antigo.
- **`make android-build` não executa os testes.** O que o CI roda é o `make android-test`.
- **Rota nova no Android pede a marca certa** (`@OpenRoute` / `@OptionalSession` / nenhuma): o
  `PublicRoutesTest` compara com o portão das rotas do backend.
- **Bandeira existe em três lugares**: `knownFlags` no `features.go` e `factoryDefaults` no `Flags.swift` e no
  `Flags.kt`. O `FlagParityTest` compara.
- **Permissão nova tem vários elos** (`docs/conventions.md`). O que se esquece é o `parseRole`.
- **Worker novo usa `db.WithAdvisoryLock` e roda na conexão da trava.** Pedir outra conexão ao mesmo pool de
  dentro dela trava todos os workers, com o `/healthz` verde. Há teste lendo os fontes.
- **`/healthz` é liveness e não toca o banco; `/readyz` é quem prova o banco** (ADR 02).
- **Mudou query, rode `make sqlc-gen` e `make sqlc-prepare`.** O sqlc não deduz tipo de parâmetro; o Postgres
  sim, e só em execução.
- **No smoke, sob `set -u`, cheque o status antes de extrair campo** do JSON, com a função `field()`.
- **Nunca desfaça sabotagem com `git checkout`**: ele leva junto o que ainda não foi commitado.

## CI e entrega (ADR 01)

- **Mudança entra por pull request**, e o deploy sai do merge.
- **Sete checks obrigatórios, exigidos por nome:** `test-backend`, `smoke`, `lint`, `build`, `test-ios`,
  `check`, `rules`. Nome exigido que deixa de existir trava o merge para sempre.
- **Nunca ponha `paths:` no `on:`.** Quem decide o que roda é o job `changes`.
- **O deploy espera o `/readyz` de cada máquina** responder com a versão deste build, e reverte sozinho.
- **Arquivo de código tem teto de 800 linhas** (`make size-check`): passou, divida por domínio.
- **Lint em zero.** Action nova entra fixada por SHA, com a tag em comentário ao lado.
- **O título do PR decide a versão do app**: `feat:` sobe o número do meio, o resto sobe o último.

## Convenções

- **Código todo em inglês; só comentário, commit e `docs/` em português.** Vale para nome (variável, função,
  tipo, teste, **arquivo**) e para texto: valor, tela, erro da API, log, caso do notebook. O `make lang-check` cobra.
- Prefixos de commit: `feat:` / `fix:` / `test:` / `docs:` / `ci:`.
- Trabalho em **fatias verticais** (backend + iOS + Android juntos), cada uma com roteiro em `docs/slices/`.
- **Mudança visível acrescenta ou ajusta caso no notebook** e declara o que retestar em
  `backend/testnotebook/touched/`.
- **Teste novo é sabotado uma vez**: quebre o código e confira que ele cai.
- O que ficou pendente vira arquivo em `docs/pending/`, com o como retomar.

## Targets úteis

`make compose-up`, `be-run`, `be-test`, `be-lint`, `smoke`, `ios-test`, `android-test`, `docs-check`,
`lang-check`, `test-impact`, `sqlc-gen`, `sqlc-prepare`. `make help` lista todos.
