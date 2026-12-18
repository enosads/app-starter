#!/usr/bin/env bash
# Diz a versão do próximo envio do app (ADR 01). Só imprime; quem cria a tag
# é o workflow, depois que a loja aceitou o envio.
#
#   scripts/next-version.sh           # calcula a partir da última tag `app-vX.Y.Z`
#   scripts/next-version.sh 1.0.0     # o lançamento: versão escolhida à mão
#
# O que conta são os commits que tocaram `ios/` desde a última tag, pelo prefixo
# do título (no squash, o título do PR):
#
#   feat:               sobe o do meio   0.4.2 -> 0.5.0
#   fix:, refactor: …   sobe o último    0.4.2 -> 0.4.3
#   feat!: / fix!:      sobe o do meio enquanto for 0.x; depois da 1.0.0, o primeiro
#
# O primeiro número nunca sai do zero sozinho: a 1.0.0 é sempre escolhida à mão.
set -euo pipefail

SEMVER='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

chosen=${1:-}
last=$(git tag --list 'app-v*' --sort=-v:refname | sed 's/^app-v//' | grep -E "$SEMVER" | head -n 1 || true)

# A primeira tag, `app-v0.1.0`, é posta à mão. Sem tag nenhuma, ou ela falta ou o
# checkout é raso: melhor parar do que inventar um número.
if [ -z "$last" ]; then
  echo "no app-vX.Y.Z tag in this checkout: is the first one missing (git tag app-v0.1.0), or fetch-depth: 0?" >&2
  exit 1
fi

if [ -n "$chosen" ]; then
  if ! [[ $chosen =~ $SEMVER ]]; then
    echo "invalid version: '$chosen' (expected X.Y.Z, like 1.0.0)" >&2
    exit 1
  fi
  highest=$(printf '%s\n%s\n' "$last" "$chosen" | sort -V | tail -n 1)
  if [ "$chosen" = "$last" ] || [ "$highest" != "$chosen" ]; then
    echo "version $chosen is not greater than the last one uploaded, $last" >&2
    exit 1
  fi
  echo "$chosen"
  exit 0
fi

IFS=. read -r major minor patch <<<"$last"
subjects=$(git log --format=%s "app-v$last..HEAD" -- ios)

if grep -qE '^[a-z]+(\([^)]*\))?!:' <<<"$subjects" && [ "$major" -gt 0 ]; then
  echo "$((major + 1)).0.0"
elif grep -qE '^(feat(\([^)]*\))?:|[a-z]+(\([^)]*\))?!:)' <<<"$subjects"; then
  echo "$major.$((minor + 1)).0"
else
  echo "$major.$minor.$((patch + 1))"
fi
