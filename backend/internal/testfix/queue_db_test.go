package testfix

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// As consultas da fila contra o Postgres de verdade: é a SQL que decide o teto,
// o espaçamento e a passagem para erro, e um fake não a exercita. Tudo roda
// numa transação desfeita no fim, então o banco de desenvolvimento não sofre.
func TestQueueAgainstPostgres(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("no DATABASE_URL in CI: a test that skips itself proves nothing")
		}
		t.Skip("no DATABASE_URL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx) //nolint:errcheck // fim do teste
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // desfazer é o ponto
	q := sqlc.New(tx)

	// O banco de desenvolvimento pode ter marcas de verdade: a rodada de teste
	// começa de um quadro limpo (e a transação desfaz).
	if _, err := tx.Exec(ctx, "DELETE FROM test_results"); err != nil {
		t.Fatal(err)
	}
	user, err := q.CreateUser(ctx, sqlc.CreateUserParams{Name: "Test", Email: uuid.NewString() + "@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := q.CreateTestRun(ctx, sqlc.CreateTestRunParams{Name: "r", IosBuild: "1", AndroidBuild: "2", OpenedBy: &user.ID})
	if err != nil {
		t.Fatal(err)
	}
	mark := func(caseID, status string) sqlc.UpsertTestResultRow {
		t.Helper()
		m, err := q.UpsertTestResult(ctx, sqlc.UpsertTestResultParams{
			RunID: run.ID, CaseID: caseID, Platform: "ios", TesterID: user.ID,
			Status: status, Comment: "x", CaseHash: "h",
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	now := time.Now().UTC().Truncate(time.Second)
	claim := func(at time.Time, cap int32) (sqlc.ClaimNextTestFixRow, error) {
		return q.ClaimNextTestFix(ctx, sqlc.ClaimNextTestFixParams{
			Now: at, WindowSince: at.Add(-24 * time.Hour), DailyCap: cap, SpacedSince: at.Add(-Spacing),
		})
	}

	mark("a.one", "passed")
	mark("a.two", "blocked")
	if _, err := claim(now, 5); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("passed and blocked do not ask for a fix: %v", err)
	}

	// now() é o da transação, igual para todas: o desempate é o case_id, e os nomes
	// seguem a ordem do teste.
	mark("a.m3", "failed")
	mark("a.m4", "case_issue")
	got, err := claim(now, 5)
	if err != nil || got.CaseID != "a.m3" {
		t.Fatalf("the oldest one goes first: %q, %v", got.CaseID, err)
	}
	// Dentro do espaçamento nada sai, mesmo com marca pendente e cota sobrando.
	if _, err := claim(now.Add(Spacing-time.Minute), 5); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("the spacing has to hold it back: %v", err)
	}
	// Teto cheio: a marca fica pendente, não some.
	if _, err := claim(now.Add(Spacing+time.Minute), 1); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("the cap of 1 was already used: %v", err)
	}
	got, err = claim(now.Add(Spacing+time.Minute), 5)
	if err != nil || got.CaseID != "a.m4" || got.Status != "case_issue" || got.RunName != "r" {
		t.Fatalf("the second one goes after the spacing: %+v, %v", got, err)
	}
	// Passadas 24h do primeiro despacho, a janela libera.
	mark("a.m5", "failed")
	if _, err := claim(now.Add(2*Spacing+time.Hour), 2); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("two dispatches in 24h fill the cap of 2: %v", err)
	}
	if got, err = claim(now.Add(24*time.Hour+time.Minute), 2); err != nil || got.CaseID != "a.m5" {
		t.Fatalf("after 24h the quota is back: %+v, %v", got, err)
	}

	// Devolver à fila: a marca volta a ser reivindicável.
	if err := q.ReleaseTestFix(ctx, sqlc.ReleaseTestFixParams{
		RunID: run.ID, CaseID: "a.m5", Platform: "ios", TesterID: user.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if got, err = claim(now.Add(48*time.Hour), 5); err != nil || got.CaseID != "a.m5" {
		t.Fatalf("the returned mark goes out again: %+v, %v", got, err)
	}

	// Remarcar o mesmo erro com comentário melhor não abre outro pedido; voltar
	// a aprovado e errar de novo, sim.
	mark("a.m5", "failed")
	if _, err := claim(now.Add(72*time.Hour), 5); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("marking the same failure again does not repeat the fix: %v", err)
	}
	mark("a.m5", "passed")
	mark("a.m5", "failed")
	if got, err = claim(now.Add(96*time.Hour), 5); err != nil || got.CaseID != "a.m5" {
		t.Fatalf("a new transition to failed asks for a fix: %+v, %v", got, err)
	}

	// Pendente que virou aprovado antes de sair não conserta nada.
	mark("a.m6", "failed")
	mark("a.m6", "passed")
	if _, err := claim(now.Add(120*time.Hour), 5); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("the deleted request does not go out: %v", err)
	}
}
