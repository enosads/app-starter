package api

// Banco fora do ar não é sessão inválida. Confundir os dois faz o app renovar à toa e,
// na renovação, deslogar a pessoa (ADR 05).

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/auth"
	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// brokenUsers responde sempre o mesmo erro na busca de conta. O resto do Querier é
// nil: chamada que o teste não previu derruba o teste.
type brokenUsers struct {
	sqlc.Querier
	err error
}

func (b brokenUsers) GetUserByID(context.Context, uuid.UUID) (sqlc.User, error) {
	return sqlc.User{}, b.err
}

func TestDatabaseDownIsNotAnInvalidSession(t *testing.T) {
	secret := []byte("test-secret")
	token, _, err := auth.GenerateAccessToken(secret, uuid.New(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"missing account": {pgx.ErrNoRows, http.StatusUnauthorized},
		"database down":   {errors.New("connection refused"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			log := slog.New(slog.DiscardHandler)
			q := brokenUsers{err: c.err}
			s := &Server{
				q: q, log: log, sessionSecret: secret, authz: authz.NewLoader(q),
				svc: auth.NewService(q, nil, nil, nil, log, secret, time.Hour, time.Hour, time.Hour),
			}

			api := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
			api.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			s.authenticated(http.NotFoundHandler()).ServeHTTP(rec, api)
			if rec.Code != c.want {
				t.Errorf("api status = %d, want %d", rec.Code, c.want)
			}

			page := httptest.NewRequest(http.MethodGet, notebookPath, nil)
			page.AddCookie(&http.Cookie{
				Name: notebookCookie, Value: s.notebookCookieValue(uuid.New(), time.Now().Add(time.Hour)),
			})
			rec = httptest.NewRecorder()
			if _, _, ok := s.notebookActor(rec, page); ok || rec.Code != c.want {
				t.Errorf("notebook status = %d (ok %v), want %d", rec.Code, ok, c.want)
			}
		})
	}
}
