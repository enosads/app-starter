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
  echo "uso: $0 <app> <url-pública> <sha>" >&2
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
list=$("$FLYCTL" machines list -a "$APP" --json) || fail "não consegui listar as máquinas de $APP"
machines=$(printf '%s' "$list" | jq -r '
  .[]
  | select(.state != "destroyed" and .state != "destroying")
  | select((.config.metadata.fly_process_group // "app") == "app")
  | "\(.id) \(.state)"') || fail "a lista de máquinas de $APP não é JSON"

ids=""
while read -r id state; do
  [ -z "$id" ] && continue
  ids="$ids $id"
  case "$state" in
    started | starting | replacing | updating) ;;
    *)
      echo "máquina $id está $state; acordando para perguntar a ela também"
      "$FLYCTL" machine start "$id" -a "$APP" >/dev/null || fail "não consegui acordar a máquina $id"
      ;;
  esac
done <<EOF
$machines
EOF

ids=${ids# }
[ -n "$ids" ] || fail "nenhuma máquina no grupo app de $APP — não há o que provar"
echo "máquinas a provar: $ids"

# ler <id>: pergunta a uma máquina e deixa em `reason` por que ela não serve
# (vazio quando serve). Imprime a leitura e o corpo — é o corpo que diz qual
# sensor reprovou.
read() {
  local id=$1 response code response_body version quem vida
  response=$("$CURL" -sS -m 10 -H "fly-force-instance-id: $id" -w '\n%{http_code}' "$URL/readyz" 2>/dev/null || true)
  code=$(printf '%s' "$response" | tail -n1)
  response_body=$(printf '%s' "$response" | sed '$d')
  version=$(printf '%s' "$response_body" | jq -r '.version // ""' 2>/dev/null || echo "")
  quem=$(printf '%s' "$response_body" | jq -r '.machine // ""' 2>/dev/null || echo "")
  vida=$(printf '%s' "$response_body" | jq -r '.uptime_s // "?"' 2>/dev/null || echo "?")
  echo "[$(date -u +%H:%M:%S)] $id http=$code machine=$quem uptime=${vida}s version=$version"
  [ -n "$response_body" ] && echo "  $response_body"

  reason=""
  if [ "$code" != "200" ]; then
    reason="respondeu $code"
  elif [ "$quem" != "$id" ]; then
    reason="quem respondeu foi '${quem}', e não $id (o header não foi obedecido)"
  elif [ "$version" != "$SHA" ]; then
    reason="responde pela versão '${version}', e não por $SHA"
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
    for id in $missing; do read "$id" >/dev/null; echo "::error::máquina $id: $reason"; done
    fail "o /readyz não confirmou o build $SHA em ${WAIT}s em: $missing"
  fi
  sleep "$INTERVAL"
done

# Segundo tempo: e agora todas têm de continuar assim. Sensor que mede atraso
# não pode ser lido no instante zero — a carência é o
# tempo mínimo para a pergunta ter resposta. Qualquer recaída reprova na hora.
echo "todas confirmaram; agora têm de se sustentar por ${GRACE}s"
end=$((SECONDS + GRACE))
while [ "$SECONDS" -lt "$end" ]; do
  sleep "$INTERVAL"
  for id in $ids; do
    read "$id"
    [ -n "$reason" ] && fail "máquina $id $reason depois de já ter confirmado o build"
  done
done
echo "pronto — é este build em todas as máquinas ($ids), e ele se sustentou"
