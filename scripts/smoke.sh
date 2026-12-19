#!/usr/bin/env bash
# Smoke de ponta a ponta contra um servidor **ENV=dev** no ar.
# Uso: ./scripts/smoke.sh [base_url]   (padrão: http://localhost:8080)
#
# A pergunta que ele responde e que teste de unidade não responde: a aplicação
# sobe, fala com um Postgres de verdade e cumpre o contrato?
#
# Regras de quem escreve aqui:
#
# - **Compatível com o bash 3.2 do macOS.** Monte o JSON numa variável antes de
#   passá-lo como argumento de função: o parser do 3.2 tropeça em $(...) com
#   aspas escapadas dentro de argumento.
# - **Sob `set -e`, extrair field de um POST que falhou derruba o script** e o
#   smoke termina sem dizer quantas falhas houve. Use `field`, que devolve vazio,
#   e cheque o status antes.
# - **O smoke acumula estado.** O que isola uma rodada da outra é apagar o que ela
#   criou, e nomear com o carimbo o que não tem rota de apagar.
# - Cada verificação nova se prova quebrando o código uma vez e vendo a linha
#   ficar vermelha (sabotagem). Verificação que nunca falhou não provou nada.
set -euo pipefail

BASE="${1:-http://localhost:8080}"

# O portão: esta bateria cadastra contas e depende de `/v1/dev/*`, que só existe
# com ENV=dev. Contra um alvo publicado quem serve é o outro script.
case "$BASE" in
  http://localhost|http://localhost:*|http://127.0.0.1|http://127.0.0.1:*|"http://[::1]"|"http://[::1]:"*) ;;
  *)
    echo "ERROR: this suite only runs against your own machine, and the target is $BASE." >&2
    echo "  For a published target (ENV=prod): ./scripts/smoke-prod.sh $BASE" >&2
    exit 1
    ;;
esac

RUN="$(date +%s)-$$"
PASSWORD="smoke-password-123"
FAILURES=0

check() { # <descrição> <esperado> <obtido>
  if [ "$2" = "$3" ]; then
    echo "  ok: $1"
  else
    echo "  FAILED: $1 (want $2, got $3)"
    FAILURES=$((FAILURES + 1))
  fi
}

field() { # <corpo> <expressão python, ex.: ['id']> -> valor, ou vazio
  python3 -c "
import json,sys
try:
    v = json.loads(sys.argv[1])$2
except Exception:
    v = ''
print('' if v is None else v)
" "$1"
}

status() { # <método> <rota> [json] [token] -> código HTTP
  local args=(-s -o /dev/null -w '%{http_code}' -X "$1" "$BASE$2" -H 'Content-Type: application/json')
  [ -n "${3:-}" ] && args+=(-d "$3")
  [ -n "${4:-}" ] && args+=(-H "Authorization: Bearer $4")
  curl "${args[@]}"
}

body() { # <método> <rota> [json] [token] -> corpo
  local args=(-s -X "$1" "$BASE$2" -H 'Content-Type: application/json')
  [ -n "${3:-}" ] && args+=(-d "$3")
  [ -n "${4:-}" ] && args+=(-H "Authorization: Bearer $4")
  curl "${args[@]}"
}

new_account() { # <apelido> -> corpo da sessão
  local payload="{\"name\":\"Smoke $1\",\"email\":\"$1+$RUN@test.example\",\"password\":\"$PASSWORD\"}"
  body POST /v1/auth/register "$payload"
}

echo "== health (ADR 02)"
check "healthz returns 200" 200 "$(status GET /healthz)"
check "readyz returns 200 without a session" 200 "$(status GET /readyz)"
READYZ=$(body GET /readyz)
check "the database responds" True "$(field "$READYZ" "['db_ok']")"
check "the schema is the one in this build" True "$(field "$READYZ" "['schema_ok']")"

for PAGE in privacy terms delete-account; do check "/$PAGE opens without an account" 200 "$(status GET "/$PAGE")"; done

