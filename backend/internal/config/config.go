// Package config lê a configuração do ambiente. A regra da casa: credencial que
// falta **degrada** — o servidor sobe, avisa no log e desliga só o que dependia
// dela. É o que deixa o CI rodar o smoke sem segredo nenhum.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/enosads/app-starter/backend/internal/push"
)

type Config struct {
	Env            string // "dev" | "prod"
	Port           string
	DatabaseURL    string
	JWTSecret      []byte
	AccessTokenTTL time.Duration
	RefreshTTL     time.Duration
	ResetTTL       time.Duration
	MigrateOnStart bool
	SentryDSN      string

	ResendAPIKey string
	EmailFrom    string

	// GitHubDispatchToken liga o conserto automático do test notebook
	// (ADR 03): o erro marcado dispara um repository_dispatch em GitHubRepo, e o
	// workflow abre um PR em rascunho. Token fine-grained, só esse repositório,
	// "Contents: write".
	GitHubDispatchToken string
	GitHubRepo          string // "dono/repositório"

	// Alarme (ADR 02). Sem credencial nenhuma o incidente só vai para o log.
	PushoverToken string
	PushoverUser  string
	// AlertEmailTo é o segundo canal: dois canais independentes é o mínimo.
	AlertEmailTo string
	// AlertEnv é o rótulo que vai na frente do título.
	AlertEnv string

	// Quem responde pelo app nas páginas de privacidade e termos (ADR 13).
	OperatorName string
	ContactEmail string

	// Entrar com Google e Apple (ADR 15). Vazio = o botão não aparece no app.
	GoogleIOSClientID, GoogleWebClientID, AppleClientID string

	// Notificações push (ADR 14). Cada plataforma liga sozinha.
	APNs                  push.APNsConfig
	FCMServiceAccountJSON string

	// Mídia (Cloudflare R2). Sem credencial, o driver de desenvolvimento guarda
	// os arquivos em disco e os serve por /v1/dev/media/*.
	R2AccountID       string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2Bucket          string
	R2PublicBaseURL   string
	MediaSigningKey   []byte // assina as chaves de mídia; cai no JWTSecret quando ausente

	// PublicBaseURL é a raiz pública do servidor.
	PublicBaseURL string

	// A versão mínima de cada app (ADR 10). Vazia = nenhuma versão é recusada.
	MinIOSVersion, MinAndroidVersion string
	IOSStoreURL, AndroidStoreURL     string

	// ClientIPHeader é o cabeçalho em que o proxy da frente escreve o IP de quem
	// chama. Só o limite de tentativas usa.
	ClientIPHeader string
}

