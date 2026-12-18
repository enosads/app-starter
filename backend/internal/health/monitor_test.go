package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/enosads/app-starter/backend/internal/alert"
	"github.com/enosads/app-starter/backend/internal/health"
)

// Uma chave de trava qualquer, no formato das de verdade. O monitor não sabe
// que worker é esse — ele vigia por chave, e é essa indiferença que faz worker
// novo ganhar vigilância de graça.
const workerKey int64 = 0x5A00_0044

type spy struct {
	mu       sync.Mutex
	received []alert.Incident
}

func (e *spy) Notify(_ context.Context, in alert.Incident) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.received = append(e.received, in)
	return nil
}

func (e *spy) find(key string) *alert.Incident {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.received {
		if e.received[i].Key == key && !e.received[i].Resolved {
			return &e.received[i]
		}
	}
	return nil
}

func (e *spy) hasResolved(key string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, in := range e.received {
		if in.Key == key && in.Resolved {
			return true
		}
	}
	return false
}

func (e *spy) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.received)
}

// monta um vigia com relógio na mão e ponteiros para mexer no que ele vê.
func build(t *testing.T) (*health.Monitor, *spy, *time.Time, *health.PoolStats, *error) {
	t.Helper()
	e := &spy{}
	clock := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	stats := health.PoolStats{Acquired: 2, Idle: 2, Max: 16}
	var pingError error

	m := health.NewMonitor(
		e,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		func() health.PoolStats { return stats },
		func(context.Context) error { return pingError },
	)
	m.Now = func() time.Time { return clock }
	// Uma passada limpa no instante zero, que é o que o `Start` faz no boot: é
	// dela que sai o marco a partir do qual o silêncio de um worker conta.
	m.Sweep(context.Background())
	return m, e, &clock, &stats, &pingError
}

// TestLateBeatBecomesIncident é a rede que faltava num projeto anterior.
//
// Os quatro workers travaram dentro do `Acquire` e nunca mais voltaram. Nada no
// processo percebeu, porque nada estava contando o tempo desde a última volta.
func TestLateBeatBecomesIncident(t *testing.T) {
	m, e, clock, _, _ := build(t)
	m.RegisterWorker(workerKey, "sample worker", 3*time.Minute)

	m.Beat(workerKey, nil)
	*clock = clock.Add(time.Minute)
	m.Sweep(context.Background())
	if in := e.find("worker.silent.0x5a000044"); in != nil {
		t.Fatalf("a worker that beat a minute ago is not late, and it alerted anyway: %+v", in)
	}

	*clock = clock.Add(5 * time.Minute)
	m.Sweep(context.Background())
	in := e.find("worker.silent.0x5a000044")
	if in == nil {
		t.Fatal("a worker silent for six minutes, with a three-minute tolerance, and no incident")
	}
	if in.Severity != alert.Critical {
		t.Errorf("a silent worker is critical, got %v", in.Severity)
	}
	if !strings.Contains(in.Title, "sample worker") {
		t.Errorf("the alert has to say which worker: %q", in.Title)
	}

	// E quando ele volta, o alarme volta atrás.
	m.Beat(workerKey, nil)
	m.Sweep(context.Background())
	if !e.hasResolved("worker.silent.0x5a000044") {
		t.Error("the worker is beating again and nobody was told")
	}
}

// TestSaturatedPoolOnlyAlarmsWhenSustained — pico não é impasse.
//
// Um pico de tráfego enche o pool por um instante e desafoga. Um impasse
// o enche para sempre. Sem a janela, o alarme tocaria no primeiro
// domingo de manhã e seria desligado antes do primeiro incidente de verdade.
func TestSaturatedPoolOnlyAlarmsWhenSustained(t *testing.T) {
	m, e, _, stats, _ := build(t)

	stats.Acquired = 16 // cheio
	m.Sweep(context.Background())
	m.Sweep(context.Background())
	if in := e.find("pool.saturated"); in != nil {
		t.Fatalf("two full readings are still a spike, and it already alerted: %+v", in)
	}

	m.Sweep(context.Background())
	if e.find("pool.saturated") == nil {
		t.Fatal("three full readings in a row is the deadlock, and it did not alert")
	}

	stats.Acquired = 2
	m.Sweep(context.Background())
	if !e.hasResolved("pool.saturated") {
		t.Error("the pool has room again and nobody was told")
	}
}

