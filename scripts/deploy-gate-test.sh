#!/usr/bin/env bash
# Prova o `deploy-gate.sh` fora do CI, com `flyctl` e `curl` falsos.
#
#   scripts/deploy-gate-test.sh
#
# Cada cenário monta uma lista de máquinas e as respostas que cada uma dá ao
# `/readyz` (uma por leitura; a última se repete), roda o gate com tempos curtos
# e confere se ele aprovou ou reprovou. Os cenários que reprovam são as
# sabotagens: se o gate voltar a perguntar ao balanceador, ou a aceitar a
# máquina com versão velha, é aqui que fica vermelho.
set -uo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
GATE=$HERE/deploy-gate.sh
SHA=novo123
OLD=velho456
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# Os falsos. O `flyctl` devolve $FAKE/machines.json e anota quem foi acordado;
# o `curl` lê o header `fly-force-instance-id` e responde a partir de
# $FAKE/resp-<id>. Sem o header, responde como o balanceador: sempre a máquina
# boa — é o que faria um gate ingênuo passar.
mkdir -p "$TMP/bin"
cat >"$TMP/bin/flyctl" <<'EOF'
#!/usr/bin/env bash
case "$1 $2" in
  "machines list") cat "$FAKE/machines.json" ;;
  "machine start") echo "$3" >>"$FAKE/started"; exit "${FAKE_START_FAILS:-0}" ;;
  *) echo "flyctl falso: comando inesperado: $*" >&2; exit 9 ;;
esac
EOF
cat >"$TMP/bin/curl" <<'EOF'
#!/usr/bin/env bash
id=""
while [ $# -gt 0 ]; do
  [ "$1" = "-H" ] && case "$2" in fly-force-instance-id:*) id=${2#*: } ;; esac
  shift
done
[ -z "$id" ] && id=$(cat "$FAKE/balancer")
arq="$FAKE/resp-$id"
[ -f "$arq" ] || { printf '\n000'; exit 0; }
n=$(cat "$arq.n" 2>/dev/null || echo 0)
total=$(wc -l <"$arq" | tr -d ' ')
linha=$((n + 1)); [ "$linha" -gt "$total" ] && linha=$total
echo $((n + 1)) >"$arq.n"
read -r code corpo < <(sed -n "${linha}p" "$arq")
printf '%s\n%s' "$corpo" "$code"
EOF
chmod +x "$TMP/bin/flyctl" "$TMP/bin/curl"

ok() { printf '200 {"status":"ok","version":"%s","machine":"%s","uptime_s":30}\n' "$2" "$1"; }

failures=0
scenario=0

# cenario <nome> <esperado: passa|reprova> — os arquivos já estão em $FAKE
runs() {
  local nome=$1 want=$2 saida code
  saida=$(FAKE=$FAKE FLYCTL="$TMP/bin/flyctl" CURL="$TMP/bin/curl" \
    GATE_WAIT=2 GATE_GRACE=1 GATE_INTERVAL=0.2 "$GATE" starter-api https://starter-api.fly.dev "$SHA" 2>&1)
  code=$?
  if { [ "$want" = passa ] && [ $code -eq 0 ]; } || { [ "$want" = reprova ] && [ $code -eq 1 ]; }; then
    echo "ok: $nome ($want)"
  else
    echo "FALHOU: $nome — esperava '$want', o gate saiu $code"
    printf '%s\n' "$saida" | sed 's/^/    /'
    failures=$((failures + 1))
  fi
  ULTIMA_SAIDA=$saida
}

novo() {
  scenario=$((scenario + 1))
  FAKE=$TMP/c$scenario
  mkdir -p "$FAKE"
  echo "${1:-a}" >"$FAKE/balancer"
}

machines() { # maquinas "a:started" "b:stopped" ...
  local items="" m
  for m in "$@"; do
    items="$items{\"id\":\"${m%%:*}\",\"state\":\"${m#*:}\",\"config\":{\"metadata\":{\"fly_process_group\":\"app\"}}},"
  done
  echo "[${items%,}]" >"$FAKE/machines.json"
}

# 1. As duas com este build: passa.
novo; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
runs "duas máquinas com este build" passa

# 2. Sabotagem central: o balanceador só mostra a boa, e a
#    segunda continua na versão velha. Tem de reprovar.
novo a; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok b $OLD >"$FAKE/resp-b"
runs "segunda máquina na versão velha" reprova
case "$ULTIMA_SAIDA" in *"máquina b"*) ;; *) echo "FALHOU: a reprovação não nomeou a máquina b"; failures=$((failures + 1)) ;; esac

# 3. A segunda sobe 503.
novo; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; echo '503 {"status":"degraded","version":"novo123","machine":"b"}' >"$FAKE/resp-b"
runs "segunda máquina em 503" reprova

# 4. Header ignorado: a resposta vem sempre da máquina a, mesmo perguntando a b.
novo; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok a $SHA >"$FAKE/resp-b"
runs "header ignorado (quem responde é outra máquina)" reprova

# 5. Confirma, e recai na carência.
novo; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"
{ ok b $SHA; ok b $SHA; echo '503 {"status":"degraded","version":"novo123","machine":"b"}'; } >"$FAKE/resp-b"
runs "segunda máquina recai durante a carência" reprova

# 6. Demora a aparecer, mas aparece dentro da espera: passa.
novo; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; { ok b $OLD; ok b $OLD; ok b $SHA; } >"$FAKE/resp-b"
runs "segunda máquina chega atrasada" passa

# 7. Máquina parada é acordada e perguntada.
novo; machines a:started b:stopped
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
runs "máquina parada é acordada" passa
grep -qx b "$FAKE/started" 2>/dev/null || { echo "FALHOU: a máquina parada não foi acordada"; failures=$((failures + 1)); }

# 8. Máquina parada que não acorda: reprova.
novo; machines a:started b:stopped
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
FAKE_START_FAILS=1 runs "máquina parada que não acorda" reprova

# 9. Nenhuma máquina: não há o que provar, e isso não é aprovação.
novo; echo '[]' >"$FAKE/machines.json"
runs "nenhuma máquina" reprova

# 10. Máquina destruída fica de fora; uma só, com este build, passa.
novo; machines a:started z:destroyed
ok a $SHA >"$FAKE/resp-a"
runs "máquina destruída não entra na conta" passa

echo
if [ $failures -ne 0 ]; then
  echo "$failures cenário(s) falharam"
  exit 1
fi
echo "todos os $scenario cenários do gate passaram"
