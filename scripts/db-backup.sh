#!/usr/bin/env bash
# Copia um banco inteiro para um arquivo, e ensaia a volta dele.
#
#   scripts/db-backup.sh dump    <url> <arquivo>   grava a cópia
#   scripts/db-backup.sh rehearse <url>            copia, restaura num banco descartável e compara
#
# Backup que nunca voltou é uma esperança, não um backup: o `rehearse` é o que prova. Ele só
# **lê** o banco de origem; a volta acontece num Postgres temporário do Docker, que some no fim.
# O roteiro de produção está em docs/database.md.
#
# As ferramentas saem da imagem `postgres:18`, a mesma major do servidor: `pg_dump` mais velho
# que o banco se recusa a copiar.
set -euo pipefail

IMAGE="postgres:18-alpine"
MODE="${1:-}"
URL="${2:-}"
[ -n "$URL" ] || { sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }

# De dentro do container, `localhost` é o container: o banco desta máquina tem outro nome.
INSIDE=$(printf '%s' "$URL" | sed -E 's#@(localhost|127\.0\.0\.1)([:/])#@host.docker.internal\2#')
tools() { docker run --rm -i --add-host=host.docker.internal:host-gateway -e SOURCE="$INSIDE" "$IMAGE" "$@"; }

dump() { # <arquivo>
  # A URL entra por variável, e não na linha de comando, para a senha não aparecer no `ps`.
  # shellcheck disable=SC2016
  tools sh -c 'pg_dump --format=custom --no-owner --no-privileges "$SOURCE"' > "$1"
}

# Linhas de cada tabela, contadas de verdade: a estimativa do catálogo não serve de prova.
COUNTS="select table_name || ' ' || (xpath('/row/n/text()', query_to_xml(format('select count(*) n from %I.%I', table_schema, table_name), false, true, '')))[1]
from information_schema.tables where table_schema = 'public' and table_type = 'BASE TABLE' order by 1"

case "$MODE" in
  dump)
    FILE="${3:?usage: db-backup.sh dump <url> <file>}"
    umask 077 # a cópia tem os dados de todo mundo
    dump "$FILE"
    echo "saved $FILE ($(wc -c < "$FILE" | tr -d ' ') bytes)"
    ;;
  rehearse)
    DIR=$(mktemp -d)
    NAME="db-rehearsal-$$"
    trap 'docker rm -f "$NAME" > /dev/null 2>&1 || true; rm -rf "$DIR"' EXIT
    dump "$DIR/copy.dump"
    docker run -d --name "$NAME" -e POSTGRES_PASSWORD=rehearsal "$IMAGE" > /dev/null
    # Por TCP: no primeiro boot o servidor temporário da imagem só atende o socket.
    for _ in $(seq 1 60); do docker exec "$NAME" pg_isready -q -h 127.0.0.1 -U postgres && break; sleep 0.5; done
    docker exec -i "$NAME" pg_restore --exit-on-error --no-owner -U postgres -d postgres < "$DIR/copy.dump"
    docker exec -i "$NAME" psql -XqAt -U postgres -c "$COUNTS" > "$DIR/restored"
    # shellcheck disable=SC2016
    tools sh -c 'psql -XqAt "$SOURCE" -f -' <<< "$COUNTS;" > "$DIR/source"
    [ -s "$DIR/source" ] || { echo "FAILED: the source has no tables" >&2; exit 1; }
    if ! diff "$DIR/source" "$DIR/restored"; then
      echo "FAILED: the restored copy differs (a busy database can change between the copy and the count)" >&2
      exit 1
    fi
    echo "rehearsal ok: $(wc -l < "$DIR/source" | tr -d ' ') tables came back with the same rows"
    ;;
  *) echo "ERROR: unknown mode '$MODE'" >&2; exit 2 ;;
esac