// TestUnsustainedSpikeDoesNotAlarm — a janela tem de zerar, senão três picos
// separados por horas viram um impasse imaginário.
func TestUnsustainedSpikeDoesNotAlarm(t *testing.T) {
	m, e, _, stats, _ := build(t)
	for i := 0; i < 6; i++ {
		if i%2 == 0 {
			stats.Acquired = 16
		} else {
			stats.Acquired = 3
		}
		m.Sweep(context.Background())
	}
	if in := e.find("pool.saturated"); in != nil {
		t.Errorf("alternating spikes are not sustained saturation: %+v", in)
	}
}

// TestBancoForaEhGrave — a pergunta que o `/healthz` nunca fez.
func TestDBDownIsCritical(t *testing.T) {
	m, e, _, _, pingError := build(t)

	m.Sweep(context.Background())
	if e.find("db.fora") != nil {
		t.Fatal("database up and it alerted")
	}

	*pingError = errors.New("context deadline exceeded")
	m.Sweep(context.Background())
	in := e.find("db.fora")
	if in == nil {
		t.Fatal("ping failed and no incident went out")
	}
	if in.Severity != alert.Critical {
		t.Errorf("database down is critical, got %v", in.Severity)
	}
	if r := m.Snapshot(); r.Ready() || r.Status != "down" {
		t.Errorf("with the database down the snapshot is 'down' and not ready, got %+v", r)
	}

	*pingError = nil
	m.Sweep(context.Background())
	if !e.hasResolved("db.fora") {
		t.Error("the database is back and nobody was told")
	}
}

// TestLogErrorBecomesIncident — a rede larga.
//
// O que ela cobre é o que ninguém lembrou de instrumentar: todo `log.Error` que
// já existe no backend, e todo que for escrito depois. O `recoverPanic` entra
// por aqui.
func TestLogErrorBecomesIncident(t *testing.T) {
	m, e, _, _, _ := build(t)
	log := slog.New(health.NewEscalator(slog.NewTextHandler(io.Discard, nil), m))

	log.Info("this is routine")
	log.Warn("this is annoying, not an incident")
	m.Sweep(context.Background())
	if e.count() != 0 {
		t.Fatalf("info and warn are not incidents, and %d went out", e.count())
	}

	log.Error("panic in the request", "path", "/v1/events")
	m.Sweep(context.Background())
	if e.find("log.error.panic in the request") == nil {
		t.Fatal("a log.Error did not become an incident — the safety net is not up")
	}
}

// TestDerivedLoggerDoesNotEscapeTheNet — os workers usam `log.With(...)`, e um
// `WithAttrs` que devolvesse o handler de baixo tiraria justamente eles da rede,
// em silêncio.
func TestDerivedLoggerDoesNotEscapeTheNet(t *testing.T) {
	m, e, _, _, _ := build(t)
	base := slog.New(health.NewEscalator(slog.NewTextHandler(io.Discard, nil), m))

	base.With("worker", "reminder").WithGroup("g").Error("pass failed")
	m.Sweep(context.Background())
	if e.find("log.error.pass failed") == nil {
		t.Error("a logger derived with With/WithGroup escaped the escalation")
	}
}

// TestRepeatedErrorsAreAggregated — uma falha por segundo não pode virar uma
// enxurrada de pushes.
func TestRepeatedErrorsAreAggregated(t *testing.T) {
	m, e, _, _, _ := build(t)
	log := slog.New(health.NewEscalator(slog.NewTextHandler(io.Discard, nil), m))

	for i := 0; i < 20; i++ {
		log.Error("query failed")
	}
	m.Sweep(context.Background())
	if e.count() != 1 {
		t.Fatalf("twenty identical errors in one pass should go out as 1 incident, got %d", e.count())
	}
	if in := e.find("log.error.query failed"); in == nil || !strings.Contains(in.Body, "20 times") {
		t.Errorf("the count has to appear in the body: %+v", in)
	}
}

