# 2 — Arquitetura

O desenho geral. O porquê das escolhas está nas [ADRs](adr/).

## As peças

| Peça | Com o quê | Onde roda |
|---|---|---|
| API e workers | Go, chi + Huma, pgx, sqlc. **Um binário só** | Fly.io, uma máquina sempre acordada |
| Banco | Postgres 18, migrado pelo próprio binário no boot | um cluster por ambiente |
| iOS | SwiftUI, projeto gerado pelo XcodeGen | TestFlight e App Store |
| Android | Compose, Retrofit, kotlinx.serialization | Play |
| Notificações | direto na Apple (APNs) e no Google (FCM), por uma fila no Postgres | — |
| Mídia | Cloudflare R2, com envio direto do aparelho por URL assinada | — |
| Sonda de fora | Cloudflare Worker | fora do Fly, de propósito |

Não há fila nem cache à parte: o que precisa de fila usa uma tabela e um worker dentro do mesmo processo.

## Uma requisição

1. O chi aplica recuperação de pânico, log e limite por IP nas rotas de conta.
   O IP sai do cabeçalho que `CLIENT_IP_HEADER` nomeia, e de nenhum outro: cabeçalho qualquer pessoa escreve.
2. O portão da rota decide: sem marca é aberta; `optionalAuth` lê a sessão se houver e **nunca** responde
   401; `authenticated` exige sessão.
3. O Huma valida o corpo contra o tipo Go e gera o OpenAPI do mesmo lugar (`/docs`).
4. O handler pergunta ao `authz` se a pessoa pode, e chama a query do sqlc.
5. Erro sai como Problem Details (RFC 9457): `type` estável para o app decidir, `detail` em inglês para a
   tela.

## Sessão

Token de acesso JWT de vida curta e refresh token de uso único, guardado como hash. Cada renovação troca o
par, e **reusar um refresh já trocado derruba todas as sessões da pessoa**: é sinal de roubo. Por isso os apps
serializam a renovação. Trocar a senha encerra todas as sessões.

## Banco

- Migrações em `backend/migrations/`, numeradas e embutidas no binário. Nunca se reescreve uma que já rodou.
- O banco guarda a **impressão** (hash) de cada migração aplicada. Duas branches que criem a mesma `0042` com
  conteúdos diferentes não passam em silêncio: o `/readyz` responde 503 e o deploy volta.
- As consultas são SQL em `internal/db/queries/`, e o sqlc gera o Go. O `make sqlc-prepare` manda o Postgres
  preparar cada uma, inclusive as que nenhum teste executa.

## Workers

Goroutines no processo da API, cada uma atrás de uma trava do Postgres (`db.WithAdvisoryLock`): com duas
máquinas no ar, só uma trabalha. O trabalho roda **na conexão da trava**, e cada passada bate o ponto no vigia
([ADR 02](adr/02-observability.md)).

## Os apps

Os dois têm a mesma forma, de propósito:

- **Um cliente de rede** é o único lugar que conhece o token e o único que decide que a sessão morreu
  ([ADR 05](adr/05-expired-session.md)).
- **As bandeiras** têm valor de fábrica compilado e o último valor do servidor guardado no aparelho.
- **O retrato da última lista** fica em disco, para a tela abrir sem internet ([ADR 07](adr/07-read-cache.md)).
- **O endereço da API é constante de compilação**, uma por variante ([ADR 06](adr/06-homolog.md)).

## Ambientes

| | desenvolvimento | homologação | produção |
|---|---|---|---|
| `ENV` | `dev` | **`prod`** | `prod` |
| Rotas `/v1/dev/*` | sim | não | não |
| Deploy | `make be-run` | à mão | merge na `main` |
| App | Debug | variante Homolog, instala ao lado | Release |
