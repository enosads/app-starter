# Colocar no ar

Do repositório recém-criado ao app no celular, na ordem. Troque `meuapp` pelo nome técnico que você deu ao
`rename-project.sh`. Cada parte funciona sem as seguintes.

## 1. GitHub

```bash
./scripts/setup-github.sh
```

Merge só por squash com o título do PR, e a `main` exigindo PR e os sete checks. Em repositório privado a proteção
pede o GitHub Pro.

## 2. Servidor e banco (Fly.io)

Precisa do `flyctl` com a conta logada (`flyctl auth login`) e um cartão cadastrado lá.

**Escolha a região antes**, porque trocar depois é mudar o banco de lugar. O Fly fecha São Paulo (`gru`) no começo
de 2027: para o Brasil, use `iad` (Ashburn), que já está no `fly.toml`.

1. O servidor e o banco. O nome do servidor tem de ser o `app` do [`fly.toml`](../backend/fly.toml):

   ```bash
   flyctl apps create meuapp-api
   ```

   ```bash
   flyctl postgres create --name meuapp-db --region iad --image-ref flyio/postgres-flex:18.1 --vm-size shared-cpu-1x --vm-memory 512 --volume-size 1 --initial-cluster-size 1
   ```

   **Se vier um erro 504**, o Fly criou o app do banco vazio e parou no meio. Confira com
   `flyctl machine list -a meuapp-db` que não há máquina nenhuma, apague a casca com `flyctl apps destroy meuapp-db` e
   repita o comando. Pode acontecer mais de uma vez seguida.

2. Ligue os dois. Isto grava o `DATABASE_URL` sozinho:

   ```bash
   flyctl postgres attach meuapp-db -a meuapp-api --yes
   ```

3. O segredo das sessões, sem passar pela tela nem pelo histórico:

   ```bash
   echo "JWT_SECRET=$(openssl rand -hex 32)" | flyctl secrets import --stage -a meuapp-api
   ```

4. O primeiro deploy, **de dentro de `backend/`** (da raiz ele falha com "go.mod not found"):

   ```bash
   cd backend && flyctl deploy --remote-only --ha=false --build-arg VERSION=$(git rev-parse HEAD)
   ```

5. Confira: `https://meuapp-api.fly.dev/readyz` responde 200 com a versão deste commit.

6. Daí em diante quem publica é o merge. Crie o token e as variáveis:

   ```bash
   flyctl tokens create deploy -a meuapp-api | gh secret set FLY_API_TOKEN
   ```

   ```bash
   gh variable set FLY_APP --body meuapp-api && gh variable set FLY_DEPLOY --body 1
   ```

7. A primeira conta com `admin` se concede no banco (`flyctl postgres connect -a meuapp-db -d meuapp_api`). Depois dela,
   as outras pessoas recebem permissão por dentro do app:

   ```sql
   INSERT INTO user_roles (user_id, role) SELECT id, 'admin' FROM users WHERE email = 'voce@exemplo.com';
   ```

Antes de ter gente usando, leia [`database.md`](database.md): backup e ensaio da volta.

## 3. E-mail (Resend)

Sem ele, **recuperar a senha e confirmar o e-mail respondem 503**. Verifique o seu domínio em resend.com, crie uma chave
só de envio e grave `RESEND_API_KEY` com `flyctl secrets set`; ponha o remetente em `EMAIL_FROM`, no `fly.toml`. Com o
remetente padrão, `onboarding@resend.dev`, o Resend só entrega na caixa do dono da conta: parece funcionar no seu teste e
não chega a mais ninguém.

## 4. iPhone (App Store Connect)

Precisa do Apple Developer Program, que é pago por ano. Tudo aqui é uma vez por app.

1. **O identificador.** Em developer.apple.com → *Certificates, Identifiers & Profiles* → *Identifiers* → **+** →
   *App IDs* → *App*. O *Bundle ID* é *Explicit* e igual ao `PRODUCT_BUNDLE_IDENTIFIER` do `ios/project.yml`. Marque
   **Push Notifications** e **Sign In with Apple**: o app declara os dois, e sem eles a assinatura falha.