echo "== account and session"
SESSION=$(new_account member)
ACCESS=$(field "$SESSION" "['access_token']")
REFRESH=$(field "$SESSION" "['refresh_token']")
EMAIL="member+$RUN@test.example"
check "signing up returns a session" ok "$([ -n "$ACCESS" ] && echo ok || echo empty)"
check "/v1/me belongs to whoever signed in" "$EMAIL" "$(field "$(body GET /v1/me "" "$ACCESS")" "['email']")"
check "without a token, /v1/me returns 401" 401 "$(status GET /v1/me)"
check "the session renews" 200 "$(status POST /v1/auth/refresh "{\"refresh_token\":\"$REFRESH\"}")"

check "asking for the code that confirms the email returns 204" 204 "$(status POST /v1/me/email/code "" "$ACCESS")"
check "a wrong code returns 400" 400 "$(status POST /v1/me/email/confirm '{"code":"wrong"}' "$ACCESS")"

SOCIAL="dev:$(python3 -c "import base64,json,sys; print(base64.urlsafe_b64encode(json.dumps({'sub':sys.argv[1],'email':sys.argv[1]+'@test.example','name':'Smoke Social'}).encode()).decode().rstrip('='))" "social+$RUN")"
SOCIAL="{\"provider\":\"google\",\"id_token\":\"$SOCIAL\"}"
SOCIAL_ACCESS=$(field "$(body POST /v1/auth/social "$SOCIAL")" "['access_token']")
check "signing in with Google creates an account with no password" False \
  "$(field "$(body GET /v1/me "" "$SOCIAL_ACCESS")" "['has_password']")"
check "and it is deleted without one" 204 "$(status DELETE /v1/me '{}' "$SOCIAL_ACCESS")"

CRASH="{\"platform\":\"ios\",\"app_version\":\"0\",\"system\":\"smoke\",\"title\":\"Smoke\",\"stack\":\"\"}"
check "a crash report is accepted without an account" 204 "$(status POST /v1/crashes "$CRASH")"

echo "== notes: publish, read without an account, delete"
NOTE="{\"title\":\"Note $RUN\",\"body\":\"Note text.\"}"
check "without permission, publishing returns 403" 403 "$(status POST /v1/notes "$NOTE" "$ACCESS")"
check "getting the Publish permission returns 204" 204 "$(status POST /v1/dev/promote '{"role":"publish"}' "$ACCESS")"
NOTE_ID=$(field "$(body POST /v1/notes "$NOTE" "$ACCESS")" "['id']")
check "the note is first in the list, for someone without an account" "${NOTE_ID:-empty}" \
  "$(field "$(body GET /v1/notes)" "['notes'][0]['id']")"
check "deleting returns 204" 204 "$(status DELETE "/v1/notes/$NOTE_ID" "" "$ACCESS")"

echo "== the test notebook: the API (ADR 03)"
TESTER=$(field "$(new_account tester)" "['access_token']")
status POST /v1/dev/promote '{"role":"tests"}' "$TESTER" > /dev/null
check "with Tests, the catalog opens" 200 "$(status GET /v1/test-notebook/catalog "" "$TESTER")"
NEW_RUN="{\"name\":\"Smoke $RUN\",\"ios_build\":\"0.1 (1)\"}"
RUN_ID=$(field "$(body POST /v1/test-notebook/runs "$NEW_RUN" "$TESTER")" "['id']")
check "opening a run returns an id" ok "$([ -n "$RUN_ID" ] && echo ok || echo empty)"
RESULTS="/v1/test-notebook/runs/$RUN_ID/results"
MARK='{"case_id":"notes.publish","platform":"ios","status":"passed"}'
check "marking as passed returns 200" 200 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"

