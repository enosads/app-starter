#!/usr/bin/env bash
# Confere que identificadores e nomes de arquivo estão em inglês.
# Monta, na primeira vez, um venv com as gramáticas do tree-sitter em
# `.cache/lang-check/venv` e o dicionário em `.cache/lang-check/` — os dois fora
# do git. Roda por `make lang-check` e no job `rules` do `ci.yml`.
set -euo pipefail
cd "$(dirname "$0")/.."

CACHE=.cache/lang-check
VENV=$CACHE/venv
REQS=scripts/lang-check/requirements.txt

# As rodas do tree-sitter demoram a sair para o Python mais novo; o primeiro
# da lista que existir serve.
pick_python() {
  for p in python3.13 python3.12 python3.14 python3; do
    if command -v "$p" >/dev/null 2>&1; then echo "$p"; return; fi
  done
  echo "lang-check: nenhum python3 encontrado" >&2
  exit 2
}

if [ ! -x "$VENV/bin/python" ] || ! cmp -s "$REQS" "$VENV/requirements.txt"; then
  mkdir -p "$CACHE"
  rm -rf "$VENV"
  "$(pick_python)" -m venv "$VENV"
  "$VENV/bin/pip" install --quiet --disable-pip-version-check -r "$REQS"
  cp "$REQS" "$VENV/requirements.txt"
fi

exec "$VENV/bin/python" -I scripts/check-identifier-language.py "$@"
