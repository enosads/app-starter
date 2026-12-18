package api

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, time.July, 21, 19, 30, 0, 123456789, time.UTC)
	id := uuid.New()

	gotAt, gotID, err := decodeCursor(encodeCursor(at, id))
	if err != nil {
		t.Fatalf("decodeCursor: %v", err)
	}
	if !gotAt.Equal(at) {
		t.Errorf("starts_at = %v, esperado %v", gotAt, at)
	}
	if gotID != id {
		t.Errorf("id = %v, esperado %v", gotID, id)
	}
}

func TestEmptyCursorReturnsSentinel(t *testing.T) {
	at, id, err := decodeCursor("")
	if err != nil {
		t.Fatalf("cursor vazio não deveria dar erro: %v", err)
	}
	if !at.IsZero() || id != uuid.Nil {
		t.Errorf("esperava sentinela (tempo zero, uuid nulo), obtive (%v, %v)", at, id)
	}
}

func TestCorruptCursor(t *testing.T) {
	cases := map[string]string{
		"não é base64":      "!!!não-é-base64!!!",
		"sem separador":     encodeWithoutSeparator(),
		"data inválida":     encodeRaw("não-é-data|" + uuid.New().String()),
		"uuid inválido":     encodeRaw(time.Now().UTC().Format(time.RFC3339Nano) + "|não-é-uuid"),
		"partes invertidas": encodeRaw(uuid.New().String() + "|" + time.Now().UTC().Format(time.RFC3339Nano)),
	}
	for name, cursor := range cases {
		if _, _, err := decodeCursor(cursor); err == nil {
			t.Errorf("%s: deveria ter dado erro", name)
		}
	}
}

func TestClampLimit(t *testing.T) {
	cases := map[string]int32{
		"":     defaultPageLimit,
		"abc":  defaultPageLimit,
		"0":    defaultPageLimit,
		"-5":   defaultPageLimit,
		"1":    1,
		"20":   20,
		"9999": maxPageLimit,
	}
	for input, want := range cases {
		if got := clampLimit(input); got != want {
			t.Errorf("clampLimit(%q) = %d, esperado %d", input, got, want)
		}
	}
}

func encodeRaw(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }

func encodeWithoutSeparator() string { return encodeRaw("sem-separador-nenhum") }
