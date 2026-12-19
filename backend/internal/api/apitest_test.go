package api_test

// A API inteira num teste de Go: o router de verdade, com Postgres de verdade, num banco
// só deste teste. É aqui que mora a regra de cada rota. O `scripts/smoke.sh` fica com os
// fluxos principais, contra o servidor de pé.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/api"
	"github.com/enosads/app-starter/backend/internal/auth"
	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/dbtest"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/i18n"
	"github.com/enosads/app-starter/backend/internal/media"
	"github.com/enosads/app-starter/backend/internal/push"
)

const testPassword = "test-password-123"

// O tradutor é um só para o processo, e os testes rodam ao mesmo tempo: por isso ele se troca
// aqui. Só quem pede `pt-BR` recebe estas palavras.
func TestMain(m *testing.M) {
	translator, err := i18n.New(map[string]map[string]string{"pt-BR": {
		"wrong email or password":    "FROM THE RULE",
		"the data sent is invalid":   "FROM HUMA",
		"invalid or expired session": "FROM THE MIDDLEWARE",
	}})
	if err != nil {
		panic(err)
	}
	i18n.Default = translator
	os.Exit(m.Run())
}

type testAPI struct {
	t    *testing.T
	url  string
	pool *pgxpool.Pool
	mail *outbox

	push   *push.Service
	phones *phones
}

func newAPI(t *testing.T) testAPI {
	t.Helper()
	// Cada teste tem o próprio banco, então rodam todos ao mesmo tempo.
	t.Parallel()
	pool, err := db.NewPool(context.Background(), dbtest.Migrated(t, db.Migrate))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := slog.New(slog.DiscardHandler)
	secret := []byte("test-secret")
	queries := sqlc.New(pool)
	mailer := &outbox{}
	devices := &phones{}
	pushes := push.New(pool, log, map[string]push.Sender{push.IOS: devices, push.Android: devices})
	server := httptest.NewServer(api.NewServer(api.Deps{
		Auth:    auth.NewService(queries, pool, mailer, auth.NewOIDCVerifier(nil, nil, true), log, secret, time.Hour, time.Hour, time.Hour),
		Queries: queries, Pool: pool, Log: log, Mailer: mailer,
		Media: media.NewDev("http://media.test", secret), MediaEnabled: true,
		RelaxLimits: true, EmailCodesEnabled: true, SessionSecret: secret, Push: pushes,
	}).Router())
	t.Cleanup(server.Close)
	return testAPI{t: t, url: server.URL, pool: pool, mail: mailer, push: pushes, phones: devices}
}

// outbox guarda o que a API mandou por e-mail, e falha quando `broken`.
type outbox struct {
	mu     sync.Mutex
	bodies []string
	broken bool
}

func (o *outbox) Send(_ context.Context, _, _, body string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.broken {
		return errors.New("mail is down")
	}
	o.bodies = append(o.bodies, body)
	return nil
}

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

// code tira o código do último e-mail.
func (o *outbox) code(t *testing.T) string {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.bodies) == 0 {
		t.Fatal("no email was sent")
	}
	return sixDigits.FindString(o.bodies[len(o.bodies)-1])
}

type reply struct {
	status int
	body   []byte
}

// call manda `body` como JSON, com o token se houver.
func (a testAPI) call(method, path string, body any, token string) reply {
	a.t.Helper()
	return a.callIn("", method, path, body, token)
}

func (a testAPI) callIn(language, method, path string, body any, token string) reply {
	a.t.Helper()
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		payload = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(context.Background(), method, a.url+path, payload)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if language != "" {
		req.Header.Set("Accept-Language", language)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return reply{status: res.StatusCode, body: raw}
}

// want chama e cobra o status. O corpo entra na mensagem: é ele que diz o motivo.
func (a testAPI) want(status int, method, path string, body any, token string) reply {
	a.t.Helper()
	r := a.call(method, path, body, token)
	if r.status != status {
		a.t.Errorf("%s %s = %d, want %d\n%s", method, path, r.status, status, r.body)
	}
	return r
}

func decode[T any](t *testing.T, r reply) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Fatalf("unreadable body (%d): %v\n%s", r.status, err, r.body)
	}
	return v
}

type obj map[string]any

type session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	User         struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
}

// signUp cria a conta e concede as permissões direto no banco: a rota que promove só
// existe em desenvolvimento.
func (a testAPI) signUp(name string, roles ...string) session {
	a.t.Helper()
	s := decode[session](a.t, a.want(http.StatusCreated, "POST", "/v1/auth/register",
		obj{"name": name, "email": name + "@example.com", "password": testPassword}, ""))
	for _, role := range roles {
		if _, err := a.pool.Exec(context.Background(),
			"insert into user_roles (user_id, role) values ($1, $2)", s.User.ID, role); err != nil {
			a.t.Fatal(err)
		}
	}
	return s
}
