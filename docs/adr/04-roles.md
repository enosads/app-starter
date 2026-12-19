# ADR 04 — Permissões: um conjunto por pessoa, e `admin` contém as demais

> **Status**: aceita

## 1. Permissão não é cargo

A pessoa tem um **conjunto** de permissões, cada uma com o nome do que ela deixa fazer: `publish`, `tests`. Não há
hierarquia de cargos, que acaba pedindo um cargo novo a cada exceção. O cargo, se o app precisar mostrar um, é outro campo
e não decide acesso.

`admin` é a exceção: **contém todas**, e só ele mexe em bandeiras e nas permissões dos
outros. Ninguém tira o próprio `admin`: assim o app nunca fica sem nenhum, e o primeiro nasce no banco. Cada mudança vai
para o log, com quem a fez. Um teste confere que permissão nova já nasce contida.

## 2. A regra mora num pacote só

Quem responde "pode?" é o `internal/authz`. Handler não compara permissão na mão. O app também pergunta, para esconder o
botão, mas isso é conforto: quem barra é o servidor.

## 3. O portão de cada rota é explícito

| portão | sem sessão | com sessão inválida |
|---|---|---|
| aberto | responde | nem olha |
| `optionalAuth` | responde | responde como visitante, **nunca 401** |
| `authenticated` | 401 | 401 |

Uma leitura pública que respondesse 401 a um token vencido derrubaria a sessão de quem só abriu o app. O `PublicRoutesTest`
do Android confere rota por rota contra as rotas do backend.

## 4. Aposentar uma permissão

O valor **não sai** do enum: o Postgres não remove valor de enum sem recriar o tipo, e conta antiga ainda o carrega. Tire o
`case` do `parseRole`, e ele passa a ser recusado com 422 na concessão e ignorado na leitura. Numa migração, apague as
linhas que ainda o usam.

Os apps leem as permissões como texto, e não como enum: uma que o app antigo não conhece não pode derrubar a leitura da
conta.
