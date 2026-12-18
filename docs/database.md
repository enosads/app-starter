# O banco em produção

O que decidir **antes** de ter gente usando. Cada item aqui já parou um app de verdade.

## Tamanho

**512 MB de RAM no mínimo.** Com 256 MB o Postgres da Fly sobe, funciona meses e cai no dia em que abrirem conexões a
mais: cada uma ocupa perto de 17 MB. O sinal não é "sem memória", é o proxy parando de entregar conexão, com a API em
500 e o Postgres aparentemente de pé. Aumentar depois é pior do que parece: o volume prende a máquina ao host, e se o
host não tiver memória livre a troca exige clonar para outro.

O pool da API tem 16 conexões por máquina (`internal/db/db.go`). Some as máquinas e deixe folga para você entrar.

## Consulta tem teto

O pool abre toda conexão com `statement_timeout` de 15 s: consulta presa devolve erro em vez de segurar a conexão. Quem
precisar de mais (um relatório, uma carga) pede na própria transação, com `SET LOCAL statement_timeout`. As migrações
usam conexão própria e não têm esse teto.

## Backup

1. **O da hospedagem.** A Fly tira snapshot diário do volume, e guarda por poucos dias. Confira a retenção e aumente.
2. **O seu, fora dela.** Snapshot mora na mesma conta que o banco: conta perdida leva os dois.

Abra um túnel para o banco (`flyctl proxy 15432:5432 -a <app do banco>`) e, noutra aba:

```bash
scripts/db-backup.sh dump "$PROD_DATABASE_URL" backup.dump
```

O arquivo tem os dados de todo mundo: guarde cifrado e fora do repositório.

## O ensaio da volta

Backup que nunca voltou não é backup. Este comando copia o banco, restaura num Postgres temporário e compara as linhas
de cada tabela. Da origem ele só lê:

```bash
scripts/db-backup.sh rehearse "$PROD_DATABASE_URL"
```

Rode antes do lançamento, e de novo depois de mudança grande de schema. Contra o banco local é `make db-rehearse`.
