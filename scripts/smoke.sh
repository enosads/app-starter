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
# - **Sob `set -e`, extrair campo de um POST que falhou derruba o script** e o
#   smoke termina sem dizer quantas falhas houve. Use `campo`, que devolve vazio,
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
    echo "ERRO: esta bateria só roda contra a sua máquina, e o alvo é $BASE." >&2
    echo "  Para um alvo publicado (ENV=prod): ./scripts/smoke-prod.sh $BASE" >&2
    exit 1
    ;;
esac

RUN="$(date +%s)-$$"
PASSWORD="senha-smoke-123"
FAILURES=0

check() { # <descrição> <esperado> <obtido>
  if [ "$2" = "$3" ]; then
    echo "  ok: $1"
  else
    echo "  FALHOU: $1 (esperado $2, obtido $3)"
    FAILURES=$((FAILURES + 1))
  fi
}

campo() { # <corpo> <expressão python, ex.: ['id']> -> valor, ou vazio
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
  local payload="{\"name\":\"Smoke $1\",\"email\":\"$1+$RUN@teste.example\",\"password\":\"$PASSWORD\"}"
  body POST /v1/auth/register "$payload"
}

echo "== saúde (ADR 02)"
check "healthz responde 200" 200 "$(status GET /healthz)"
check "readyz responde 200 sem sessão" 200 "$(status GET /readyz)"
READYZ=$(body GET /readyz)
check "o banco responde" True "$(campo "$READYZ" "['db_ok']")"
check "o schema é o deste build" True "$(campo "$READYZ" "['schema_ok']")"

echo "== conta e sessão"
SESSION=$(new_account member)
ACCESS=$(campo "$SESSION" "['access_token']")
REFRESH=$(campo "$SESSION" "['refresh_token']")
EMAIL="member+$RUN@teste.example"
check "cadastrar devolve uma sessão" ok "$([ -n "$ACCESS" ] && echo ok || echo vazio)"
check "o /v1/me é de quem entrou" "$EMAIL" "$(campo "$(body GET /v1/me "" "$ACCESS")" "['email']")"
check "sem token, o /v1/me responde 401" 401 "$(status GET /v1/me)"
DUPLICATE="{\"name\":\"Outra\",\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}"
check "e-mail repetido responde 409" 409 "$(status POST /v1/auth/register "$DUPLICATE")"
SHORT="{\"name\":\"Curta\",\"email\":\"short+$RUN@teste.example\",\"password\":\"123\"}"
check "senha curta responde 422" 422 "$(status POST /v1/auth/register "$SHORT")"
WRONG="{\"email\":\"$EMAIL\",\"password\":\"errada-123\"}"
check "senha errada responde 401" 401 "$(status POST /v1/auth/login "$WRONG")"

OLD_REFRESH="{\"refresh_token\":\"$REFRESH\"}"
RENEWED=$(body POST /v1/auth/refresh "$OLD_REFRESH")
NEW_REFRESH=$(campo "$RENEWED" "['refresh_token']")
check "renovar troca o refresh token" ok \
  "$([ -n "$NEW_REFRESH" ] && [ "$NEW_REFRESH" != "$REFRESH" ] && echo ok || echo igual)"
check "reusar o refresh antigo responde 401" 401 "$(status POST /v1/auth/refresh "$OLD_REFRESH")"
STOLEN="{\"refresh_token\":\"$NEW_REFRESH\"}"
check "e derruba também o novo (detecção de roubo)" 401 "$(status POST /v1/auth/refresh "$STOLEN")"
FORGOT="{\"email\":\"ninguem+$RUN@teste.example\"}"
check "pedir código para e-mail sem conta responde 204" 204 "$(status POST /v1/auth/password/forgot "$FORGOT")"

echo "== avisos: leitura aberta, escrita com permissão"
NOTE_TITLE="Aviso $RUN"
NOTE="{\"title\":\"$NOTE_TITLE\",\"body\":\"Texto do aviso.\"}"
check "sem conta, a lista abre" 200 "$(status GET /v1/notes)"
check "sem conta, publicar responde 401" 401 "$(status POST /v1/notes "$NOTE")"
check "sem permissão, publicar responde 403" 403 "$(status POST /v1/notes "$NOTE" "$ACCESS")"
check "ganhar a permissão Publicar responde 204" 204 "$(status POST /v1/dev/promote '{"role":"publish"}' "$ACCESS")"
CREATED=$(body POST /v1/notes "$NOTE" "$ACCESS")
NOTE_ID=$(campo "$CREATED" "['id']")
check "com a permissão, publica" "$NOTE_TITLE" "$(campo "$CREATED" "['title']")"
check "o aviso é o primeiro da lista, para quem não tem conta" "$NOTE_ID" \
  "$(campo "$(body GET /v1/notes)" "['notes'][0]['id']")"
