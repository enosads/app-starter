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

echo "== account and session"
SESSION=$(new_account member)
ACCESS=$(field "$SESSION" "['access_token']")
REFRESH=$(field "$SESSION" "['refresh_token']")
EMAIL="member+$RUN@test.example"
check "signing up returns a session" ok "$([ -n "$ACCESS" ] && echo ok || echo empty)"
check "/v1/me belongs to whoever signed in" "$EMAIL" "$(field "$(body GET /v1/me "" "$ACCESS")" "['email']")"
check "without a token, /v1/me returns 401" 401 "$(status GET /v1/me)"
DUPLICATE="{\"name\":\"Other\",\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}"
check "a repeated email returns 409" 409 "$(status POST /v1/auth/register "$DUPLICATE")"
SHORT="{\"name\":\"Short\",\"email\":\"short+$RUN@test.example\",\"password\":\"123\"}"
check "a short password returns 422" 422 "$(status POST /v1/auth/register "$SHORT")"
WRONG="{\"email\":\"$EMAIL\",\"password\":\"wrong-123\"}"
check "a wrong password returns 401" 401 "$(status POST /v1/auth/login "$WRONG")"

OLD_REFRESH="{\"refresh_token\":\"$REFRESH\"}"
RENEWED=$(body POST /v1/auth/refresh "$OLD_REFRESH")
NEW_REFRESH=$(field "$RENEWED" "['refresh_token']")
check "renewing replaces the refresh token" ok \
  "$([ -n "$NEW_REFRESH" ] && [ "$NEW_REFRESH" != "$REFRESH" ] && echo ok || echo same)"
check "reusing the old refresh token returns 401" 401 "$(status POST /v1/auth/refresh "$OLD_REFRESH")"
STOLEN="{\"refresh_token\":\"$NEW_REFRESH\"}"
check "and takes the new one down too (theft detection)" 401 "$(status POST /v1/auth/refresh "$STOLEN")"
FORGOT="{\"email\":\"nobody+$RUN@test.example\"}"
check "asking for a code for an email with no account returns 204" 204 "$(status POST /v1/auth/password/forgot "$FORGOT")"

echo "== notes: open reading, writing with permission"
NOTE_TITLE="Note $RUN"
NOTE="{\"title\":\"$NOTE_TITLE\",\"body\":\"Note text.\"}"
check "without an account, the list opens" 200 "$(status GET /v1/notes)"
check "without an account, publishing returns 401" 401 "$(status POST /v1/notes "$NOTE")"
check "without permission, publishing returns 403" 403 "$(status POST /v1/notes "$NOTE" "$ACCESS")"
check "getting the Publish permission returns 204" 204 "$(status POST /v1/dev/promote '{"role":"publish"}' "$ACCESS")"
CREATED=$(body POST /v1/notes "$NOTE" "$ACCESS")
NOTE_ID=$(field "$CREATED" "['id']")
check "with the permission, it publishes" "$NOTE_TITLE" "$(field "$CREATED" "['title']")"
check "the note is first in the list, for someone without an account" "$NOTE_ID" \
  "$(field "$(body GET /v1/notes)" "['notes'][0]['id']")"
check "an empty title returns 422" 422 "$(status POST /v1/notes '{"title":"  "}' "$ACCESS")"
check "a made-up cursor returns 400" 400 "$(status GET "/v1/notes?cursor=xyz")"
check "deleting returns 204" 204 "$(status DELETE "/v1/notes/$NOTE_ID" "" "$ACCESS")"
check "deleting again returns 404" 404 "$(status DELETE "/v1/notes/$NOTE_ID" "" "$ACCESS")"

echo "== feature flags"
check "without Admin, turning one on returns 403" 403 "$(status PUT /v1/features/note_share '{"enabled":true}' "$ACCESS")"
status POST /v1/dev/promote '{"role":"admin"}' "$ACCESS" > /dev/null
BEFORE=$(field "$(body GET /v1/app)" "['features'].get('note_share', False)")
check "Admin turns it on" 200 "$(status PUT /v1/features/note_share '{"enabled":true}' "$ACCESS")"
check "and the app sees it on boot, without an account" True "$(field "$(body GET /v1/app)" "['features']['note_share']")"
check "an unknown flag returns 422" 422 "$(status PUT /v1/features/does_not_exist '{"enabled":true}' "$ACCESS")"
# Devolve a bandeira ao que era: ela vale para todo mundo, inclusive para a próxima rodada.
RESTORE=$([ "$BEFORE" = "True" ] && echo '{"enabled":true}' || echo '{"enabled":false}')
status PUT /v1/features/note_share "$RESTORE" "$ACCESS" > /dev/null

echo "== the test notebook: the API (ADR 03)"
TESTER=$(field "$(new_account tester)" "['access_token']")
check "without an account, the catalog returns 401" 401 "$(status GET /v1/test-notebook/catalog)"
check "without Tests, the catalog returns 403" 403 "$(status GET /v1/test-notebook/catalog "" "$TESTER")"
check "without Tests, the entry code returns 403" 403 "$(status POST /v1/test-notebook/sign-in-code "" "$TESTER")"
status POST /v1/dev/promote '{"role":"tests"}' "$TESTER" > /dev/null
check "with Tests, the catalog opens" 200 "$(status GET /v1/test-notebook/catalog "" "$TESTER")"
check "Admin reads the catalog as a superset" 200 "$(status GET /v1/test-notebook/catalog "" "$ACCESS")"

NEW_RUN="{\"name\":\"Smoke $RUN\",\"ios_build\":\"0.1 (1)\"}"
RUN_ID=$(field "$(body POST /v1/test-notebook/runs "$NEW_RUN" "$TESTER")" "['id']")
check "opening a run returns an id" ok "$([ -n "$RUN_ID" ] && echo ok || echo empty)"
RESULTS="/v1/test-notebook/runs/$RUN_ID/results"
MARK='{"case_id":"notes.publish","platform":"ios","status":"passed"}'
check "marking as passed returns 200" 200 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"android","status":"failed","comment":" "}'
check "a failure without a comment returns 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"android","status":"failed","comment":"the note disappeared"}'
check "a failure with a comment returns 200" 200 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.does-not-exist","platform":"ios","status":"passed"}'
check "a case that does not exist returns 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"web","status":"passed"}'
check "a platform the case does not have returns 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"ios","status":"blocked","comment":"no device"}'
status PUT "$RESULTS" "$MARK" "$TESTER" > /dev/null
DETAIL=$(body GET "/v1/test-notebook/runs/$RUN_ID" "" "$TESTER")
check "marking again replaces: two marks, not three" 2 "$(field "$DETAIL" "['results'].__len__()")"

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
check "a closed run takes no marks (409)" 409 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"

echo "== deleting the account (and cleaning up this run)"
check "a wrong password does not delete (403)" 403 "$(status DELETE /v1/me '{"password":"wrong-123"}' "$ACCESS")"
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
