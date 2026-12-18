package config

import "testing"

// Subir em produção com o segredo de desenvolvimento seria sessão forjável por
// quem leu o repositório.
func TestProductionRequiresJWTSecret(t *testing.T) {
	t.Setenv("ENV", "prod")
	t.Setenv("JWT_SECRET", "")
	if _, err := Load(); err == nil {
		t.Fatal("subiu em prod sem JWT_SECRET")
	}
	t.Setenv("JWT_SECRET", "um-segredo")
	if _, err := Load(); err != nil {
		t.Fatalf("com o segredo devia subir: %v", err)
	}
}

// O segundo canal do alarme só conta se houver quem entregue o e-mail.
func TestAlertNeedsARealChannel(t *testing.T) {
	if (Config{AlertEmailTo: "x@example.com"}).AlertConfigured() {
		t.Error("destinatário sem mailer contou como canal")
	}
	if !(Config{AlertEmailTo: "x@example.com", ResendAPIKey: "k"}).AlertConfigured() {
		t.Error("destinatário com mailer devia contar")
	}
}
