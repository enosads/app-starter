package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("my-password-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("my-password-123", hash) {
		t.Error("the right password did not verify")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Error("the wrong password verified")
	}
	if VerifyPassword("my-password-123", "corrupted-hash") {
		t.Error("a corrupted hash verified")
	}
}

func TestHashesAreUnique(t *testing.T) {
	h1, _ := HashPassword("same-password")
	h2, _ := HashPassword("same-password")
	if h1 == h2 {
		t.Error("two hashes of the same password should differ (random salt)")
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	secret := []byte("test-secret")
	id := uuid.New()

	token, expiresAt, err := GenerateAccessToken(secret, id, 15*time.Minute)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}
	if remaining := time.Until(expiresAt); remaining < 14*time.Minute || remaining > 16*time.Minute {
		t.Errorf("expiration out of range: %v", remaining)
	}

	got, err := ValidateAccessToken(secret, token)
	if err != nil {
		t.Fatalf("ValidateAccessToken: %v", err)
	}
	if got != id {
		t.Errorf("subject = %v, want %v", got, id)
	}
}

func TestAccessTokenRejectsWrongSecret(t *testing.T) {
	token, _, _ := GenerateAccessToken([]byte("secret-a"), uuid.New(), time.Minute)
	if _, err := ValidateAccessToken([]byte("secret-b"), token); err == nil {
		t.Error("a token signed with another secret was accepted")
	}
}

func TestAccessTokenRejectsExpired(t *testing.T) {
	secret := []byte("secret")
	token, _, _ := GenerateAccessToken(secret, uuid.New(), -time.Minute)
	if _, err := ValidateAccessToken(secret, token); err == nil {
		t.Error("an expired token was accepted")
	}
}

func TestRefreshTokenHashStable(t *testing.T) {
	token, hash, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken: %v", err)
	}
	if len(token) < 40 {
		t.Errorf("token too short: %d chars", len(token))
	}
	if string(HashRefreshToken(token)) != string(hash) {
		t.Error("the recomputed hash differs from the generated one")
	}
}

func TestResetCodeFormat(t *testing.T) {
	code, hash, err := GenerateResetCode()
	if err != nil {
		t.Fatalf("GenerateResetCode: %v", err)
	}
	if len(code) != 6 {
		t.Errorf("the code should have 6 digits, got %q", code)
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			t.Errorf("code with a non-numeric character: %q", code)
		}
	}
	if string(HashResetCode(code)) != string(hash) {
		t.Error("the recomputed hash differs")
	}
}