echo "== the test notebook: the pages"
JAR=$(mktemp)
PNG=$(mktemp)
trap 'rm -f "$JAR" "$PNG"' EXIT
web() { # <método> <caminho> [field=valor...] -> código HTTP, com o cookie do jar
  local m=$1 p=$2
  shift 2
  local args=(-s -o /dev/null -w '%{http_code}' -b "$JAR" -c "$JAR" -X "$m" "$BASE$p")
  local f
  for f in "$@"; do args+=(--data-urlencode "$f"); done
  curl "${args[@]}"
}
check "without a cookie, the notebook asks to enter from the app (401)" 401 "$(web GET /app/tests)"
check "a made-up code does not get in (401)" 401 "$(web GET "/app/tests/enter?code=made-up")"
CODE=$(field "$(body POST /v1/test-notebook/sign-in-code "" "$TESTER")" "['code']")
check "the code becomes a cookie and leads to the notebook (303)" 303 "$(web GET "/app/tests/enter?code=$CODE")"
check "the same code does not get in twice (401)" 401 \
  "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/app/tests/enter?code=$CODE")"
check "with the cookie, the list of runs opens" 200 "$(web GET /app/tests)"
PAGE="/app/tests/runs/$RUN_ID"
check "the run opens on the notes tab" 200 "$(web GET "$PAGE?tab=notes&platform=android")"
check "marking from the page saves (303)" 303 "$(web POST "$PAGE/mark" \
  case=notes.delete platform=ios feature=notes status=failed "comment=the note came back")"
check "a POST from another site is refused, even with the cookie (403)" 403 "$(curl -s -o /dev/null -w '%{http_code}' \
  -b "$JAR" -H 'Sec-Fetch-Site: cross-site' -X POST "$BASE$PAGE/mark" \
  --data-urlencode case=notes.delete --data-urlencode platform=ios --data-urlencode status=passed)"
python3 -c "import base64,sys; open(sys.argv[1],'wb').write(base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='))" "$PNG"
check "a failure with a screenshot saves (303)" 303 "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" \
  -X POST "$BASE$PAGE/mark" -F case=notes.offline -F platform=ios -F feature=notes \
  -F status=failed -F "comment=blank screen" -F "photos=@$PNG;type=image/png")"
DETAIL=$(body GET "/v1/test-notebook/runs/$RUN_ID" "" "$TESTER")
PHOTO=$(field "$DETAIL" "and [m for m in json.loads(sys.argv[1])['results'] if m['case_id'] == 'notes.offline'][0]['photo_urls'][0]")
check "and the screenshot opens" 200 "$(curl -s -o /dev/null -w '%{http_code}' "$PHOTO")"
REPORT=$(curl -s -b "$JAR" "$BASE$PAGE/report")
check "the report carries the failure with the comment" ok \
  "$(python3 -c "import sys; r=sys.argv[1]; print('ok' if 'notes.delete' in r and 'the note came back' in r else 'missing')" "$REPORT")"
HEADERS=$(curl -s -D - -o /dev/null -b "$JAR" "$BASE/app/tests" | tr '[:upper:]' '[:lower:]')
check "the page has a CSP, and no script" ok \
  "$(python3 -c "import sys; h=sys.argv[1]; print('ok' if 'content-security-policy' in h and 'script-src' not in h else 'missing')" "$HEADERS")"
check "closing the run returns 200" 200 "$(status POST "/v1/test-notebook/runs/$RUN_ID/close" "" "$TESTER")"

echo "== notifications"
DEVICE="{\"token\":\"smoke-$RUN\",\"platform\":\"ios\"}"
check "registering the device returns 204" 204 "$(status PUT /v1/me/device "$DEVICE" "$ACCESS")"
check "and it asks for a session" 401 "$(status PUT /v1/me/device "$DEVICE")"
check "the app knows which platforms have notifications" ok \
  "$(python3 -c "import json,sys; print('ok' if isinstance(json.loads(sys.argv[1])['push_platforms'], list) else 'missing')" "$(body GET /v1/app)")"

echo "== deleting the account (and cleaning up this run)"
CONFIRM="{\"password\":\"$PASSWORD\"}"
check "deleting returns 204" 204 "$(status DELETE /v1/me "$CONFIRM" "$ACCESS")"
check "the deleted account's token is no longer valid" 401 "$(status GET /v1/me "" "$ACCESS")"
check "the tester's account is deleted too" 204 "$(status DELETE /v1/me "$CONFIRM" "$TESTER")"

echo
if [ "$FAILURES" -gt 0 ]; then
  echo "$FAILURES check(s) failed"
  exit 1
fi
echo "all good"