// TestOnly5xxAlarms — 404 é alguém digitando errado e 401 é sessão vencida.
// Contá-los faria o alarme tocar por uso normal, e alarme que toca por uso
// normal é desligado na primeira semana.
func TestOnly5xxAlarms(t *testing.T) {
	m, e, _, _, _ := build(t)

	for i := 0; i < 50; i++ {
		m.CountResponse(404)
		m.CountResponse(401)
		m.CountResponse(422)
		m.CountResponse(200)
	}
	m.Sweep(context.Background())
	if in := e.find("http.5xx"); in != nil {
		t.Fatalf("two hundred client responses are not an incident: %+v", in)
	}

	for i := 0; i < 5; i++ {
		m.CountResponse(500)
	}
	m.Sweep(context.Background())
	if e.find("http.5xx") == nil {
		t.Error("five 5xx in the window and no incident")
	}
}

// TestWindowOf5xxForgets — cinco erros espalhados por um dia não são um surto.
func TestWindowOf5xxForgets(t *testing.T) {
	m, e, clock, _, _ := build(t)
	for i := 0; i < 5; i++ {
		m.CountResponse(500)
		*clock = clock.Add(2 * time.Minute)
		m.Sweep(context.Background())
	}
	if in := e.find("http.5xx"); in != nil {
		t.Errorf("errors spread over ten minutes are not a burst: %+v", in)
	}
}

// TestWorkerIsNotBornLate — no primeiro minuto de vida do processo ninguém
// bateu ainda, e isso não é incidente.
func TestWorkerIsNotBornLate(t *testing.T) {
	m, e, clock, _, _ := build(t)
	m.RegisterWorker(0x5A00_0015, "session cleanup", 7*time.Hour)

	*clock = clock.Add(time.Minute)
	m.Sweep(context.Background())
	if e.count() != 0 {
		t.Fatalf("a newborn worker alerted: %d incidents", e.count())
	}

	r := m.Snapshot()
	if len(r.Workers) != 1 || r.Workers[0].Late {
		t.Errorf("the snapshot marked a newborn worker as late: %+v", r.Workers)
	}
	if !r.Ready() {
		t.Errorf("a healthy process has to be ready: %+v", r)
	}
}

// TestSilentWorkerLeavesProcessDegraded — um app que responde sem fazer o
// trabalho é a meia-falha que passa meses sem ninguém notar.
func TestSilentWorkerLeavesProcessDegraded(t *testing.T) {
	m, _, clock, _, _ := build(t)
	m.RegisterWorker(workerKey, "sample worker", time.Minute)

	*clock = clock.Add(10 * time.Minute)
	m.Sweep(context.Background())

	r := m.Snapshot()
	if r.Status != "degraded" {
		t.Errorf("a silent worker should leave the snapshot degraded, got %q", r.Status)
	}
	if r.Ready() {
		t.Error("degraded is not ready: pushes do not go out and reminders do not arrive")
	}
}

// O boot é a única mensagem que o vigia manda sem haver problema nenhum — e por
// isso é a única que não pode deixar rastro. Um `/readyz` que lista
// "process.boot" em aberto desde domingo ensina a ignorar a lista inteira.
func TestBootDoesNotStayOpen(t *testing.T) {
	m, e, _, _, _ := build(t)

	ctx, cancel := context.WithCancel(context.Background())
	m.Start(ctx)
	defer cancel()

	// O `Start` avisa numa goroutine; espera curta, sem relógio falso.
	for i := 0; i < 200 && e.count() == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if e.count() == 0 {
		t.Fatal("the boot notice did not reach the channel")
	}

	if got := m.Snapshot().Incidents; len(got) != 0 {
		t.Errorf("the boot notice stayed open in readyz: %v", got)
	}
	if !m.Snapshot().Ready() {
		t.Error("the boot notice left the process not ready")
	}
}