check "título vazio responde 422" 422 "$(status POST /v1/notes '{"title":"  "}' "$ACCESS")"
check "cursor inventado responde 400" 400 "$(status GET "/v1/notes?cursor=xyz")"
check "apagar responde 204" 204 "$(status DELETE "/v1/notes/$NOTE_ID" "" "$ACCESS")"
check "apagar de novo responde 404" 404 "$(status DELETE "/v1/notes/$NOTE_ID" "" "$ACCESS")"

echo "== bandeiras de recurso"
check "sem Administrar, ligar responde 403" 403 "$(status PUT /v1/features/note_share '{"enabled":true}' "$ACCESS")"
status POST /v1/dev/promote '{"role":"admin"}' "$ACCESS" > /dev/null
BEFORE=$(campo "$(body GET /v1/app)" "['features'].get('note_share', False)")
check "Administrar liga" 200 "$(status PUT /v1/features/note_share '{"enabled":true}' "$ACCESS")"
check "e o app vê no boot, sem conta" True "$(campo "$(body GET /v1/app)" "['features']['note_share']")"
check "bandeira desconhecida responde 422" 422 "$(status PUT /v1/features/nao_existe '{"enabled":true}' "$ACCESS")"
# Devolve a bandeira ao que era: ela vale para todo mundo, inclusive para a próxima rodada.
RESTORE=$([ "$BEFORE" = "True" ] && echo '{"enabled":true}' || echo '{"enabled":false}')
status PUT /v1/features/note_share "$RESTORE" "$ACCESS" > /dev/null

echo "== o caderno de testes: a API (ADR 03)"
TESTER=$(campo "$(new_account tester)" "['access_token']")
check "sem conta, o catálogo responde 401" 401 "$(status GET /v1/test-notebook/catalog)"
check "sem Testes, o catálogo responde 403" 403 "$(status GET /v1/test-notebook/catalog "" "$TESTER")"
check "sem Testes, o código de entrada responde 403" 403 "$(status POST /v1/test-notebook/sign-in-code "" "$TESTER")"
status POST /v1/dev/promote '{"role":"tests"}' "$TESTER" > /dev/null
check "com Testes, o catálogo abre" 200 "$(status GET /v1/test-notebook/catalog "" "$TESTER")"
check "Administrar lê o catálogo pelo superset" 200 "$(status GET /v1/test-notebook/catalog "" "$ACCESS")"

NEW_RUN="{\"name\":\"Smoke $RUN\",\"ios_build\":\"0.1 (1)\"}"
RUN_ID=$(campo "$(body POST /v1/test-notebook/runs "$NEW_RUN" "$TESTER")" "['id']")
check "abrir a rodada devolve um id" ok "$([ -n "$RUN_ID" ] && echo ok || echo vazio)"
RESULTS="/v1/test-notebook/runs/$RUN_ID/results"
MARK='{"case_id":"notes.publish","platform":"ios","status":"passed"}'
check "marcar aprovado responde 200" 200 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"android","status":"failed","comment":" "}'
check "erro sem comentário responde 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"android","status":"failed","comment":"o aviso sumiu"}'
check "erro com comentário responde 200" 200 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.nao-existe","platform":"ios","status":"passed"}'
check "caso que não existe responde 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"web","status":"passed"}'
check "plataforma que o caso não tem responde 422" 422 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"
MARK='{"case_id":"notes.publish","platform":"ios","status":"blocked","comment":"sem aparelho"}'
status PUT "$RESULTS" "$MARK" "$TESTER" > /dev/null
DETAIL=$(body GET "/v1/test-notebook/runs/$RUN_ID" "" "$TESTER")
check "remarcar substitui: duas marcas, não três" 2 "$(campo "$DETAIL" "['results'].__len__()")"

