package alert_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/enosads/app-starter/backend/internal/alert"
)

// espiao é um canal que guarda o que recebeu.
type spy struct {
	mu          sync.Mutex
	receivedAll []alert.Incident
	err         error
}

func (e *spy) Notify(_ context.Context, in alert.Incident) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err != nil {
		return e.err
	}
	e.receivedAll = append(e.receivedAll, in)
	return nil
}

func (e *spy) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.receivedAll)
}

// TestBrokenChannelDoesNotSilenceTheOther é a razão de o `MultiNotifier` existir.
//
// Dois canais existem porque um deles pode estar fora. Se o fan-out parasse no
// primeiro erro, o e-mail passaria a depender de o Pushover estar de pé — e a
// primeira vez que isso apareceria seria num incidente de verdade, sem ninguém
// para notar que o segundo canal não saiu.
func TestBrokenChannelDoesNotSilenceTheOther(t *testing.T) {
	broken := &spy{err: errors.New("quota exceeded")}
	good := &spy{}
	m := alert.MultiNotifier{Channels: []alert.Notifier{broken, good}}

	if err := m.Notify(context.Background(), alert.Incident{Key: "x", Title: "t"}); err != nil {
		t.Fatalf("delivering to one channel counts as delivered, but got an error: %v", err)
	}
	if good.count() != 1 {
		t.Errorf("the healthy channel received %d incidents, want 1", good.count())
	}
}

// TestAllChannelsDownReturnsError é o outro lado: quando ninguém aceita, quem
// chamou precisa saber, senão o silêncio vira sucesso.
func TestAllChannelsDownReturnsError(t *testing.T) {
	m := alert.MultiNotifier{Channels: []alert.Notifier{
		&spy{err: errors.New("one")},
		&spy{err: errors.New("two")},
	}}
	err := m.Notify(context.Background(), alert.Incident{Key: "x"})
	if err == nil {
		t.Fatal("no channel accepted it and there was still no error")
	}
	if !strings.Contains(err.Error(), "one") || !strings.Contains(err.Error(), "two") {
		t.Errorf("both errors should appear together, got: %v", err)
	}
}

// TestIncidentDoesNotRepeatInWindow — o vigia olha a cada 30 s, e um pool saturado
// por meia hora é o mesmo problema em sessenta leituras.
func TestIncidentDoesNotRepeatInWindow(t *testing.T) {
	e := &spy{}
	clock := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	th := alert.NewThrottled(e, 15*time.Minute)
	th.Now = func() time.Time { return clock }

	inc := alert.Incident{Key: "pool.saturated", Title: "pool saturated", Severity: alert.Critical}
	for i := 0; i < 40; i++ {
		if err := th.Notify(context.Background(), inc); err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
		clock = clock.Add(30 * time.Second)
	}
	// Quinze minutos de janela contra quarenta leituras de 30 s (vinte minutos de
	// relógio): cabe a primeira e mais uma, ao cruzar a janela.
	if e.count() != 2 {
		t.Errorf("the same incident went out %d times in 20 min of readings, want 2", e.count())
	}
}

// TestIncidentReturnsAfterWindow — o outro extremo do mesmo defeito: uma
// deduplicação que nunca solta faz um incidente que piorou parecer ter parado.
func TestIncidentReturnsAfterWindow(t *testing.T) {
	e := &spy{}
	clock := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	th := alert.NewThrottled(e, 15*time.Minute)
	th.Now = func() time.Time { return clock }

	inc := alert.Incident{Key: "db.fora", Title: "database down"}
	_ = th.Notify(context.Background(), inc)
	clock = clock.Add(16 * time.Minute)
	_ = th.Notify(context.Background(), inc)

	if e.count() != 2 {
		t.Errorf("after the window the incident should alert again; it went out %d time(s)", e.count())
	}
}

