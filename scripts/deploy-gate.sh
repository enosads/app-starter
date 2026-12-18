#!/usr/bin/env bash
# O gate do deploy: o `/readyz` de **cada máquina** confirma este build (ADR 01).
#
#   scripts/deploy-gate.sh <app> <url-pública> <sha>
#
# Perguntar só ao endereço público deixa o balanceador escolher quem responde: com duas
# instâncias, uma quebrada escaparia se todas as leituras caíssem na outra. A lista vem do
# `flyctl machines list`, e cada máquina é perguntada pelo nome, com o header
# `fly-force-instance-id` — o mesmo endereço público, sem segredo além do
# FLY_API_TOKEN que o deploy já usa.
#
# Header que o proxy ignorasse devolveria a pergunta ao balanceador sem ninguém
# notar. Por isso a resposta só vale se o `.machine` do corpo (o FLY_MACHINE_ID
# de quem respondeu) for a máquina perguntada.
#
# Máquina **parada** (o `auto_stop_machines` dorme a que sobra) também recebeu a
# imagem nova, e acordaria com ela na primeira onda de tráfego sem ninguém ter
# provado nada. O gate a acorda antes de perguntar; o `auto_stop` a põe para
# dormir de novo depois.
#
# Ajustáveis por ambiente (o teste usa valores curtos):
#   GATE_WAIT      quanto esperar todas confirmarem         (180 s)
#   GATE_GRACE     quanto tempo todas têm de se sustentar   (60 s)
#   GATE_INTERVAL  intervalo entre rodadas                  (5 s)
#   FLYCTL, CURL   os binários (o teste troca por falsos)
#
# Sai 0 só se todas as máquinas responderem 200 com `version == sha` dentro da
# espera e continuarem assim pela carência inteira. Qualquer outra coisa sai 1,
# e o workflow reverte para a imagem anterior.
set -uo pipefail

if [ $# -ne 3 ]; then
  echo "usage: $0 <app> <public-url> <sha>" >&2
  exit 2
fi
APP=$1
URL=${2%/}
SHA=$3
WAIT=${GATE_WAIT:-180}
GRACE=${GATE_GRACE:-60}
INTERVAL=${GATE_INTERVAL:-5}
FLYCTL=${FLYCTL:-flyctl}
CURL=${CURL:-curl}

fail() {
  echo "::error::$*"
  exit 1
}

# Só o grupo `app` (o do `http_service`): máquina de outro grupo não atende o
# endereço público, e perguntar a ela seria reprovar por engano.
list=$("$FLYCTL" machines list -a "$APP" --json) || fail "could not list the machines of $APP"
machines=$(printf '%s' "$list" | jq -r '
  .[]
  | select(.state != "destroyed" and .state != "destroying")
  | select((.config.metadata.fly_process_group // "app") == "app")
  | "\(.id) \(.state)"') || fail "the machine list of $APP is not JSON"

ids=""
while read -r id state; do
  [ -z "$id" ] && continue
  ids="$ids $id"
  case "$state" in
    started | starting | replacing | updating) ;;
    *)
      echo "machine $id is $state; waking it up to ask it too"
      "$FLYCTL" machine start "$id" -a "$APP" >/dev/null || fail "could not wake up machine $id"
      ;;
  esac
done <<EOF
$machines
EOF

ids=${ids# }
[ -n "$ids" ] || fail "no machine in the app group of $APP — there is nothing to prove"
echo "machines to prove: $ids"

# ler <id>: pergunta a uma máquina e deixa em `reason` por que ela não serve
# (vazio quando serve). Imprime a leitura e o corpo — é o corpo que diz qual
# sensor reprovou.
read() {
  local id=$1 response code response_body version responder uptime
  response=$("$CURL" -sS -m 10 -H "fly-force-instance-id: $id" -w '\n%{http_code}' "$URL/readyz" 2>/dev/null || true)
  code=$(printf '%s' "$response" | tail -n1)
  response_body=$(printf '%s' "$response" | sed '$d')
  version=$(printf '%s' "$response_body" | jq -r '.version // ""' 2>/dev/null || echo "")
  responder=$(printf '%s' "$response_body" | jq -r '.machine // ""' 2>/dev/null || echo "")
  uptime=$(printf '%s' "$response_body" | jq -r '.uptime_s // "?"' 2>/dev/null || echo "?")
  echo "[$(date -u +%H:%M:%S)] $id http=$code machine=$responder uptime=${uptime}s version=$version"
  [ -n "$response_body" ] && echo "  $response_body"

  reason=""
  if [ "$code" != "200" ]; then
    reason="returned $code"
  elif [ "$responder" != "$id" ]; then
    reason="answered by '${responder}', not $id (the header was not honored)"
  elif [ "$version" != "$SHA" ]; then
    reason="answers with version '${version}', not $SHA"
  fi
}

# Primeiro tempo: cada máquina precisa aparecer com este build respondendo 200.
# Quem já confirmou não é perguntado de novo aqui — a carência é que cobra
# recaída, e cobra de todas ao mesmo tempo.
end=$((SECONDS + WAIT))
missing=$ids
while :; do
  still=""
  for id in $missing; do
    read "$id"
    [ -n "$reason" ] && still="$still $id"
  done
  missing=${still# }
  [ -z "$missing" ] && break
  if [ "$SECONDS" -ge "$end" ]; then
    for id in $missing; do read "$id" >/dev/null; echo "::error::machine $id: $reason"; done
    fail "/readyz did not confirm build $SHA within ${WAIT}s on: $missing"
  fi
  sleep "$INTERVAL"
done

# Segundo tempo: e agora todas têm de continuar assim. Sensor que mede atraso
# não pode ser lido no instante zero — a carência é o
# tempo mínimo para a pergunta ter resposta. Qualquer recaída reprova na hora.
echo "all confirmed; now they have to hold for ${GRACE}s"
end=$((SECONDS + GRACE))
while [ "$SECONDS" -lt "$end" ]; do
  sleep "$INTERVAL"
  for id in $ids; do
    read "$id"
    [ -n "$reason" ] && fail "machine $id $reason after having confirmed the build"
  done
done
echo "done — this build is on every machine ($ids), and it held"
