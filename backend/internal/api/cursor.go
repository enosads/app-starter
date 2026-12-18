package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Paginação por cursor keyset das listagens (docs/02-arquitetura.md §3).
//
// A chave é o par (created_at, id): a data sozinha não é única, e o id desempata
// de forma estável. O token
// é opaco para o cliente: base64url de "<RFC3339Nano>|<uuid>".

var errInvalidCursor = errors.New("cursor inválido")

func encodeCursor(t time.Time, id uuid.UUID) string {
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// maxTime é o fim de qualquer janela real — usado como sentinela superior nas
// listagens decrescentes.
var maxTime = time.Date(9999, time.December, 31, 23, 59, 59, 0, time.UTC)

// decodeCursorDesc é o espelho de decodeCursor para as listagens em ordem
// decrescente, como a de avisos.
//
// A diferença está só no cursor vazio, e ela é o detalhe que quebraria tudo em
// silêncio: a sentinela da versão crescente é o tempo zero, *menor* que
// qualquer linha, o que está certo para o predicado ">" mas faria a primeira
// página — que compara com "<" — não devolver nada.
func decodeCursorDesc(s string) (time.Time, uuid.UUID, error) {
	if s == "" {
		return maxTime, uuid.Max, nil
	}
	return decodeCursor(s)
}

// decodeCursor devolve a posição a partir da qual continuar. Cursor vazio
// devolve a sentinela (tempo zero, uuid nulo), menor que qualquer linha real.
func decodeCursor(s string) (time.Time, uuid.UUID, error) {
	if s == "" {
		return time.Time{}, uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, errInvalidCursor
	}
	at, rest, found := strings.Cut(string(raw), "|")
	if !found {
		return time.Time{}, uuid.Nil, errInvalidCursor
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}, uuid.Nil, errInvalidCursor
	}
	id, err := uuid.Parse(rest)
	if err != nil {
		return time.Time{}, uuid.Nil, errInvalidCursor
	}
	return t, id, nil
}

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

// clampLimit interpreta o parâmetro ?limit=, silenciosamente ajustando valores
// fora da faixa — paginação não é lugar de devolver erro por isso.
func clampLimit(raw string) int32 {
	if raw == "" {
		return defaultPageLimit
	}
	var n int
	if _, err := fmt.Sscanf(raw, "%d", &n); err != nil || n <= 0 {
		return defaultPageLimit
	}
	if n > maxPageLimit {
		return maxPageLimit
	}
	return int32(n)
}
