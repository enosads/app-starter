#!/usr/bin/env bash
# Smoke de um alvo **ENV=prod**: o homolog ou a produção, com o mesmo arquivo.
# Uso: ./scripts/smoke-prod.sh <base_url>
#
# Por que não é uma flag do `smoke.sh`: aquele precisa do `ENV=dev` (concede
# permissão por `/v1/dev/promote`), e fechar essa porta é justamente o que um alvo
# publicado tem de fazer. Este cobre o que sobra: a prontidão, o que é aberto e o
# ciclo de uma conta — e prova, de fora, que a porta de dev está fechada.
#
# **Ele não suja o alvo.** Cadastra uma conta e a apaga, inclusive se morrer no
# meio. E **não corre em rajada**: as rotas de autenticação têm limite por IP, e
# duas rodadas coladas levam 429, que é o limite fazendo o que deve.
set -uo pipefail

BASE="${1:-}"
if [ -z "$BASE" ]; then
  echo "uso: $0 <base_url>" >&2
  exit 2
fi
BASE="${BASE%/}"
FAILURES=0
PASSWORD="smoke-$(python3 -c 'import secrets; print(secrets.token_hex(12))')"
EMAIL="smoke+$(date +%s)@teste.example"
ACCESS=""

check() { # <descrição> <esperado> <obtido>
  if [ "$2" = "$3" ]; then
    echo "  ok: $1"
  else
    echo "  FALHOU: $1 (esperado $2, obtido $3)"
    FAILURES=$((FAILURES + 1))
  fi
}

campo() { # <corpo> <expressão python> -> valor, ou vazio
  python3 -c "
import json,sys
try:
    v = json.loads(sys.argv[1])$2
except Exception:
    v = ''
print('' if v is None else v)
" "$1"
}

status() { # <método> <rota> [json] [token]
  local args=(-s -m 20 -o /dev/null -w '%{http_code}' -X "$1" "$BASE$2" -H 'Content-Type: application/json')
  [ -n "${3:-}" ] && args+=(-d "$3")
  [ -n "${4:-}" ] && args+=(-H "Authorization: Bearer $4")
  curl "${args[@]}"
}

body() { # <método> <rota> [json] [token]
  local args=(-s -m 20 -X "$1" "$BASE$2" -H 'Content-Type: application/json')
  [ -n "${3:-}" ] && args+=(-d "$3")
  [ -n "${4:-}" ] && args+=(-H "Authorization: Bearer $4")
  curl "${args[@]}"
}

cleanup() {
  [ -z "$ACCESS" ] && return
  local code
  code=$(status DELETE /v1/me "{\"password\":\"$PASSWORD\"}" "$ACCESS")
  [ "$code" = "204" ] || echo "ATENÇÃO: a conta $EMAIL ficou no alvo (a exclusão respondeu $code)"
  ACCESS=""
}
trap cleanup EXIT

echo "== a porta de desenvolvimento está fechada"
PROMOTE=$(status POST /v1/dev/promote '{"role":"admin"}')
check "/v1/dev/promote responde 404" 404 "$PROMOTE"
if [ "$PROMOTE" != "404" ]; then
  echo "  Este script é para alvos ENV=prod. Se este devia ser um, o ENV está errado."
  exit 1
fi

echo "== saúde"
check "healthz responde 200" 200 "$(status GET /healthz)"
check "readyz responde 200" 200 "$(status GET /readyz)"
READYZ=$(body GET /readyz)
check "o schema é o deste build" True "$(campo "$READYZ" "['schema_ok']")"
check "nenhum incidente aberto" "[]" "$(campo "$READYZ" "['open_incidents']")"
echo "  versão no ar: $(campo "$READYZ" "['version']")"

echo "== o que é aberto, e o que não é"
check "GET /v1/app sem conta" 200 "$(status GET /v1/app)"
check "GET /v1/notes sem conta" 200 "$(status GET /v1/notes)"
check "GET /v1/me sem conta responde 401" 401 "$(status GET /v1/me)"
check "o caderno pede para entrar pelo app" 401 "$(status GET /app/testes)"

echo "== o ciclo de uma conta"
SESSION=$(body POST /v1/auth/register "{\"name\":\"Smoke\",\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}")
ACCESS=$(campo "$SESSION" "['access_token']")
check "cadastrar devolve uma sessão" ok "$([ -n "$ACCESS" ] && echo ok || echo vazio)"
if [ -n "$ACCESS" ]; then
  check "conta nova não publica (403)" 403 "$(status POST /v1/notes '{"title":"x"}' "$ACCESS")"
  check "conta nova não abre o caderno (403)" 403 "$(status GET /v1/test-notebook/catalog "" "$ACCESS")"
  check "excluir responde 204" 204 "$(status DELETE /v1/me "{\"password\":\"$PASSWORD\"}" "$ACCESS")"
  check "e o token morre junto" 401 "$(status GET /v1/me "" "$ACCESS")"
  [ "$(status GET /v1/me "" "$ACCESS")" = "401" ] && ACCESS=""
fi

echo
if [ "$FAILURES" -gt 0 ]; then
  echo "$FAILURES verificação(ões) falharam"
  exit 1
fi
echo "tudo certo"