// TestResolvedOnlyGoesOutIfWasOpen — "resolvido" de um incidente que nunca
// aconteceu é ruído, e ruído num alarme é o começo do fim da confiança nele.
func TestResolvedOnlyGoesOutIfWasOpen(t *testing.T) {
	e := &spy{}
	th := alert.NewThrottled(e, time.Minute)

	end := alert.Incident{Key: "worker.silent", Title: "worker is back", Resolved: true}
	_ = th.Notify(context.Background(), end)
	if e.count() != 0 {
		t.Fatalf("a resolution with no open incident went out anyway (%d)", e.count())
	}

	_ = th.Notify(context.Background(), alert.Incident{Key: "worker.silent", Title: "worker silent"})
	_ = th.Notify(context.Background(), end)
	if e.count() != 2 {
		t.Errorf("open + resolved should be 2 messages, got %d", e.count())
	}
	if len(th.OpenKeys()) != 0 {
		t.Errorf("after the resolution the key should leave the open list: %v", th.OpenKeys())
	}
}

// TestPushoverSendsWhatTheContractAsks confere o formulário, o prefixo do
// ambiente e a prioridade — os três lugares em que um engano faz o alarme sair
// e não acordar ninguém.
func TestPushoverSendsWhatTheContractAsks(t *testing.T) {
	var received url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		received = r.Form
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"abc"}`))
	}))
	defer srv.Close()

	n := alert.NewPushover("tok", "usr", "prod")
	n.HTTP = srv.Client()
	// O endpoint é constante no driver; o teste bate no servidor de mentira
	// por um transporte que redireciona, para não deixar a URL configurável só
	// por causa de teste — configurável, ela vira o lugar por onde um segredo
	// vaza.
	n.HTTP.Transport = detour{target: srv.URL, base: srv.Client().Transport}

	err := n.Notify(context.Background(), alert.Incident{
		Key: "db.fora", Title: "database down", Body: "ping failed", Severity: alert.Critical,
	})
	if err != nil {
		t.Fatalf("pushover: %v", err)
	}
	if got := received.Get("title"); got != "[prod] database down" {
		t.Errorf("title = %q, want the environment in front", got)
	}
	if got := received.Get("priority"); got != "1" {
		t.Errorf("critical incident priority = %q, want 1 (breaks through quiet hours)", got)
	}
	if received.Get("token") != "tok" || received.Get("user") != "usr" {
		t.Errorf("credentials were missing from the form: %v", received)
	}

	_ = n.Notify(context.Background(), alert.Incident{
		Key: "db.fora", Title: "database is back", Severity: alert.Critical, Resolved: true,
	})
	if got := received.Get("priority"); got != "0" {
		t.Errorf("recovery = priority %q, and it must never break through quiet hours", got)
	}
	if got := received.Get("title"); !strings.HasPrefix(got, "[prod] resolved: ") {
		t.Errorf("recovery title = %q", got)
	}
}

// TestPushoverExplainsTheRefusal — sem o motivo no erro, um alarme que não chega
// vira investigação.
func TestPushoverExplainsTheRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"user":"invalid","errors":["user identifier is not a valid user"],"status":0}`))
	}))
	defer srv.Close()

	n := alert.NewPushover("tok", "wrong", "prod")
	n.HTTP = srv.Client()
	n.HTTP.Transport = detour{target: srv.URL, base: srv.Client().Transport}

	err := n.Notify(context.Background(), alert.Incident{Key: "x", Title: "t"})
	if err == nil || !strings.Contains(err.Error(), "not a valid user") {
		t.Errorf("the rejection reason should be in the error, got: %v", err)
	}
}

// desvio manda qualquer requisição para o servidor de teste, preservando o
// caminho. É o que permite o endpoint continuar constante no driver.
type detour struct {
	target string
	base   http.RoundTripper
}

func (d detour) RoundTrip(r *http.Request) (*http.Response, error) {
	u := strings.TrimSuffix(d.target, "/") + r.URL.Path
	novo := r.Clone(r.Context())
	var err error
	if novo.URL, err = novo.URL.Parse(u); err != nil {
		return nil, err
	}
	novo.Host = novo.URL.Host
	return d.base.RoundTrip(novo)
}

