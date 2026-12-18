package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("minha-senha-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("minha-senha-123", hash) {
		t.Error("senha correta não verificou")
	}
	if VerifyPassword("senha-errada", hash) {
		t.Error("senha errada verificou")
	}
	if VerifyPassword("minha-senha-123", "hash-corrompido") {
		t.Error("hash corrompido verificou")
	}
}

func TestHashesAreUnique(t *testing.T) {
	h1, _ := HashPassword("mesma-senha")
	h2, _ := HashPassword("mesma-senha")
	if h1 == h2 {
		t.Error("dois hashes da mesma senha deveriam diferir (salt aleatório)")
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	secret := []byte("segredo-de-teste")
	id := uuid.New()

	token, expiresAt, err := GenerateAccessToken(secret, id, 15*time.Minute)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}
	if remaining := time.Until(expiresAt); remaining < 14*time.Minute || remaining > 16*time.Minute {
		t.Errorf("expiração fora do esperado: %v", remaining)
	}

	got, err := ValidateAccessToken(secret, token)
	if err != nil {
		t.Fatalf("ValidateAccessToken: %v", err)
	}
	if got != id {
		t.Errorf("subject = %v, esperado %v", got, id)
	}
}

func TestAccessTokenRejectsWrongSecret(t *testing.T) {
	token, _, _ := GenerateAccessToken([]byte("segredo-a"), uuid.New(), time.Minute)
	if _, err := ValidateAccessToken([]byte("segredo-b"), token); err == nil {
		t.Error("token assinado com outro segredo foi aceito")
	}
}

func TestAccessTokenRejectsExpired(t *testing.T) {
	secret := []byte("segredo")
	token, _, _ := GenerateAccessToken(secret, uuid.New(), -time.Minute)
	if _, err := ValidateAccessToken(secret, token); err == nil {
		t.Error("token expirado foi aceito")
	}
}

func TestRefreshTokenHashStable(t *testing.T) {
	token, hash, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken: %v", err)
	}
	if len(token) < 40 {
		t.Errorf("token muito curto: %d chars", len(token))
	}
	if string(HashRefreshToken(token)) != string(hash) {
		t.Error("hash recalculado difere do hash gerado")
	}
}

func TestResetCodeFormat(t *testing.T) {
	code, hash, err := GenerateResetCode()
	if err != nil {
		t.Fatalf("GenerateResetCode: %v", err)
	}
	if len(code) != 6 {
		t.Errorf("código deveria ter 6 dígitos, veio %q", code)
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			t.Errorf("código com caractere não numérico: %q", code)
		}
	}
	if string(HashResetCode(code)) != string(hash) {
		t.Error("hash recalculado difere")
	}
}
