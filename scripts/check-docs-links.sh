#!/usr/bin/env bash
# Confere os links internos da documentação: todo caminho relativo aponta para
# um arquivo que existe, e toda `#âncora` existe no destino. Numa segunda
# passada, também os docs citados dentro de `scripts/` — lá a citação é
# comentário de cabeçalho, não link markdown, e envelhecia sem ninguém ver.
#
# Por que existe: documento quebrado não quebra build nenhum, e só se descobre
# clicando. E errar a âncora é fácil: o GitHub descarta emoji e pontuação ao
# montar o id do cabeçalho.
#
# Roda por `make docs-check` e no job `rules` do `ci.yml`.
set -euo pipefail
cd "$(dirname "$0")/.."
exec python3 "$(dirname "$0")/check-docs-links.py" "$@"