// O boot é acontecimento, e não estado. Sem isto ele ficaria para sempre na
// lista de incidentes em aberto do `/readyz`, e quem abrisse a rota na terça
// leria que o processo "está subindo" desde domingo.
func TestEphemeralDoesNotOpenIncident(t *testing.T) {
	e := &spy{}
	th := alert.NewThrottled(e, alert.DefaultCooldown)

	boot := alert.Incident{Key: "process.boot", Title: "started", Ephemeral: true}
	if err := th.Notify(context.Background(), boot); err != nil {
		t.Fatalf("ephemeral returned an error: %v", err)
	}
	if len(th.OpenKeys()) != 0 {
		t.Errorf("the ephemeral opened an incident: %v", th.OpenKeys())
	}

	// E não entra no cooldown: dois boots seguidos são dois boots.
	if err := th.Notify(context.Background(), boot); err != nil {
		t.Fatalf("second ephemeral returned an error: %v", err)
	}
	if e.count() != 2 {
		t.Errorf("the ephemeral went through %d times, want 2", e.count())
	}
}

// TestBrokenChannelLeavesLogTrace é o outro lado de
// TestBrokenChannelDoesNotSilenceTheOther, e nasceu de um defeito real: o
// `LogNotifier` fecha a fila de canais e **nunca** falha, então o fan-out
// sempre tinha um sucesso, sempre devolvia `nil`, e a recusa do Pushover não
// aparecia em lugar nenhum. Em produção isso significava uma chave errada, uma
// cota estourada ou um teste vencido matarem o alarme sem uma linha de log —
// exatamente o verde que não prova nada que este pacote existe para não
// repetir.
//
// Continuar entregando é certo; continuar **calado** não é.
func TestBrokenChannelLeavesLogTrace(t *testing.T) {
	var buf bytes.Buffer
	m := alert.MultiNotifier{
		Channels: []alert.Notifier{
			&spy{err: errors.New("pushover rejected it for quota (429)")},
			&spy{},
		},
		Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})),
	}

	if err := m.Notify(context.Background(), alert.Incident{Key: "db.fora", Title: "t"}); err != nil {
		t.Fatalf("one channel accepted it, there should be no error: %v", err)
	}

	saida := buf.String()
	if saida == "" {
		t.Fatal("the channel rejected it and the log is empty: the alert failure is invisible")
	}
	if !strings.Contains(saida, "db.fora") {
		t.Errorf("the trace does not say which incident it is about: %s", saida)
	}
	if !strings.Contains(saida, "429") {
		t.Errorf("the trace does not say why the channel rejected it: %s", saida)
	}
	if strings.Contains(saida, "level=ERROR") {
		t.Error("a channel rejection logged as ERROR closes the loop with the health escalator")
	}
}

// TestPushoverNeverSendsBlankMessage — a guarda no lugar onde a regra mora.
//
// O Pushover recusa `message` em branco com 400, e quem escreve um incidente
// daqui a um ano não vai lembrar disso. O `Monitor` também se cuida (ver
// `TestNoIncidentGoesOutWithoutBody`), mas ele não é o único que pode chamar o
// driver — e a regra é do Pushover, não do vigia.
func TestPushoverNeverSendsBlankMessage(t *testing.T) {
	var received url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		received = r.Form
		// O que a API de verdade faz quando `message` vem vazia.
		if strings.TrimSpace(r.Form.Get("message")) == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"cannot be blank","status":0}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"abc"}`))
	}))
	defer srv.Close()

	n := alert.NewPushover("tok", "usr", "prod")
	n.HTTP = srv.Client()
	n.HTTP.Transport = detour{target: srv.URL, base: srv.Client().Transport}

	err := n.Notify(context.Background(), alert.Incident{
		Key: "worker.silent.0x5a000044", Title: "the reminder worker is beating again",
		Severity: alert.Warning, Resolved: true,
	})
	if err != nil {
		t.Fatalf("an incident with no body should still get through: %v", err)
	}
	if got := received.Get("message"); strings.TrimSpace(got) == "" {
		t.Error("the message went out blank — Pushover rejects that with 400")
	}
	if got := received.Get("message"); got != "the reminder worker is beating again" {
		t.Errorf("with no body, the message is the title; got %q", got)
	}
}
