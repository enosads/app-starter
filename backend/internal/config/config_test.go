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
