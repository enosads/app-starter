# app-starter

Ponto de partida para um app com **backend Go, iOS e Android no mesmo repositório**, já com o jeito de
trabalhar montado: testes em camadas, test notebook, CI, deploy com volta automática e documentação
que um agente de código lê sem gastar o contexto à toa.

Não é um esqueleto vazio. Ele **roda**: tem conta, sessão, permissões, bandeiras de recurso e uma fatia de
exemplo (um mural de avisos) feita nos três lados, para você copiar o formato da próxima.

## O que vem pronto

| Área | O que tem |
|---|---|
| **Backend** (Go, chi, Huma, pgx, sqlc, Postgres 18) | cadastro, login, sessão renovável, recuperar e trocar senha, editar o perfil com foto, excluir conta, permissões, bandeiras, envio de mídia, OpenAPI em `/docs`, vigia com alarme |
| **iOS** (SwiftUI, XcodeGen) e **Android** (Compose) | as mesmas telas nos dois: avisos, entrar, perfil, sessão expirada, leitura sem internet |
| **Test notebook** | os casos em YAML no repositório, a página que qualquer pessoa usa no celular, as marcas no banco, e o erro marcado virando PR em rascunho |
| **Testes** | unidade, paridade entre os três lados, schema, smoke de ponta a ponta, gate do deploy |
| **CI e entrega** (GitHub Actions, Fly.io, TestFlight) | um workflow de PR com sete checks, deploy que confere cada máquina e volta sozinho, versão do app calculada pelos commits |
| **Notificações** | push direto na Apple e no Google, com fila, nova tentativa e desligado até haver credencial ([ADR 14](docs/adr/14-push.md)) |
| **Operação** | `/healthz` e `/readyz` separados, alarme no Pushover e no e-mail, sonda de fora num Cloudflare Worker, ambiente de homologação |
| **Documentação** | requisitos numerados, ADRs, roteiro por fatia, uma pendência por arquivo, com teto de linhas cobrado no CI |

## Começar um projeto novo

1. Em **Use this template** (ou `gh repo create meu-app --template enosads/app-starter --private --clone`),
   crie o seu repositório.
2. Troque os nomes. Uma vez só, com a árvore limpa:

   ```bash
   ./scripts/rename-project.sh "Meu App" meuapp br.com.exemplo.meuapp github.com/voce/meu-app
   ```

3. Confira e faça o commit:

   ```bash
   make compose-up be-test
   ```

4. Reescreva este README, troque ou apague o [`LICENSE`](LICENSE) (seu app não precisa ser aberto), troque o [`docs/01-requirements.md`](docs/01-requirements.md) pelos requisitos do seu app, escreva a
   primeira fatia a partir do [modelo](docs/slices/TEMPLATE.md) e aponte para ela no
   [`docs/04-current-slice.md`](docs/04-current-slice.md).
5. Troque o ícone provisório: o `AppIcon.png` (1024×1024, sem transparência) em
   `ios/App/Resources/Assets.xcassets/AppIcon.appiconset/` e, no Android, o
   `ic_launcher_foreground.xml` e a cor em `values/colors.xml`.