echo "== o caderno de testes: as páginas"
JAR=$(mktemp)
PNG=$(mktemp)
trap 'rm -f "$JAR" "$PNG"' EXIT
web() { # <método> <caminho> [campo=valor...] -> código HTTP, com o cookie do jar
  local m=$1 p=$2
  shift 2
  local args=(-s -o /dev/null -w '%{http_code}' -b "$JAR" -c "$JAR" -X "$m" "$BASE$p")
  local f
  for f in "$@"; do args+=(--data-urlencode "$f"); done
  curl "${args[@]}"
}
check "sem cookie, o caderno pede para entrar pelo app (401)" 401 "$(web GET /app/testes)"
check "código inventado não entra (401)" 401 "$(web GET "/app/testes/entrar?codigo=inventado")"
CODE=$(campo "$(body POST /v1/test-notebook/sign-in-code "" "$TESTER")" "['code']")
check "o código vira cookie e leva ao caderno (303)" 303 "$(web GET "/app/testes/entrar?codigo=$CODE")"
check "o mesmo código não entra duas vezes (401)" 401 \
  "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/app/testes/entrar?codigo=$CODE")"
check "com o cookie, a lista de rodadas abre" 200 "$(web GET /app/testes)"
PAGE="/app/testes/rodadas/$RUN_ID"
check "a rodada abre na aba de avisos" 200 "$(web GET "$PAGE?aba=notes&plataforma=android")"
check "marcar pela página salva (303)" 303 "$(web POST "$PAGE/marcar" \
  case=notes.delete platform=ios feature=notes status=failed "comment=o aviso voltou")"
check "POST de outro site é recusado, mesmo com cookie (403)" 403 "$(curl -s -o /dev/null -w '%{http_code}' \
  -b "$JAR" -H 'Sec-Fetch-Site: cross-site' -X POST "$BASE$PAGE/marcar" \
  --data-urlencode case=notes.delete --data-urlencode platform=ios --data-urlencode status=passed)"
python3 -c "import base64,sys; open(sys.argv[1],'wb').write(base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='))" "$PNG"
check "erro com print salva (303)" 303 "$(curl -s -o /dev/null -w '%{http_code}' -b "$JAR" \
  -X POST "$BASE$PAGE/marcar" -F case=notes.offline -F platform=ios -F feature=notes \
  -F status=failed -F "comment=tela em branco" -F "photos=@$PNG;type=image/png")"
DETAIL=$(body GET "/v1/test-notebook/runs/$RUN_ID" "" "$TESTER")
PHOTO=$(campo "$DETAIL" "and [m for m in json.loads(sys.argv[1])['results'] if m['case_id'] == 'notes.offline'][0]['photo_urls'][0]")
check "e o print abre" 200 "$(curl -s -o /dev/null -w '%{http_code}' "$PHOTO")"
REPORT=$(curl -s -b "$JAR" "$BASE$PAGE/relatorio")
check "o relatório traz o erro com o comentário" ok \
  "$(python3 -c "import sys; r=sys.argv[1]; print('ok' if 'notes.delete' in r and 'o aviso voltou' in r else 'faltou')" "$REPORT")"
HEADERS=$(curl -s -D - -o /dev/null -b "$JAR" "$BASE/app/testes" | tr '[:upper:]' '[:lower:]')
check "a página tem CSP, e sem script" ok \
  "$(python3 -c "import sys; h=sys.argv[1]; print('ok' if 'content-security-policy' in h and 'script-src' not in h else 'faltou')" "$HEADERS")"
check "fechar a rodada responde 200" 200 "$(status POST "/v1/test-notebook/runs/$RUN_ID/close" "" "$TESTER")"
check "rodada fechada não aceita marca (409)" 409 "$(status PUT "$RESULTS" "$MARK" "$TESTER")"

echo "== excluir a conta (e a limpeza desta rodada)"
check "senha errada não exclui (403)" 403 "$(status DELETE /v1/me '{"password":"errada-123"}' "$ACCESS")"
CONFIRM="{\"password\":\"$PASSWORD\"}"
check "excluir responde 204" 204 "$(status DELETE /v1/me "$CONFIRM" "$ACCESS")"
check "o token da conta excluída não vale mais" 401 "$(status GET /v1/me "" "$ACCESS")"
check "a conta de quem testou também sai" 204 "$(status DELETE /v1/me "$CONFIRM" "$TESTER")"

echo
if [ "$FAILURES" -gt 0 ]; then
  echo "$FAILURES verificação(ões) falharam"
  exit 1
fi
echo "tudo certo"
