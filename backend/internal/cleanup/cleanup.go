// Package cleanup é o worker de exemplo: apaga as sessões, os códigos vencidos e as falhas antigas. Existe para
// mostrar a forma que todo worker daqui tem — trava consultiva, trabalho **na
// conexão da trava** e batimento de graça (ver db.WithAdvisoryLock).
package cleanup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// LockKey trava o worker entre instâncias e o identifica no monitor de saúde.
const LockKey int64 = 0x5A00_0001

type Worker struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

func NewWorker(pool *pgxpool.Pool, log *slog.Logger) *Worker {
	return &Worker{pool: pool, log: log}
}

// Start roda uma passada no boot e depois a cada `every`, até o contexto morrer.
func (w *Worker) Start(ctx context.Context, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if err := w.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				w.log.Error("session cleanup failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Run faz uma passada. Sem a trava (outra instância está nela), não faz nada.
func (w *Worker) Run(ctx context.Context) error {
	_, err := db.WithAdvisoryLock(ctx, w.pool, w.log, LockKey, func(q *sqlc.Queries) error {
		for what, purge := range map[string]func(context.Context) (int64, error){
			"sessions":            q.DeleteExpiredRefreshTokens,
			"password resets":     q.DeleteExpiredPasswordResets,
			"email confirmations": q.DeleteExpiredEmailConfirmations,
			"app crashes":         q.DeleteOldAppCrashes,
		} {
			n, err := purge(ctx)
			if err != nil {
				return fmt.Errorf("deleting expired %s: %w", what, err)
			}
			if n > 0 {
				w.log.Info("expired rows deleted", "what", what, "n", n)
			}
		}
		return nil
	})
	return err
}
