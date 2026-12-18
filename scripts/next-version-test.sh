#!/usr/bin/env bash
# Prova o `next-version.sh` num repositório descartável.
#
#   scripts/next-version-test.sh
set -uo pipefail

SCRIPT=$(cd "$(dirname "$0")" && pwd)/next-version.sh
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
cd "$TMP" || exit 1
git init -q .
git config user.email test@example.com
git config user.name test
git config commit.gpgsign false
git config tag.gpgsign false

failures=0
count=0

commit() { # commit <pasta> <título>
  mkdir -p "$1"
  count=$((count + 1))
  echo "$count" >"$1/file"
  git add -A
  git commit -qm "$2"
}

expect() { # expect <nome> <versão|erro> [versão escolhida]
  local name=$1 expected=$2 actual
  shift 2
  actual=$("$SCRIPT" "$@" 2>/dev/null) || actual=erro
  if [ "$actual" = "$expected" ]; then
    echo "  ok: $name"
  else
    echo "  FALHOU: $name — esperado $expected, veio $actual"
    failures=$((failures + 1))
  fi
}

commit ios "feat: começo"
expect "sem tag nenhuma, para em vez de inventar" erro
git tag app-v0.1.0
commit ios "ci: ajuste pequeno"
expect "só ajuste pequeno sobe só o último" 0.1.1
git tag app-v0.2.0

expect "nada novo em ios/ ainda assim não repete a versão" 0.2.1
commit backend "feat: só no servidor"
expect "feat fora de ios/ não conta" 0.2.1
commit ios "fix: um conserto"
commit ios "refactor: feat: no meio do título não conta"
expect "fix e refactor sobem o último" 0.2.1
commit ios "feat: tela nova"
commit ios "fix: outro conserto"
expect "um feat no meio sobe o do meio e zera o último" 0.3.0
git tag app-v0.3.0

commit ios "feat!: quebra"
expect "quebra em 0.x não sai do zero" 0.4.0
git tag app-v0.9.0
commit ios "feat(chat): com escopo"
expect "depois da 0.9 vem a 0.10" 0.10.0
git tag app-v0.10.0
commit ios "fix: x"
expect "0.10 é maior que 0.9" 0.10.1

expect "versão menor que a última é recusada" erro 0.9.5
expect "versão repetida é recusada" erro 0.10.0
expect "versão malformada é recusada" erro 1.0
expect "o lançamento é escolhido à mão" 1.0.0 1.0.0
git tag app-v1.0.0
commit ios "fix: depois do lançamento"
expect "fix depois da 1.0.0" 1.0.1
commit ios "feat: depois do lançamento"
expect "feat depois da 1.0.0" 1.1.0
commit ios "refactor!: quebra"
expect "quebra depois da 1.0.0 sobe o primeiro" 2.0.0

[ "$failures" -eq 0 ] || { echo "$failures cenário(s) falharam"; exit 1; }
echo "numeração das versões: ok"
