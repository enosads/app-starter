# Convenções

O detalhe do que o [`CLAUDE.md`](../CLAUDE.md) resume. Leia quando o assunto aparecer.

## Backend

- Migração em par `.up.sql`/`.down.sql`, seguida de `make sqlc-gen` **e** `make sqlc-prepare`.
  `ALTER TYPE ... ADD VALUE` vai sozinho numa migração.
- Toda rota nova tem `huma.Operation` completo: é de lá que sai a doc em `/docs` e é de lá que os testes de
  paridade leem o portão. O `make api-gen` tira dele os modelos dos apps.
- As rotas moram no arquivo do domínio, num método `<domínio>Routes`. O `router.go` só as chama.
- Credencial que falta **degrada**: o servidor sobe, avisa no log e desliga só o que dependia dela. É o que
  deixa o CI rodar o smoke sem segredo nenhum.
- Só registre no vigia o worker que **de fato sobe**. Vigiar um que não subiu por falta de credencial põe o
  `/readyz` em 503 permanente.

## Permissão nova

São nove elos, e nenhum teste aponta todos de uma vez:

1. a migração com o `ALTER TYPE role ADD VALUE`, sozinha;
2. `make sqlc-gen`;
3. a regra no `internal/authz`, e o teste de que `admin` a contém;
4. o `case` no `parseRole`, em `internal/api/admin.go`: sem ele a permissão existe no banco e ninguém consegue
   concedê-la;
5. o `enum` na struct de entrada do `internal/api/dev.go`;
6. `Role` no `Models.swift`, e o nome dela no `AdminView.swift`;
7. `Role` no `Models.kt`, com o nome dela;
8. a matriz no [`01-requirements.md`](01-requirements.md#matriz-de-permissões);
9. o caso no notebook, com `needs: ["permission:<nome>"]`.

## Bandeira de recurso

Recurso que pode precisar sumir da tela nasce atrás de uma bandeira. Ela é de **apresentação**: esconde a tela,
e não revoga permissão nem desliga a rota.

- Nasce em três arquivos no mesmo commit: `knownFlags` (`features.go`), `factoryDefaults` (`Flags.swift`) e
  `factoryDefaults` (`Flags.kt`).
- Liga-se em Profile → Administration → Features, por quem tem `admin`. Os apps releem ao voltar para a frente.
- Quando o recurso entrar de vez, **apague-a nos três**, e a tela primeiro: tirar a chave e deixar o `if`
  prende o recurso no último valor guardado.
- Link direto para uma tela escondida segue a bandeira, ou vira a única porta aberta para uma coisa fechada.

## Testes

- **Teste novo é sabotado uma vez.** Quebre o código que ele protege e veja-o cair. Teste que nunca reprovou
  não provou nada. Anote a sabotagem no roteiro da fatia.
- **Desfaça a sabotagem editando**, nunca com `git checkout`, que volta ao último commit e leva junto o que
  ainda não foi commitado.
- **Regra que depende de alguém lembrar vira teste que lê os fontes.** Exemplos: `PublicRoutesTest`,
  `FlagParityTest`, `RoleParityTest` e o teste que proíbe `pool.Acquire` fora do `db`.
- **Teste que lê fonte prova o próprio parser**, com um exemplo embutido. Sem isso, o dia em que o formato mudar
  ele compara vazio com vazio e passa.
- **A regra de cada rota se testa em Go**, com o router e o Postgres de verdade: `newAPI(t)`, em
  `internal/api/apitest_test.go`. Cada teste ganha um banco só dele, então rodam em paralelo e nada se acumula.
- **O smoke é curto**: os fluxos principais contra o servidor de pé. Caso de recusa e de limite vai para o Go. Smoke
  que testa regra vira um script de milhares de linhas, lento e de um arquivo só.
- **Texto de tela não se escreve na tela** (ADR 11): `strings.xml` no Android, `make ios-strings` no iPhone. Na API, o
  inglês do código é a chave da tradução.
- **Defeito de cliente se pega no cliente.** O smoke fala com o servidor e só vê o que ele devolve.
- O smoke apaga o que cria, ou deixa num estado que não atrapalhe (a rodada do notebook fica fechada). Rodar duas vezes seguidas tem de dar o mesmo resultado.

## Test notebook

- Caso novo entra no YAML da aba, escrito para quem **não é técnico**: o passo diz o que tocar, e o esperado diz
  o que aparece.
- O `id` do caso é permanente: é a chave da marca no banco.
- O PR que muda algo visível acrescenta um arquivo em `backend/testnotebook/touched/`. O `make test-impact`
  mostra as abas que o diff toca.

## Telas

As regras estão na [ADR 08](adr/08-ui.md). Em uma linha: tarefa com começo e fim é folha; lugar a que se volta é
tela; "Cancel" desfaz, "Close" não; botão só de ícone tem rótulo.

## Tamanho de arquivo

Código tem teto de 800 linhas, cobrado pelo `make size-check`. Passou, divida por domínio: o teto não sobe. Projeto que
adotar a regra com arquivo já grande o põe em `scripts/file-size-baseline.tsv`, que só encolhe.

## Git e documentação

- Um assunto por PR. O título vira o commit, e o prefixo decide a versão do app.
- O que não fechou na sessão vira arquivo em [`pending/`](pending/README.md), com o **como retomar**. Anotação
  que só existe na conversa se perde.
- Texto que fala do passado vai para o roteiro ou para [`history/`](history/README.md). Os arquivos lidos em toda
  sessão falam de hoje.