2. **O app.** Em appstoreconnect.apple.com → *Apps* → **+** → *New App*: iOS, o nome (único na loja inteira), o idioma, o
   identificador do passo 1 e um SKU qualquer, que ninguém vê.
3. **Quem testa.** No app → *TestFlight* → *Internal Testing* → **+**: crie o grupo com a distribuição automática ligada e
   acrescente as pessoas. Teste interno não passa por revisão da Apple.
4. **A conta no Xcode.** *Settings* → *Accounts* → **+**. Sem ela o envio falha com "No Accounts".
5. **O time.** Preencha `DEVELOPMENT_TEAM` no `ios/project.yml` (são os dez caracteres em developer.apple.com →
   *Membership*).
6. **O ícone.** O provisório passa no envio, mas troque antes de mostrar a alguém ([pendência 1](pending/01-app-icon.md)).
7. Envie, da `main` atualizada e sem nada por gravar:

   ```bash
   make testflight
   ```

   Ele arquiva, assina, envia e cria a tag `app-v<versão>`. O primeiro envio sai como 0.1.0. Para só conferir a assinatura,
   `./scripts/testflight-local.sh --no-upload`. Alguns minutos depois o build aparece no TestFlight.

Para enviar pelo GitHub, sem o seu Mac, use o `ios-testflight.yml` e a tabela do [README](../README.md#colocar-no-ar).

## 5. Android (Google Play)

O primeiro `.aab` sobe à mão no console; depois o `android-play.yml` envia. Está na [ADR 01](adr/01-pr-and-cicd.md).

## 6. Entrar com Google e Apple

Opcional: sem isto, os botões não aparecem e o resto funciona ([ADR 15](adr/15-social-sign-in.md)).

1. **Apple.** O passo 1 do iPhone já marcou a capacidade. Falta ligar:
   `flyctl secrets set APPLE_CLIENT_ID=<o bundle id> -a meuapp-api`.
2. **Google.** Em console.cloud.google.com, no projeto do app: *OAuth consent screen* (nome, e-mail e os links de `/privacy`
   e `/terms`; publique, ou só entram as contas de teste). Depois *Credentials* → *Create credentials* → *OAuth client ID*,
   três vezes:
   - **iOS**, com o bundle id → `GOOGLE_IOS_CLIENT_ID`;
   - **Web application**, sem mais nada → `GOOGLE_WEB_CLIENT_ID`;
   - **Android**, com o pacote e o SHA-1 de quem assina. Ele não vai para lugar nenhum, mas sem ele o botão falha. São dois
     SHA-1: o da chave de depuração e o do *Play App Signing*.
3. Grave os dois com `flyctl secrets set`. O botão aparece quando o app voltar para a frente.

## Os limites

O que para de funcionar sem defeito nenhum no código:

| Sem isto | Acontece isto |
|---|---|
| `RESEND_API_KEY` | recuperar a senha e confirmar o e-mail respondem 503; o resto do app funciona |
| domínio verificado no Resend | o e-mail só chega à caixa do dono da conta |
| `R2_*` | enviar foto responde 503 |
| cota do GitHub Actions (repositório privado) | os checks ficam vermelhos **sem rodar**, e nenhum PR entra. O teste do iPhone gasta 10 vezes mais. Saídas: repositório público, pagar o excedente ou uma máquina sua (`LINUX_RUNNER`, `IOS_RUNNER`) |
| `GOOGLE_*_CLIENT_ID` e `APPLE_CLIENT_ID` | os botões de entrar com Google e Apple não aparecem |
| `OPERATOR_NAME` e `CONTACT_EMAIL` | `/privacy`, `/terms` e `/delete-account` respondem 404, e as lojas pedem as três |
| `PUSHOVER_*` ou `ALERT_EMAIL_TO` | o alarme só escreve no log: ninguém fica sabendo que o servidor caiu |
| segunda máquina do banco | a queda da única máquina para o app. Compare o custo em [`database.md`](database.md) |

O servidor escreve no log, ao subir, cada um dos que são dele e estão faltando.
