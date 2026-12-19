package auth

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

type brokenUsers struct {
	sqlc.Querier
	err error
}

func (b brokenUsers) LockRefreshToken(context.Context, []byte) (sqlc.RefreshToken, error) {
	return sqlc.RefreshToken{ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (b brokenUsers) GetUserByID(context.Context, uuid.UUID) (sqlc.User, error) {
	return sqlc.User{}, b.err
}

func (b brokenUsers) GetUserByEmail(context.Context, string) (sqlc.User, error) {
	return sqlc.User{}, b.err
}

// O app apaga a sessão quando a renovação responde 401. Erro de banco não pode virar
// `ErrInvalidToken`, senão uma oscilação desloga todo mundo.
func TestDatabaseDownDoesNotKillTheSession(t *testing.T) {
	down := errors.New("connection refused")
	for name, c := range map[string]struct {
		err         error
		wantInvalid bool
	}{"missing account": {pgx.ErrNoRows, true}, "database down": {down, false}} {
		t.Run(name, func(t *testing.T) {
			s := NewService(brokenUsers{err: c.err}, nil, nil, nil, slog.New(slog.DiscardHandler), nil, 0, 0, 0)
			if _, err := s.Refresh(context.Background(), "token"); errors.Is(err, ErrInvalidToken) != c.wantInvalid {
				t.Errorf("refresh: %v", err)
			}
			err := s.ResetPassword(context.Background(), "a@example.com", "123456", "long-enough")
			if errors.Is(err, ErrInvalidCode) != c.wantInvalid {
				t.Errorf("reset: %v", err)
			}
		})
	}
}
