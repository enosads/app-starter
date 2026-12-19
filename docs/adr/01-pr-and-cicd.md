# ADR 01 — PR e CI/CD: o verde tem de significar alguma coisa

> **Status**: aceita

Um CI que só compila e roda teste de unidade aprova **compilação**. Que a aplicação sobe e responde continua sendo
hipótese, e ela só é testada em produção. Esta ADR faz o verde responder à pergunta inteira.

## 1. Toda mudança entra por pull request

A `main` é protegida: sem push direto, inclusive do dono (`enforce_admins`), e com os checks como condição de merge.
Num repositório de uma pessoa, o ganho não é a segunda opinião. É **existir um momento** em que a mudança está parada,
inteira e verificada antes de valer. Check obrigatório só existe onde há PR.

Repositório privado no plano gratuito do GitHub não tem proteção de branch. Ou se paga o plano, ou se abre o código.

## 2. Um workflow só, e quem decide o que roda é o job `changes`

O reflexo é filtrar no gatilho, com `paths:` no `on:`. Com check **obrigatório**, é uma armadilha: o PR que não toca
aquele caminho não dispara o workflow, o check nunca reporta, e o merge fica pendente para sempre, sem ficar vermelho.
Job **pulado por `if:`**, ao contrário, reporta e conta como aprovado.

Então o gatilho é sempre, e o job `changes` diz o que o diff tocou. Está tudo no `ci.yml` porque cada job é cobrado em
minuto inteiro: um workflow por área faz um PR de docs pagar por vários jobs vazios.

| check | o que prova |
|---|---|
| `rules` | links e tetos dos docs, idioma dos identificadores, e o que retestar no notebook |
| `lint` | golangci-lint em **zero**. "Não aumentar" é um teto que ninguém consegue ler |
| `test-backend` | testes com race, schema, `sqlc-prepare`, o gate do deploy e a numeração das versões |
| `smoke` | o servidor sobe de verdade contra um Postgres e responde de ponta a ponta |
| `build` | os testes e o build do Android, inclusive o `.aab` de release (sem assinatura) |
| `test-ios` | os testes do iOS no simulador |
| `check` | o typecheck da sonda |

São exigidos **por nome**, e o nome tem de ser único no repositório. Renomear um job é renomear a exigência no mesmo
momento, ou o merge trava.

## 3. O smoke roda no CI, sem segredo nenhum

Por isso todo caminho que depende de credencial tem um caminho degradado. O log do servidor sobe como artefato sempre:
é na rodada vermelha que ele importa.

## 4. O deploy confere que é **este** build, em **cada** máquina

1. O `/readyz` publica a versão e a máquina que respondeu; o deploy grava nele o SHA do commit.
2. Antes de subir, guarda-se a imagem atual.
3. O `scripts/deploy-gate.sh` lista as máquinas e pergunta a cada uma, com o header `fly-force-instance-id`. Só vale a
   resposta 200 **com este SHA** e vinda **daquela** máquina.
4. Confirmadas, todas têm de se sustentar por 60 segundos.
5. Se não vier, ou não se sustentar, o deploy volta sozinho para a imagem guardada.

Três detalhes que parecem exagero e não são:

- **Olhar só o 200 aprova a máquina errada.** Num deploy rolante a antiga continua respondendo enquanto a nova cai.
- **Ler no instante zero aprova qualquer coisa.** Sensor que mede atraso ainda não tem atraso para medir. "Subiu" e
  "ficou de pé" são perguntas diferentes.
- **Conferir quem respondeu.** Se um dia o header for ignorado, a pergunta volta ao balanceador, e sem essa conferência
  ninguém notaria.

O `scripts/deploy-gate-test.sh` prova tudo isso com `flyctl` e `curl` falsos, incluindo os casos que têm de reprovar.

## 5. A `main` só publica

Os testes já rodaram no PR, e repeti-los dobra o gasto. O risco aceito: dois PRs verdes separados podem quebrar juntos.
O gate pega o que não sobe; teste quebrado aparece no PR seguinte. Com mais gente mexendo, ligue *Require branches to be
up to date* ou a fila de merge.

## 6. A versão do app sai dos commits

O `scripts/next-version.sh` conta, desde a última tag `app-v*`, os commits que tocaram `ios/`: `feat:` sobe o número do
meio, o resto sobe o último. A `1.0.0` é sempre escolhida à mão. O Android usa a mesma versão, passada na linha de
comando.

O TestFlight sai à mão ou uma vez por noite, se o iOS mudou, e não a cada merge: minuto de macOS custa 10×. O workflow
**não** cancela envio em andamento, porque um envio pela metade queima o número do build na App Store Connect.

O envio ao Google Play (`android-play.yml`) é sempre à mão, para a faixa escolhida, com a versão do último envio do iPhone
e a contagem de commits como número do build. Três passos são do console, uma vez só: criar o app, subir o primeiro
`.aab` (`./gradlew :app:bundleRelease`, com a chave de upload no `android/local.properties`) e convidar a conta de serviço.
Cria-se a chave com:

```bash
keytool -genkeypair -keystore upload.jks -alias upload -keyalg RSA -keysize 2048 -validity 10000
```

Guarde uma cópia dela e das senhas num gerenciador de senhas, nunca no git (o `.gitignore` recusa `*.jks`).

## 7. Actions fixadas por SHA

Quem controla o repositório de uma action controla o que roda com o nosso token. As do próprio GitHub e de
fornecedores conhecidos ficam na tag maior; as demais, no SHA, com a tag em comentário. O dependabot propõe as
atualizações uma vez por mês.

## 8. Máquina própria

As variáveis `LINUX_RUNNER` e `IOS_RUNNER` mandam os jobs para uma máquina sua, quando a cota aperta. **Nunca em
repositório público**: o PR de um fork rodaria código de estranho nela.
