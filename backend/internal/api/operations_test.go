package api

// Regras de operação que somem numa linha de configuração. Cada uma ganha um
// teste que **lê o fonte**: nenhum teste de comportamento cairia sem elas.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/alert"
	"github.com/enosads/app-starter/backend/internal/auth"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/health"
)

type silentNotifier struct{}

func (silentNotifier) Notify(context.Context, alert.Incident) error { return nil }

func monitorWithPing(t *testing.T, pingError error) *health.Monitor {
	t.Helper()
	m := health.NewMonitor(
		silentNotifier{}, slog.New(slog.DiscardHandler),
		func() health.PoolStats { return health.PoolStats{Acquired: 1, Idle: 4, Max: 10} },
		func(context.Context) error { return pingError },
	)
	m.Sweep(context.Background())
	return m
}

func TestReadyzFollowsTheDatabase(t *testing.T) {
	for name, c := range map[string]struct {
		monitor *health.Monitor
		want    int
	}{
		"database up":   {monitorWithPing(t, nil), http.StatusOK},
		"database down": {monitorWithPing(t, errors.New("connection refused")), http.StatusServiceUnavailable},
		// Sem vigia a rota não pode inventar 503: é como ela responde em teste.
		"no monitor": {nil, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Server{log: slog.New(slog.DiscardHandler), health: c.monitor}
			out, err := s.readyz(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if out.Status != c.want {
				t.Fatalf("status = %d, want %d", out.Status, c.want)
			}
		})
	}
}

// No dia em que alguém "melhorar" o healthz para consultar o banco, uma
// oscilação do Postgres vira laço de reboot (ADR 02).
func TestHealthzDoesNotTouchTheDatabase(t *testing.T) {
	source, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	body := regexp.MustCompile(`(?s)func \(s \*Server\) healthz\(.*?\n\}`).Find(source)
	if body == nil {
		t.Fatal("could not find the healthz handler in handlers.go — if it moved, change this test with it")
	}
	for _, p := range []string{"s.q", "s.pool", "s.health", "Ping", "sqlc"} {
		if strings.Contains(string(body), p) {
			t.Errorf("healthz now uses %q: it is liveness and must not depend on the database", p)
		}
	}
}

// Com o piso em zero a máquina dorme, e os workers dormem com ela: o proxy
// enxerga tráfego de entrada, e não goroutine. Vale para os dois ambientes.
func TestMachineDoesNotSleep(t *testing.T) {
	for _, file := range []string{"../../fly.toml", "../../fly.homolog.toml"} {
		t.Run(filepath.Base(file), func(t *testing.T) {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			found := regexp.MustCompile(`(?m)^\s*min_machines_running\s*=\s*(\d+)`).FindSubmatch(source)
			if found == nil || string(found[1]) == "0" {
				t.Error("min_machines_running missing or zero: the workers sleep with the machine (ADR 02)")
			}
			if !regexp.MustCompile(`(?m)^\s*path\s*=\s*"/healthz"`).Match(source) {
				t.Error("the orchestrator check left /healthz (ADR 02)")
			}
		})
	}
}

// Com ENV=dev num host público, /v1/dev/promote concederia `admin` a quem pedir.
func TestHomologIsNotDev(t *testing.T) {
	source, err := os.ReadFile("../../fly.homolog.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\s*ENV\s*=\s*"prod"`).Match(source) {
		t.Error(`fly.homolog.toml does not declare ENV = "prod" (ADR 06)`)
	}
}

// O `Server` aqui é quase o zero-value **de propósito**: com `svc` nil, um portão
// que descesse para depois da consulta estouraria em vez de devolver 503.
func TestPasswordResetWithoutMailerRefusesBeforeTheDatabase(t *testing.T) {
	s := &Server{}
	in := &forgotPasswordInput{}
	in.Body.Email = "someone@example.com"

	_, err := s.forgotPassword(context.Background(), in)
	var se huma.StatusError
	if !errors.As(err, &se) || se.GetStatus() != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %v", err)
	}
}

// O portão só vale se alguém o ligar, e ligá-lo é uma linha que ninguém relê.
func TestPasswordResetGateIsWiredInMain(t *testing.T) {
	source, err := os.ReadFile("../../cmd/server/main.go")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`PasswordResetEnabled:\s*(.+),`).FindSubmatch(source)
	if line == nil {
		t.Fatal("main.go does not turn on PasswordResetEnabled")
	}
	if v := string(line[1]); !strings.Contains(v, "MailConfigured()") || !strings.Contains(v, `cfg.Env != "prod"`) {
		t.Errorf("the gate changed its condition: %s", v)
	}
}

type brokenMailer struct{}

func (brokenMailer) Send(context.Context, string, string, string) error {
	return errors.New("429 Too Many Requests")
}

// O `sqlc.Querier` embutido é nil de propósito: query além destas estoura.
type querierWithAccount struct{ sqlc.Querier }

func (querierWithAccount) GetUserByEmail(_ context.Context, email string) (sqlc.User, error) {
	return sqlc.User{ID: uuid.New(), Name: "Ana", Email: email}, nil
}

func (querierWithAccount) InvalidateUserPasswordResets(context.Context, uuid.UUID) error { return nil }

func (querierWithAccount) CreatePasswordReset(context.Context, sqlc.CreatePasswordResetParams) (sqlc.PasswordReset, error) {
	return sqlc.PasswordReset{}, nil
}

type querierWithoutAccount struct{ sqlc.Querier }

func (querierWithoutAccount) GetUserByEmail(context.Context, string) (sqlc.User, error) {
	return sqlc.User{}, pgx.ErrNoRows
}

// A rota responde **igual** exista ou não a conta, inclusive com o envio
// falhando. O que vaza é a diferença: 500 para quem tem conta contra 204 para
// quem não tem enumera os cadastrados, de fora e sem login.
func TestPasswordResetDoesNotRevealAccounts(t *testing.T) {
	in := &forgotPasswordInput{}
	in.Body.Email = "ana@example.com"
	log := slog.New(slog.DiscardHandler)
	for name, q := range map[string]sqlc.Querier{
		"existing account":      querierWithAccount{},
		"email with no account": querierWithoutAccount{},
	} {
		t.Run(name, func(t *testing.T) {
			svc := auth.NewService(q, nil, brokenMailer{}, log, []byte("secret"), time.Minute, time.Hour, time.Minute)
			s := &Server{svc: svc, log: log, passwordResetEnabled: true}
			if _, err := s.forgotPassword(context.Background(), in); err != nil {
				t.Fatalf("want 204, got %v", err)
			}
		})
	}
}