func Load() (Config, error) {
	cfg := Config{
		Env:            env("ENV", "dev"),
		Port:           env("PORT", "8080"),
		DatabaseURL:    env("DATABASE_URL", "postgres://starter:starter@localhost:5433/starter?sslmode=disable"),
		JWTSecret:      []byte(os.Getenv("JWT_SECRET")),
		AccessTokenTTL: 15 * time.Minute,
		RefreshTTL:     30 * 24 * time.Hour,
		ResetTTL:       30 * time.Minute,
		MigrateOnStart: os.Getenv("MIGRATE_ON_START") == "1",
		SentryDSN:      os.Getenv("SENTRY_DSN"),

		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
		EmailFrom:    env("EMAIL_FROM", "Starter <onboarding@resend.dev>"),

		GitHubDispatchToken: strings.TrimSpace(os.Getenv("GITHUB_DISPATCH_TOKEN")),
		GitHubRepo:          strings.TrimSpace(os.Getenv("GITHUB_REPO")),

		PushoverToken: strings.TrimSpace(os.Getenv("PUSHOVER_TOKEN")),
		PushoverUser:  strings.TrimSpace(os.Getenv("PUSHOVER_USER")),
		AlertEmailTo:  strings.TrimSpace(os.Getenv("ALERT_EMAIL_TO")),
		AlertEnv:      env("ALERT_ENV", env("ENV", "dev")),

		GoogleIOSClientID: strings.TrimSpace(os.Getenv("GOOGLE_IOS_CLIENT_ID")),
		GoogleWebClientID: strings.TrimSpace(os.Getenv("GOOGLE_WEB_CLIENT_ID")),
		AppleClientID:     strings.TrimSpace(os.Getenv("APPLE_CLIENT_ID")),

		APNs: push.APNsConfig{
			KeyP8:  strings.ReplaceAll(os.Getenv("APNS_KEY_P8"), `\n`, "\n"),
			KeyID:  strings.TrimSpace(os.Getenv("APNS_KEY_ID")),
			TeamID: strings.TrimSpace(os.Getenv("APNS_TEAM_ID")),
			Topic:  env("APNS_TOPIC", "com.example.starter"),
		},
		FCMServiceAccountJSON: os.Getenv("FCM_SERVICE_ACCOUNT_JSON"),

		OperatorName: strings.TrimSpace(os.Getenv("OPERATOR_NAME")),
		ContactEmail: strings.TrimSpace(os.Getenv("CONTACT_EMAIL")),

		R2AccountID:       os.Getenv("R2_ACCOUNT_ID"),
		R2AccessKeyID:     os.Getenv("R2_ACCESS_KEY_ID"),
		R2SecretAccessKey: os.Getenv("R2_SECRET_ACCESS_KEY"),
		R2Bucket:          os.Getenv("R2_BUCKET"),
		R2PublicBaseURL:   os.Getenv("R2_PUBLIC_BASE_URL"),
		MediaSigningKey:   []byte(os.Getenv("MEDIA_SIGNING_KEY")),

		PublicBaseURL: env("PUBLIC_BASE_URL", "http://localhost:8080"),

		MinIOSVersion:     strings.TrimSpace(os.Getenv("MIN_IOS_VERSION")),
		MinAndroidVersion: strings.TrimSpace(os.Getenv("MIN_ANDROID_VERSION")),
		IOSStoreURL:       strings.TrimSpace(os.Getenv("IOS_STORE_URL")),
		AndroidStoreURL:   strings.TrimSpace(os.Getenv("ANDROID_STORE_URL")),

		ClientIPHeader: strings.TrimSpace(os.Getenv("CLIENT_IP_HEADER")),
	}
	if len(cfg.JWTSecret) == 0 {
		if cfg.Env == "prod" {
			return cfg, errors.New("JWT_SECRET is required in production")
		}
		cfg.JWTSecret = []byte("dev-only-secret")
	}
	// Um segredo próprio para a mídia é melhor (girar um não derruba o outro),
	// mas não vale exigir configuração a mais para começar.
	if len(cfg.MediaSigningKey) == 0 {
		cfg.MediaSigningKey = cfg.JWTSecret
	}
	for name, v := range map[string]string{
		"MIN_IOS_VERSION": cfg.MinIOSVersion, "MIN_ANDROID_VERSION": cfg.MinAndroidVersion,
	} {
		// Valor torto aqui trancaria o app de todo mundo, ou de ninguém, sem aviso.
		if v != "" && !versionPattern.MatchString(v) {
			return cfg, fmt.Errorf("%s must look like 1.4.0, got %q", name, v)
		}
	}
	return cfg, nil
}

var versionPattern = regexp.MustCompile(`^\d+(\.\d+){0,2}$`)

// MediaConfigured diz se há credencial de R2 suficiente para o driver real.
func (c Config) MediaConfigured() bool {
	return c.R2AccessKeyID != "" && c.R2SecretAccessKey != "" && c.R2Bucket != ""
}

// MailConfigured diz se existe um mailer **de verdade**. Sem `RESEND_API_KEY` o
// driver é o `mail.LogMailer`, que aceita e não entrega.
func (c Config) MailConfigured() bool { return c.ResendAPIKey != "" }

func (c Config) PushoverConfigured() bool { return c.PushoverToken != "" && c.PushoverUser != "" }

// AlertConfigured diz se o alarme tem **algum** canal de verdade.
func (c Config) AlertConfigured() bool {
	return c.PushoverConfigured() || (c.AlertEmailTo != "" && c.MailConfigured())
}

// TestFixConfigured diz se o erro do notebook pode virar PR sozinho.
func (c Config) TestFixConfigured() bool { return c.GitHubDispatchToken != "" && c.GitHubRepo != "" }

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