// TestSnapshotPublishesVersionAsVersion — o gate do deploy lê `.version` do
// corpo do `/readyz` para saber se quem respondeu é o build que acabou de subir.
// Num deploy rolante a máquina antiga responde 200 enquanto a nova sobe
// quebrada, e é só esse campo que separa as duas. Renomear a chave JSON não
// quebra compilação nenhuma — quebra o gate, em silêncio, no dia do apagão.
func TestSnapshotPublishesVersionAsVersion(t *testing.T) {
	m, _, _, _, _ := build(t)
	m.Version = "abc123"

	raw, err := json.Marshal(m.Snapshot())
	if err != nil {
		t.Fatalf("serializing the snapshot: %v", err)
	}
	var lido map[string]any
	if err := json.Unmarshal(raw, &lido); err != nil {
		t.Fatalf("reading the snapshot back: %v", err)
	}
	if lido["version"] != "abc123" {
		t.Fatalf("the snapshot did not publish `version`: %s", raw)
	}
}

// TestSnapshotPublishesMachine — o gate do deploy pergunta a cada máquina pelo
// header `fly-force-instance-id` e confere `.machine` para saber que o header
// foi obedecido. Renomear a chave faria o gate reprovar todo deploy; tirá-la do
// gate faria um header ignorado passar despercebido.
func TestSnapshotPublishesMachine(t *testing.T) {
	m, _, _, _, _ := build(t)
	m.Machine = "d8d4ed1a03e378"

	raw, err := json.Marshal(m.Snapshot())
	if err != nil {
		t.Fatalf("serializing the snapshot: %v", err)
	}
	var lido map[string]any
	if err := json.Unmarshal(raw, &lido); err != nil {
		t.Fatalf("reading the snapshot back: %v", err)
	}
	if lido["machine"] != "d8d4ed1a03e378" {
		t.Fatalf("the snapshot did not publish `machine`: %s", raw)
	}
}

// TestNoIncidentGoesOutWithoutBody fecha a **classe**, e não os dois casos.
//
// O Pushover recusa mensagem em branco com 400, e o `resolver` aceita `""` sem
// o compilador reclamar. Sem corpo, o
// aviso de que a produção se recuperou é justamente o que nunca chega, e fica a
// impressão de que o incidente continua aberto.
//
// Este teste percorre todos os caminhos de alarme e de volta e não olha o texto
// de nenhum: olha só que existe. Chave nova escrita daqui a um ano cai aqui.
func TestNoIncidentGoesOutWithoutBody(t *testing.T) {
	m, e, clock, stats, pingError := build(t)
	ctx := context.Background()

	// O banco: cai e volta.
	*pingError = errors.New("context deadline exceeded")
	m.Sweep(ctx)
	*pingError = nil
	m.Sweep(ctx)

	// O pool: satura de forma sustentada e desafoga.
	stats.Acquired = stats.Max
	m.Sweep(ctx)
	m.Sweep(ctx)
	m.Sweep(ctx)
	stats.Acquired = 2
	m.Sweep(ctx)

	// O worker: emudece e volta a bater.
	m.RegisterWorker(workerKey, "sample worker", 3*time.Minute)
	m.Beat(workerKey, nil)
	*clock = clock.Add(10 * time.Minute)
	m.Sweep(ctx)
	m.Beat(workerKey, nil)
	m.Sweep(ctx)

	// Os 5xx: surtam e param.
	for i := 0; i < 10; i++ {
		m.CountResponse(500)
	}
	m.Sweep(ctx)
	*clock = clock.Add(window5xxWithSlack)
	m.Sweep(ctx)

	// O schema: diverge e volta a bater.
	schemaProbeError := errors.New("0045: the database applied one, and this binary ships another")
	m.Schema = func(context.Context) (uint, error) { return 45, schemaProbeError }
	m.Sweep(ctx)
	schemaProbeError = nil
	m.Sweep(ctx)
	if !e.hasResolved("db.schema") {
		t.Fatal("the schema path was not exercised through to recovery")
	}

	// Um erro no log, que é a rede larga.
	slog.New(health.NewEscalator(slog.NewTextHandler(io.Discard, nil), m)).
		Error("some pass failed")
	m.Sweep(ctx)

	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.received) < 10 {
		t.Fatalf("the test has to exercise alert and recovery of all five paths, and %d incidents went out",
			len(e.received))
	}
	for _, in := range e.received {
		if strings.TrimSpace(in.Body) == "" {
			t.Errorf("incident with no body — Pushover rejects that with 400: key=%q title=%q resolved=%v",
				in.Key, in.Title, in.Resolved)
		}
		if strings.TrimSpace(in.Title) == "" {
			t.Errorf("incident with no title: key=%q", in.Key)
		}
	}
}

