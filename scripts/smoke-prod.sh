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
EMAIL="smoke+$(date +%s)@test.example"
ACCESS=""

check() { # <descrição> <esperado> <obtido>
  if [ "$2" = "$3" ]; then
    echo "  ok: $1"
  else
    echo "  FAILED: $1 (want $2, got $3)"
    FAILURES=$((FAILURES + 1))
  fi
}

field() { # <corpo> <expressão python> -> valor, ou vazio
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
  [ "$code" = "204" ] || echo "WARNING: the account $EMAIL was left on the target (deletion returned $code)"
  ACCESS=""
}
trap cleanup EXIT

echo "== the development door is closed"
PROMOTE=$(status POST /v1/dev/promote '{"role":"admin"}')
check "/v1/dev/promote returns 404" 404 "$PROMOTE"
if [ "$PROMOTE" != "404" ]; then
  echo "  This script is for ENV=prod targets. If this one should be, its ENV is wrong."
  exit 1
fi

echo "== health"
check "healthz returns 200" 200 "$(status GET /healthz)"
check "readyz returns 200" 200 "$(status GET /readyz)"
READYZ=$(body GET /readyz)
check "the schema is the one in this build" True "$(field "$READYZ" "['schema_ok']")"
check "no open incident" "[]" "$(field "$READYZ" "['open_incidents']")"
echo "  live version: $(field "$READYZ" "['version']")"

echo "== what is open, and what is not"
check "GET /v1/app without an account" 200 "$(status GET /v1/app)"
check "GET /v1/notes without an account" 200 "$(status GET /v1/notes)"
check "GET /v1/me without an account returns 401" 401 "$(status GET /v1/me)"
check "the notebook asks to enter from the app" 401 "$(status GET /app/tests)"

echo "== the life of an account"
SESSION=$(body POST /v1/auth/register "{\"name\":\"Smoke\",\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}")
ACCESS=$(field "$SESSION" "['access_token']")
check "signing up returns a session" ok "$([ -n "$ACCESS" ] && echo ok || echo empty)"
if [ -n "$ACCESS" ]; then
  check "a new account cannot publish (403)" 403 "$(status POST /v1/notes '{"title":"x"}' "$ACCESS")"
  check "a new account cannot open the notebook (403)" 403 "$(status GET /v1/test-notebook/catalog "" "$ACCESS")"
  check "deleting returns 204" 204 "$(status DELETE /v1/me "{\"password\":\"$PASSWORD\"}" "$ACCESS")"
  check "and the token dies with it" 401 "$(status GET /v1/me "" "$ACCESS")"
  [ "$(status GET /v1/me "" "$ACCESS")" = "401" ] && ACCESS=""
fi

echo
if [ "$FAILURES" -gt 0 ]; then
  echo "$FAILURES check(s) failed"
  exit 1
fi
echo "all good"
