package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/enosads/app-starter/backend/internal/alert"
	"github.com/enosads/app-starter/backend/internal/api"
	"github.com/enosads/app-starter/backend/internal/auth"
	"github.com/enosads/app-starter/backend/internal/cleanup"
	"github.com/enosads/app-starter/backend/internal/config"
	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/ghdispatch"
	"github.com/enosads/app-starter/backend/internal/health"
	"github.com/enosads/app-starter/backend/internal/mail"
	"github.com/enosads/app-starter/backend/internal/media"
	"github.com/enosads/app-starter/backend/internal/testfix"
	"github.com/enosads/app-starter/backend/testnotebook"
)

// version é o build. No deploy o Dockerfile grava aqui o SHA do commit.
var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuração inválida", "err", err)
		os.Exit(1)
	}
	if err := run(cfg); err != nil {
		slog.Error("o servidor não subiu", "err", err)
		os.Exit(1)
	}
}

func run(cfg config.Config) error {
	var log *slog.Logger
	if cfg.Env == "prod" {
		log = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	} else {
		log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	slog.SetDefault(log)

	if cfg.SentryDSN != "" {
		if err := sentry.Init(sentry.ClientOptions{
			Dsn: cfg.SentryDSN, Environment: cfg.Env, Release: version,
		}); err != nil {
			log.Warn("sentry não inicializou", "err", err)
		}
		defer sentry.Flush(2 * time.Second)
	}

	if cfg.MigrateOnStart {
		log.Info("aplicando migrations")
		if err := db.Migrate(cfg.DatabaseURL); err != nil {
			return err
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	pool, err := db.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	var mailer mail.Mailer = mail.LogMailer{Log: log}
	if cfg.MailConfigured() {
		mailer = mail.NewResend(cfg.ResendAPIKey, cfg.EmailFrom)
	} else if cfg.Env == "prod" {
		log.Warn("RESEND_API_KEY ausente em prod: a redefinição de senha responde 503")
	}

	// O alarme (ADR 02). A ordem dos canais é a da urgência; o log é o último
	// recurso, porque nunca depende de credencial.
	//
	// O e-mail exige o mailer **de verdade**: um canal que só escreve no log não
	// é segundo canal, é a mesma linha contada duas vezes.
	var channels []alert.Notifier
	if cfg.PushoverConfigured() {
		channels = append(channels, alert.NewPushover(cfg.PushoverToken, cfg.PushoverUser, cfg.AlertEnv))
	}
	if cfg.AlertEmailTo != "" && cfg.MailConfigured() {
		channels = append(channels, alert.MailNotifier{Mailer: mailer, To: cfg.AlertEmailTo, Env: cfg.AlertEnv})
	}
	channels = append(channels, alert.LogNotifier{Log: log})
	if cfg.Env == "prod" && !cfg.AlertConfigured() {
		log.Warn("sem PUSHOVER_TOKEN/PUSHOVER_USER nem ALERT_EMAIL_TO: em prod o incidente só vai para o log")
	}
	notifier := alert.NewThrottled(alert.MultiNotifier{Channels: channels, Log: log}, alert.DefaultCooldown)

	// O vigia de dentro do processo. `Stat` lê contador em memória e `Ping`
	// empresta e devolve na hora: diagnosticar pool saturado segurando conexão
	// seria ficar preso no próprio sintoma.
	mon := health.NewMonitor(notifier, log, func() health.PoolStats {
		s := pool.Stat()
		return health.PoolStats{Acquired: s.AcquiredConns(), Idle: s.IdleConns(), Max: s.MaxConns()}
	}, pool.Ping)
	// É disso que o gate do deploy vive: "200" sozinho pode ser a máquina antiga.
	mon.Version = version
	mon.Machine = os.Getenv("FLY_MACHINE_ID")
	mon.Schema = func(ctx context.Context) (uint, error) { return db.CheckSchema(ctx, pool) }

	// Daqui para baixo, todo `log.Error` do backend é candidato a incidente.
	log = slog.New(health.NewEscalator(log.Handler(), mon))
	slog.SetDefault(log)

	queries := sqlc.New(pool)

	// Os workers. O batimento entra pelo `WithAdvisoryLock`, então worker novo
	// ganha vigilância de graça. **Só registre no monitor o que de fato sobe**:
	// vigiar quem nunca vai bater põe o `/readyz` em 503 permanente.
	db.OnLockDone = mon.Beat
	mon.RegisterWorker(cleanup.LockKey, "limpeza de sessões", 3*time.Hour)
	cleanup.NewWorker(pool, log).Start(ctx, time.Hour)

	if catalog, err := testnotebook.Load(); !cfg.TestFixConfigured() {
		log.Info("sem GITHUB_DISPATCH_TOKEN e GITHUB_REPO: o conserto automático do caderno está desligado")
	} else if err != nil {
		log.Error("catálogo do caderno não carregou: o conserto automático fica desligado", "err", err)
	} else {
		testfix.NewWorker(queries, pool, log,
			ghdispatch.GitHub{Repo: cfg.GitHubRepo, Token: cfg.GitHubDispatchToken},
			func(id string) (string, bool) {
				k, ok := catalog.Case(id)
				return k.Title, ok
			}).Start(ctx, 5*time.Minute)
		mon.RegisterWorker(testfix.LockKey, "fila do conserto do caderno", 20*time.Minute)
	}
	mon.Start(ctx)

	// Faltar R2 em produção avisa, mas não impede o boot: só o envio de foto cai.
	var storage media.Storage
	mediaEnabled := true
	if cfg.MediaConfigured() {
		storage, err = media.NewR2(cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretAccessKey,
			cfg.R2Bucket, cfg.R2PublicBaseURL, cfg.MediaSigningKey)
		if err != nil {
			return err
		}
	} else {
		if cfg.Env == "prod" {
			log.Warn("R2_* ausente em prod: o envio de fotos responde 503")
			mediaEnabled = false
		}
		storage = media.NewDev(cfg.PublicBaseURL, cfg.MediaSigningKey)
	}

	devMode := cfg.Env != "prod"
	if devMode {
		log.Warn("modo de desenvolvimento: rate limit relaxado e rotas /v1/dev/* expostas — nunca use em produção",
			"env", cfg.Env)
	}

	server := api.NewServer(api.Deps{
		Auth: auth.NewService(queries, mailer, log, cfg.JWTSecret,
			cfg.AccessTokenTTL, cfg.RefreshTTL, cfg.ResetTTL),
		Queries:      queries,
		Pool:         pool,
		Log:          log,
		Media:        storage,
		MediaEnabled: mediaEnabled,
		RelaxLimits:  devMode,
		DevRoutes:    devMode,
		// Em dev o `LogMailer` entrega o código no terminal; em produção, sem
		// mailer de verdade, a rota recusa em vez de escrever o código no log.
		PasswordResetEnabled: cfg.MailConfigured() || cfg.Env != "prod",
		Mailer:               mailer,
		MailEnabled:          cfg.MailConfigured(),
		PublicBaseURL:        cfg.PublicBaseURL,
		SessionSecret:        cfg.JWTSecret,
		Health:               mon,
	})
	// A hora em que cada declaração de reteste chegou (ADR 03). Falhar não
	// derruba a subida: o caderno só deixa de saber o que pedir de novo.
	if err := server.RecordTestDeclarations(ctx); err != nil {
		log.Warn("declarações de reteste do caderno não gravaram", "erro", err)
	}

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	failed := make(chan error, 1)
	go func() {
		log.Info("servidor no ar", "port", cfg.Port, "env", cfg.Env, "version", version)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("desligando...")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	return httpServer.Shutdown(shutdownCtx)
}
