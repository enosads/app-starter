# ADR 06 — Homologação: o ensaio roda em modo de produção

> **Status**: aceita · opcional, e barata de deixar para depois

## 1. `ENV=prod`, e este é o ponto

Com `ENV=dev` o servidor registra `/v1/dev/*`, inclusive a rota que promove a `admin`, num endereço público. E ensaio que
abre portas que a produção mantém fechadas não ensaia a produção. O que distingue o ambiente é o `ALERT_ENV`, que rotula o
alarme e o Sentry.

O banco é um cluster **próprio**, e o `JWT_SECRET` é outro: token de lá não vale aqui.

## 2. Os apps escolhem o alvo ao compilar

O endereço da API é constante de compilação, uma por variante. Um seletor dentro do app seria um caminho para o build da
loja apontar para outro lugar.

| | iOS | Android |
|---|---|---|
| variante | scheme `Starter-Homolog` | build type `homolog` |
| identificador | `com.example.starter.homolog` | o mesmo |

O identificador diferente deixa os dois instalados lado a lado.

## 3. Deploy à mão, fora do CI

O ensaio existe para receber o que ainda não está pronto para a `main`. De dentro de `backend/`, porque o Dockerfile está
lá:

```bash
flyctl deploy -c fly.homolog.toml --build-arg VERSION="$(git rev-parse --short HEAD)"
```

Na primeira vez, antes: `flyctl apps create starter-homolog`, um Postgres próprio, e
`flyctl secrets set -a starter-homolog DATABASE_URL=… JWT_SECRET=…`.

Depois, confira de fora:

```bash
./scripts/smoke-prod.sh https://starter-homolog.fly.dev
```

É o mesmo script que serve para a produção: cadastra uma conta, prova o ciclo dela, confere que a porta de
desenvolvimento está fechada e apaga o que criou.
