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
		t.Errorf("starts_at = %v, want %v", gotAt, at)
	}
	if gotID != id {
		t.Errorf("id = %v, want %v", gotID, id)
	}
}

func TestEmptyCursorReturnsSentinel(t *testing.T) {
	at, id, err := decodeCursor("")
	if err != nil {
		t.Fatalf("an empty cursor should not return an error: %v", err)
	}
	if !at.IsZero() || id != uuid.Nil {
		t.Errorf("want the sentinel (zero time, nil uuid), got (%v, %v)", at, id)
	}
}

func TestCorruptCursor(t *testing.T) {
	cases := map[string]string{
		"not base64":    "!!!not-base64!!!",
		"no separator":  encodeWithoutSeparator(),
		"invalid date":  encodeRaw("not-a-date|" + uuid.New().String()),
		"invalid uuid":  encodeRaw(time.Now().UTC().Format(time.RFC3339Nano) + "|not-a-uuid"),
		"swapped parts": encodeRaw(uuid.New().String() + "|" + time.Now().UTC().Format(time.RFC3339Nano)),
	}
	for name, cursor := range cases {
		if _, _, err := decodeCursor(cursor); err == nil {
			t.Errorf("%s: should have returned an error", name)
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
			t.Errorf("clampLimit(%q) = %d, want %d", input, got, want)
		}
	}
}

func encodeRaw(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }

func encodeWithoutSeparator() string { return encodeRaw("no-separator-at-all") }
