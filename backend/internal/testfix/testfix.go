// Package testfix é a fila do conserto automático do test notebook: leva ao GitHub, uma por vez, as marcas que passaram para erro ou
// "caso a revisar", respeitando o teto do dia.
//
// # Por que o teto mora aqui e não no workflow
//
// O teto estava no primeiro passo do workflow, que pulava em silêncio quando
// ele estourava: o run saía verde e a marca ficava sem conserto e sem aviso, e
// nada a mandava de novo. Aqui o teto **adia**: a marca continua pendente
// (`fix_requested_at` sem `fix_dispatched_at`) e sai quando a cota volta. O
// despacho que o GitHub recusa também volta à fila, em vez de ir só ao log.
//
// # O que decide quem sai
//
// A consulta ClaimNextTestFix (queries/test_notebook.sql). Ela confere o teto,
// o espaçamento e marca a marca como despachada numa instrução só — a mesma
// ideia do lembrete de evento. Quem executa o agente continua sendo o runner do
// GitHub: o comentário de quem testa é entrada não confiável, e não roda na
// máquina que guarda os segredos de produção.
package testfix

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/ghdispatch"
)

// LockKey trava o worker entre instâncias e o expõe ao monitor de saúde (ADR 02).
const LockKey int64 = 0x5A00_0072

const (
	// DailyCap é o teto de despachos nas últimas 24h.
	DailyCap = 5
	// Spacing é o intervalo mínimo entre dois despachos. O workflow tem um
	// grupo de concorrência sem cancelamento, que guarda **um** run na fila: um
	// terceiro pedido, com o primeiro ainda rodando, substituiria o segundo. O
	// valor é o `timeout-minutes` do workflow.
	Spacing = 45 * time.Minute
)

// Queue é o que o worker pede ao banco.
type Queue interface {
	ClaimNextTestFix(ctx context.Context, arg sqlc.ClaimNextTestFixParams) (sqlc.ClaimNextTestFixRow, error)
	ReleaseTestFix(ctx context.Context, arg sqlc.ReleaseTestFixParams) error
}

// Worker é o laço da fila.
type Worker struct {
	q          Queue
	pool       *pgxpool.Pool
	log        *slog.Logger
	dispatcher ghdispatch.Dispatcher
	caseTitle  func(id string) (string, bool)
	now        func() time.Time
}

// NewWorker monta o worker. `pool` nulo é o modo de teste: a passada roda no
// Queue dado, sem trava. `caseTitle` devolve o título do caso no catálogo.
func NewWorker(q Queue, pool *pgxpool.Pool, log *slog.Logger, d ghdispatch.Dispatcher,
	caseTitle func(string) (string, bool),
) *Worker {
	return &Worker{q: q, pool: pool, log: log, dispatcher: d, caseTitle: caseTitle, now: time.Now}
}

// Start roda uma passada no boot e depois a cada `every`, até o contexto morrer.
func (w *Worker) Start(ctx context.Context, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if _, err := w.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				w.log.Error("the notebook auto-fix queue failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Run faz uma passada e devolve quantas marcas foram despachadas.
func (w *Worker) Run(ctx context.Context) (int, error) {
	if w.pool == nil {
		return w.pass(ctx, w.q)
	}
	// O trabalho roda **na conexão da trava** (ver db.WithAdvisoryLock).
	sent := 0
	ok, err := db.WithAdvisoryLock(ctx, w.pool, w.log, LockKey, func(q *sqlc.Queries) error {
		var err error
		sent, err = w.pass(ctx, q)
		return err
	})
	if err != nil || !ok {
		return 0, err
	}
	return sent, nil
}

func (w *Worker) pass(ctx context.Context, q Queue) (int, error) {
	sent := 0
	// A consulta já limita pelo teto e pelo espaçamento, então o laço acaba
	// sozinho: no uso normal sai uma marca por passada.
	for {
		now := w.now()
		row, err := q.ClaimNextTestFix(ctx, sqlc.ClaimNextTestFixParams{
			Now: now, WindowSince: now.Add(-24 * time.Hour), DailyCap: DailyCap,
			SpacedSince: now.Add(-Spacing),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return sent, nil
		}
		if err != nil {
			return sent, fmt.Errorf("claiming mark: %w", err)
		}
		if err := w.dispatcher.Dispatch(ctx, ghdispatch.EventTestMark, w.payload(row)); err != nil {
			// Volta à fila: a próxima passada tenta de novo.
			w.log.Warn("the notebook dispatch to GitHub failed; the mark goes back to the queue",
				"case", row.CaseID, "error", err)
			if rerr := q.ReleaseTestFix(ctx, sqlc.ReleaseTestFixParams{
				RunID: row.RunID, CaseID: row.CaseID, Platform: row.Platform, TesterID: row.TesterID,
			}); rerr != nil {
				return sent, fmt.Errorf("returning mark to the queue: %w", rerr)
			}
			return sent, nil
		}
		sent++
	}
}

func (w *Worker) payload(r sqlc.ClaimNextTestFixRow) map[string]any {
	build := r.IosBuild
	if r.Platform == "android" {
		build = r.AndroidBuild
	}
	title, _ := w.caseTitle(r.CaseID)
	photos := r.PhotoUrls
	if photos == nil {
		photos = []string{}
	}
	return map[string]any{
		"run_id": r.RunID.String(), "run_name": r.RunName, "case_id": r.CaseID, "case_title": title,
		"status": r.Status, "platform": r.Platform, "build": build, "comment": r.Comment,
		"photo_urls": photos, "case_hash": r.CaseHash,
	}
}