6. Proteja a `main` (`./scripts/setup-github.sh`) e coloque no ar: [`docs/going-live.md`](docs/going-live.md).
7. Quando a sua primeira fatia estiver no ar, apague a de exemplo. Os arquivos dela estão
   [listados aqui](docs/slices/0.1-notes.md#apagar-a-fatia-de-exemplo).

## Rodar na sua máquina

Precisa de Go, Docker, Xcode com [XcodeGen](https://github.com/yonaskolb/XcodeGen) e o SDK do Android.
**Nenhuma credencial é obrigatória**: o que falta desliga só o que dependia dela (o e-mail vai para o log,
a foto fica em disco).

```bash
make compose-up
```

```bash
make be-run
```

Com o servidor no ar, em outra aba:

```bash
make smoke
```

Os apps de depuração já apontam para ele: `localhost:8080` no simulador do iOS e `10.0.2.2:8080` no emulador
do Android (nele, para a foto do perfil subir, rode antes `adb reverse tcp:8080 tcp:8080`). `make ios-gen` cria o projeto do Xcode; o Android abre direto pela pasta `android/`. `make help`
lista o resto.

Se a porta 5433 já for de outro projeto, escolha outra: `POSTGRES_PORT=5544 make compose-up`.

## Colocar no ar

**O passo a passo, do servidor ao app no celular, está em [`docs/going-live.md`](docs/going-live.md)**: Fly.io, e-mail,
App Store Connect e o envio ao TestFlight direto do seu Mac (`make testflight`), sem gastar a cota do GitHub.

Cada parte liga separada, e o que não foi ligado fica pulado no CI, sem erro.

| O quê | O que criar no GitHub (Settings → Secrets and variables → Actions) |
|---|---|
| **Deploy do backend** (Fly.io) | variáveis `FLY_DEPLOY=1` e `FLY_APP`; secret `FLY_API_TOKEN` |
| **TestFlight** | variáveis `TESTFLIGHT=1` e `APPLE_TEAM_ID`; secrets `APP_STORE_CONNECT_PRIVATE_KEY`, `APP_STORE_CONNECT_KEY_ID` e `APP_STORE_CONNECT_ISSUER_ID`; e a primeira tag, `app-v0.1.0` |
| **Google Play** | variável `PLAY=1`; secrets `UPLOAD_KEYSTORE_BASE64`, `UPLOAD_STORE_PASSWORD`, `UPLOAD_KEY_ALIAS`, `UPLOAD_KEY_PASSWORD` e `PLAY_SERVICE_ACCOUNT_JSON`. O primeiro `.aab` sobe à mão no console ([ADR 01](docs/adr/01-pr-and-cicd.md)) |
| **Notificações** | secret `GOOGLE_SERVICES_JSON`, para o envio ao Play. O resto é no servidor e nos consoles ([ADR 14](docs/adr/14-push.md)) |
| **Erro do notebook vira PR** | secret `ANTHROPIC_API_KEY` (e `TEST_NOTEBOOK_PR_TOKEN`, para o CI rodar sozinho nesse PR); no backend, `GITHUB_DISPATCH_TOKEN` e `GITHUB_REPO` |
| **Máquina própria no CI** | variáveis `LINUX_RUNNER` e `IOS_RUNNER`. Só em repositório **privado** |

As credenciais do backend estão comentadas, uma a uma, em [`backend/.env.example`](backend/.env.example).

**A proteção da `main` não vem com o template**: o GitHub não copia essa configuração. `./scripts/setup-github.sh` a
aplica, com os sete checks exigidos pelo nome ([ADR 01](docs/adr/01-pr-and-cicd.md)).

**Dois limites que parecem defeito.** Sem o serviço de e-mail (`RESEND_API_KEY`), recuperar a senha e confirmar o e-mail
respondem 503. E em repositório privado, quando acaba a cota do GitHub Actions, os checks ficam vermelhos sem rodar.
[A lista inteira](docs/going-live.md#os-limites).

**Antes de enviar às lojas**, preencha `OPERATOR_NAME` e `CONTACT_EMAIL` e peça a revisão dos textos de `/privacy`, `/terms` e
`/delete-account`: eles são um modelo ([ADR 13](docs/adr/13-legal-pages.md)).

**Antes de ter gente usando**, leia [`docs/database.md`](docs/database.md): tamanho do banco, backup e o ensaio da volta.

## O jeito de trabalhar

O resumo está no [`CLAUDE.md`](CLAUDE.md), que serve para gente e para agente. O porquê de cada escolha está
nas [ADRs](docs/adr/).

- **Fatia vertical.** Uma funcionalidade sai de uma vez no backend, no iOS e no Android, com roteiro escrito.
- **O teste prova que reprova.** Teste novo é sabotado uma vez: quebra-se o código de propósito e confere-se
  que ele cai.
- **Regra que depende de alguém lembrar vira teste que lê os fontes.** Rotas, bandeiras e permissões são
  comparadas entre os três lados.
- **O PR diz o que retestar.** O notebook mostra a lista a quem testa.
- **Código todo em inglês, comentário em português**: nome, valor, texto de tela e mensagem, cobrado no CI.

## Licença

[MIT](LICENSE): use, mude e venda à vontade. Ela pede só que o aviso de direitos acompanhe as cópias do código.
