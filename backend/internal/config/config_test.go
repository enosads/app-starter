package config

import "testing"

// Subir em produção com o segredo de desenvolvimento seria sessão forjável por
// quem leu o repositório.
func TestProductionRequiresJWTSecret(t *testing.T) {
	t.Setenv("ENV", "prod")
	t.Setenv("JWT_SECRET", "")
	if _, err := Load(); err == nil {
		t.Fatal("started in prod without JWT_SECRET")
	}
	t.Setenv("JWT_SECRET", "some-secret")
	if _, err := Load(); err != nil {
		t.Fatalf("with the secret it should start: %v", err)
	}
}

// O segundo canal do alarme só conta se houver quem entregue o e-mail.
func TestAlertNeedsARealChannel(t *testing.T) {
	if (Config{AlertEmailTo: "x@example.com"}).AlertConfigured() {
		t.Error("a recipient without a mailer counted as a channel")
	}
	if !(Config{AlertEmailTo: "x@example.com", ResendAPIKey: "k"}).AlertConfigured() {
		t.Error("a recipient with a mailer should count")
	}
}

// Valor torto trancaria o app de todo mundo, ou de ninguém. O servidor prefere não subir.
func TestMinimumVersionMustBeAVersion(t *testing.T) {
	for value, ok := range map[string]bool{"": true, "1.4.0": true, "2": true, "v1.4": false, "latest": false} {
		t.Setenv("MIN_IOS_VERSION", value)
		if _, err := Load(); (err == nil) != ok {
			t.Errorf("MIN_IOS_VERSION=%q: %v", value, err)
		}
	}
}
