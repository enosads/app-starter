package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// Um provedor de mentira, com chave de verdade: é a única forma de provar que o token de outro
// app, o vencido e o mal assinado não entram.
func TestOIDCVerifier(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	reply := func(v any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	encode := base64.RawURLEncoding.EncodeToString
	mux.Handle("/.well-known/openid-configuration", reply(map[string]any{
		"issuer": server.URL, "jwks_uri": server.URL + "/keys",
		"id_token_signing_alg_values_supported": []string{"RS256"},
	}))
	mux.Handle("/keys", reply(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
		"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
	}}}))

	verifier := NewOIDCVerifier([]string{"ios-app", "", "web-app"}, nil, false)
	verifier.issuers[sqlc.AuthProviderGoogle] = server.URL

	sign := func(with *rsa.PrivateKey, change jwt.MapClaims) string {
		claims := jwt.MapClaims{
			"iss": server.URL, "aud": "ios-app", "sub": "g1", "email": "Ana@Example.com",
			"email_verified": true, "name": "Ana", "exp": time.Now().Add(time.Hour).Unix(),
		}
		for k, v := range change {
			claims[k] = v
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "k1"
		raw, err := token.SignedString(with)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	verify := func(token string) (SocialIdentity, error) {
		return verifier.Verify(context.Background(), sqlc.AuthProviderGoogle, token)
	}

	for name, c := range map[string]struct {
		change jwt.MapClaims
		email  string
	}{
		"the iPhone's client":     {nil, "ana@example.com"},
		"the other client":        {jwt.MapClaims{"aud": "web-app"}, "ana@example.com"},
		"Apple's text for true":   {jwt.MapClaims{"email_verified": "true"}, "ana@example.com"},
		"an email not guaranteed": {jwt.MapClaims{"email_verified": false}, ""},
	} {
		if got, err := verify(sign(key, c.change)); err != nil || got.Subject != "g1" || got.Email != c.email {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, token := range map[string]string{
		"another app's token":  sign(key, jwt.MapClaims{"aud": "another-app"}),
		"an empty audience":    sign(key, jwt.MapClaims{"aud": ""}),
		"an expired token":     sign(key, jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}),
		"another issuer":       sign(key, jwt.MapClaims{"iss": "https://example.com"}),
		"another key":          sign(stranger, nil),
		"the development mark": "dev:" + encode([]byte(`{"sub":"g1"}`)),
	} {
		if _, err := verify(token); !errors.Is(err, ErrSocialTokenInvalid) {
			t.Errorf("%s got %v", name, err)
		}
	}
	if _, err := verifier.Verify(context.Background(), sqlc.AuthProviderApple, sign(key, nil)); !errors.Is(err, ErrProviderOff) {
		t.Errorf("a provider nobody set up got %v", err)
	}
}