// janelaDe5xxComFolga passa da janela de contagem dos 5xx, para a passada
// seguinte ver o surto esvaziado e mandar o "voltou".
const window5xxWithSlack = 20 * time.Minute

// TestDivergentSchemaPutsReadyzAt503 — o banco responde, os
// workers batem, e mesmo assim o processo não pode servir: o schema não é o
// deste binário, e é o 503 aqui que faz o gate do deploy reverter sozinho.
func TestDivergentSchemaPutsReadyzAt503(t *testing.T) {
	m, e, _, _, _ := build(t)
	schemaProbeError := errors.New("0045: the database applied 0045_add_chat, and this binary ships 0045_add_store")
	m.Schema = func(context.Context) (uint, error) { return 46, schemaProbeError }

	m.Sweep(context.Background())
	r := m.Snapshot()
	if r.Ready() || r.SchemaOK {
		t.Fatalf("schema mismatch and the snapshot stayed ready: %+v", r)
	}
	if r.SchemaVersion != 46 || r.SchemaError != schemaProbeError.Error() {
		t.Fatalf("the snapshot did not say which schema or why: %+v", r)
	}
	if in := e.find("db.schema"); in == nil {
		t.Fatal("schema mismatch and no alert")
	}

	m.Schema = func(context.Context) (uint, error) { return 47, nil }
	m.Sweep(context.Background())
	if r := m.Snapshot(); !r.Ready() || !r.SchemaOK {
		t.Fatalf("the schema matches again and the snapshot stayed not ready: %+v", r)
	}
	if !e.hasResolved("db.schema") {
		t.Error("the schema is back and nobody said it was resolved")
	}
}

// TestUncheckedSchemaIsNotGreen — com a conferência ligada e ainda sem
// resposta, o retrato não diz "ok". Verde antes de olhar seria mentira.
func TestUncheckedSchemaIsNotGreen(t *testing.T) {
	m, _, _, _, _ := build(t)
	m.Schema = func(context.Context) (uint, error) { return 47, nil }
	if r := m.Snapshot(); r.Ready() || r.SchemaOK || r.SchemaError == "" {
		t.Fatalf("schema never checked and the snapshot is already ready: %+v", r)
	}
}

// TestSchemaDoesNotAlarmWithDBDown — com o ping falhando, o `db.fora` já diz
// tudo; um segundo alarme sobre o mesmo banco só faria barulho às 3h.
func TestSchemaDoesNotAlarmWithDBDown(t *testing.T) {
	m, e, _, _, pingError := build(t)
	called := false
	m.Schema = func(context.Context) (uint, error) { called = true; return 0, errors.New("no connection") }
	*pingError = errors.New("connection refused")

	m.Sweep(context.Background())
	if called {
		t.Error("the monitor checked the schema with the database down")
	}
	if e.find("db.schema") != nil {
		t.Error("the database went down and the schema alert fired along with it")
	}
}
