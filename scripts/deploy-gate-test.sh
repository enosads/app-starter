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
SHA=new123
OLD=old456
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
  *) echo "fake flyctl: unexpected command: $*" >&2; exit 9 ;;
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
file="$FAKE/resp-$id"
[ -f "$file" ] || { printf '\n000'; exit 0; }
n=$(cat "$file.n" 2>/dev/null || echo 0)
total=$(wc -l <"$file" | tr -d ' ')
line=$((n + 1)); [ "$line" -gt "$total" ] && line=$total
echo $((n + 1)) >"$file.n"
read -r code body < <(sed -n "${line}p" "$file")
printf '%s\n%s' "$body" "$code"
EOF
chmod +x "$TMP/bin/flyctl" "$TMP/bin/curl"

ok() { printf '200 {"status":"ok","version":"%s","machine":"%s","uptime_s":30}\n' "$2" "$1"; }

failures=0
scenario=0

# runs <name> <want: pass|fail> — os arquivos já estão em $FAKE
runs() {
  local name=$1 want=$2 output code
  output=$(FAKE=$FAKE FLYCTL="$TMP/bin/flyctl" CURL="$TMP/bin/curl" \
    GATE_WAIT=2 GATE_GRACE=2 GATE_INTERVAL=0.2 "$GATE" starter-api https://starter-api.fly.dev "$SHA" 2>&1)
  code=$?
  if { [ "$want" = pass ] && [ $code -eq 0 ]; } || { [ "$want" = fail ] && [ $code -eq 1 ]; }; then
    echo "ok: $name ($want)"
  else
    echo "FAILED: $name — want '$want', the gate exited $code"
    printf '%s\n' "$output" | sed 's/^/    /'
    failures=$((failures + 1))
  fi
  LAST_OUTPUT=$output
}

reset() {
  scenario=$((scenario + 1))
  FAKE=$TMP/c$scenario
  mkdir -p "$FAKE"
  echo "${1:-a}" >"$FAKE/balancer"
}

machines() { # machines "a:started" "b:stopped" ...
  local items="" m
  for m in "$@"; do
    items="$items{\"id\":\"${m%%:*}\",\"state\":\"${m#*:}\",\"config\":{\"metadata\":{\"fly_process_group\":\"app\"}}},"
  done
  echo "[${items%,}]" >"$FAKE/machines.json"
}

# 1. As duas com este build: passa.
reset; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
runs "two machines on this build" pass

# 2. Sabotagem central: o balanceador só mostra a boa, e a
#    segunda continua na versão velha. Tem de reprovar.
reset a; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok b $OLD >"$FAKE/resp-b"
runs "second machine on the old version" fail
case "$LAST_OUTPUT" in *"machine b"*) ;; *) echo "FAILED: the rejection did not name machine b"; failures=$((failures + 1)) ;; esac

# 3. A segunda sobe 503.
reset; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; echo '503 {"status":"degraded","version":"new123","machine":"b"}' >"$FAKE/resp-b"
runs "second machine on 503" fail

# 4. Header ignorado: a resposta vem sempre da máquina a, mesmo perguntando a b.
reset; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; ok a $SHA >"$FAKE/resp-b"
runs "header ignored (another machine answers)" fail

# 5. Confirma, e recai na carência.
reset; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"
{ ok b $SHA; ok b $SHA; echo '503 {"status":"degraded","version":"new123","machine":"b"}'; } >"$FAKE/resp-b"
runs "second machine falls back during the grace period" fail

# 6. Demora a aparecer, mas aparece dentro da espera: passa.
reset; machines a:started b:started
ok a $SHA >"$FAKE/resp-a"; { ok b $OLD; ok b $OLD; ok b $SHA; } >"$FAKE/resp-b"
runs "second machine arrives late" pass

# 7. Máquina parada é acordada e perguntada.
reset; machines a:started b:stopped
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
runs "a stopped machine is woken up" pass
grep -qx b "$FAKE/started" 2>/dev/null || { echo "FAILED: the stopped machine was not woken up"; failures=$((failures + 1)); }

# 8. Máquina parada que não acorda: reprova.
reset; machines a:started b:stopped
ok a $SHA >"$FAKE/resp-a"; ok b $SHA >"$FAKE/resp-b"
FAKE_START_FAILS=1 runs "a stopped machine that does not wake up" fail

# 9. Nenhuma máquina: não há o que provar, e isso não é aprovação.
reset; echo '[]' >"$FAKE/machines.json"
runs "no machine" fail

# 10. Máquina destruída fica de fora; uma só, com este build, passa.
reset; machines a:started z:destroyed
ok a $SHA >"$FAKE/resp-a"
runs "a destroyed machine does not count" pass

echo
if [ $failures -ne 0 ]; then
  echo "$failures scenario(s) failed"
  exit 1
fi
echo "all $scenario gate scenarios passed"
