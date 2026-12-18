package testfix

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

type fakeQueue struct {
	rows     []sqlc.ClaimNextTestFixRow
	claims   []sqlc.ClaimNextTestFixParams
	released []sqlc.ReleaseTestFixParams
}

func (f *fakeQueue) ClaimNextTestFix(_ context.Context, a sqlc.ClaimNextTestFixParams) (sqlc.ClaimNextTestFixRow, error) {
	f.claims = append(f.claims, a)
	if len(f.rows) == 0 {
		return sqlc.ClaimNextTestFixRow{}, pgx.ErrNoRows
	}
	r := f.rows[0]
	f.rows = f.rows[1:]
	return r, nil
}

func (f *fakeQueue) ReleaseTestFix(_ context.Context, a sqlc.ReleaseTestFixParams) error {
	f.released = append(f.released, a)
	return nil
}

type fakeDispatcher struct {
	err   error
	sent  []map[string]any
	event string
}

func (d *fakeDispatcher) Enabled() bool { return true }
func (d *fakeDispatcher) Dispatch(_ context.Context, ev string, p map[string]any) error {
	d.event = ev
	if d.err != nil {
		return d.err
	}
	d.sent = append(d.sent, p)
	return nil
}

func newWorker(q Queue, d *fakeDispatcher) *Worker {
	w := NewWorker(q, nil, slog.Default(), d, func(id string) (string, bool) { return "Título " + id, true })
	w.now = func() time.Time { return time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC) }
	return w
}

func TestPassSendsClaimedMarkWithTheWorkflowPayload(t *testing.T) {
	run := uuid.New()
	q := &fakeQueue{rows: []sqlc.ClaimNextTestFixRow{{
		RunID: run, CaseID: "open-gate.x", Platform: "android", Status: "failed", Comment: "quebrou",
		CaseHash: "h", RunName: "Rodada", IosBuild: "1", AndroidBuild: "7",
	}}}
	d := &fakeDispatcher{}
	n, err := newWorker(q, d).pass(context.Background(), q)
	if err != nil || n != 1 {
		t.Fatalf("pass = %d, %v; quero 1, nil", n, err)
	}
	p := d.sent[0]
	if d.event != "test-notebook-mark" || p["build"] != "7" || p["case_title"] != "Título open-gate.x" || p["run_id"] != run.String() {
		t.Errorf("payload errado: %v (evento %q)", p, d.event)
	}
	if len(p) > 10 {
		t.Errorf("o GitHub aceita 10 chaves no client_payload, tem %d", len(p))
	}
}

func TestPassAsksForTheDailyCapAndTheSpacing(t *testing.T) {
	q := &fakeQueue{}
	if _, err := newWorker(q, &fakeDispatcher{}).pass(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	c := q.claims[0]
	if c.DailyCap != 5 || !c.WindowSince.Equal(c.Now.Add(-24*time.Hour)) || !c.SpacedSince.Equal(c.Now.Add(-45*time.Minute)) {
		t.Errorf("parâmetros = %+v", c)
	}
}

func TestPassWithNothingPendingSendsNothing(t *testing.T) {
	q := &fakeQueue{}
	d := &fakeDispatcher{}
	if n, err := newWorker(q, d).pass(context.Background(), q); n != 0 || err != nil || len(d.sent) != 0 {
		t.Errorf("n=%d err=%v enviados=%d", n, err, len(d.sent))
	}
}

func TestFailedDispatchReturnsTheMarkToTheQueue(t *testing.T) {
	run, tester := uuid.New(), uuid.New()
	q := &fakeQueue{rows: []sqlc.ClaimNextTestFixRow{{RunID: run, TesterID: tester, CaseID: "a.b", Platform: "ios"}}}
	d := &fakeDispatcher{err: errors.New("422")}
	n, err := newWorker(q, d).pass(context.Background(), q)
	if err != nil || n != 0 {
		t.Fatalf("pass = %d, %v; a falha do GitHub não é erro da passada", n, err)
	}
	if len(q.released) != 1 || q.released[0].RunID != run || q.released[0].TesterID != tester || q.released[0].Platform != "ios" {
		t.Errorf("a marca não voltou à fila: %+v", q.released)
	}
}
