package health

import (
	"context"
	"log/slog"
)

// countError guarda um erro do log para a próxima passada do laço.
func (m *Monitor) countError(msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.errorCounts == nil {
		m.errorCounts = map[string]int{}
	}
	m.errorCounts[msg]++
}

// Escalator embrulha o handler do `slog` e transforma `LevelError` em
// incidente.
//
// # Por que a rede é esta, e não uma chamada em cada lugar
//
// O backend já registra os seus erros — dezenas de `log.Error` espalhados por
// handlers, workers e o `recoverPanic`. Sair caçando um por um para acrescentar
// uma chamada de alarme seria trabalho que envelhece: o próximo `log.Error`
// escrito por alguém não teria a chamada, e ninguém perceberia até o dia em que
// ele fosse o único aviso de um incidente. Embrulhando o handler, **o que já
// está escrito passa a alarmar, e o que for escrito amanhã também**.
//
// # Por que ele só conta
//
// `Handle` roda na goroutine de quem registrou o log — uma requisição, um
// worker. Entregar ao Pushover aqui penduraria essa goroutine num `POST` de até
// dez segundos, e no dia em que o canal estivesse lento o alarme seria a causa
// da lentidão que ele deveria denunciar. Então ele só incrementa um contador; o
// laço do vigia, meio minuto depois, junta e fala.
//
// A agregação por mensagem é o que impede que uma falha repetida vire uma
// enxurrada: `slog` separa mensagem de atributos, e a mensagem é justamente a
// parte estável.
type Escalator struct {
	inner slog.Handler
	m     *Monitor
}

// NewEscalator embrulha um handler. Nulo em `m` devolve o handler cru, que é o
// que vale quando não há vigia.
func NewEscalator(inner slog.Handler, m *Monitor) slog.Handler {
	if m == nil {
		return inner
	}
	return Escalator{inner: inner, m: m}
}

func (e Escalator) Enabled(ctx context.Context, l slog.Level) bool {
	return e.inner.Enabled(ctx, l)
}

func (e Escalator) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		e.m.countError(r.Message)
	}
	return e.inner.Handle(ctx, r)
}

// WithAttrs e WithGroup precisam devolver **outro Escalator**, e não o handler
// de baixo: `slog` chama estes métodos toda vez que alguém faz `log.With(...)`,
// e devolver o interno faria o logger derivado escapar da rede em silêncio —
// que é justamente o padrão usado pelos workers.
func (e Escalator) WithAttrs(attrs []slog.Attr) slog.Handler {
	return Escalator{inner: e.inner.WithAttrs(attrs), m: e.m}
}

func (e Escalator) WithGroup(name string) slog.Handler {
	return Escalator{inner: e.inner.WithGroup(name), m: e.m}
}
