// Package alert leva um incidente do backend até o celular de quem opera.
//
// # Por que ele não pode tocar o banco
//
// Num projeto anterior, os workers fecharam o cerco no pool e a produção parou
// de responder em toda rota que toca o banco. O `/healthz` ficou verde porque
// não toca, o Sentry não disparou porque impasse não é pânico, e a única forma
// de descobrir foi alguém tentar abrir o app.
//
// A lição que sobra é sobre **dependências**: um alarme que precisa do banco
// para falar é um alarme mudo exatamente no dia em que ele importa. Por isso
// nada aqui persiste, nada aqui consulta, e o estado de deduplicação vive em
// memória. Se o processo morre, o alarme morre junto — e é para esse caso que
// existe a sonda externa em `ops/probe/`, que pergunta de fora.
//
// # Por que o canal é o Pushover
//
// SMS e RCS pedem verificação de empresa, operadora e prazo. O Pushover tem API
// pública, não pede verificação nenhuma e chega como push no celular.
//
// O molde é o do `internal/mail`: interface, driver de log para
// desenvolvimento, driver de verdade escolhido por credencial no `main.go`, e
// `POST` cru com `http.Client` de 10 s — sem SDK.
package alert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// Severity diz o quanto o incidente pode esperar.
type Severity int

const (
	// Aviso é o que se lê quando der: um boot, um erro isolado no log.
	Warning Severity = iota
	// Grave é o que não espera o próximo café: a produção está fora, ou a
	// caminho disso.
	Critical
)

func (s Severity) String() string {
	if s == Critical {
		return "grave"
	}
	return "aviso"
}

// Incident é o que chega ao celular.
type Incident struct {
	// Key identifica **o incidente**, não a ocorrência dele: é por ela que o
	// `Throttled` decide que "o pool continua saturado" não vira trinta pushes.
	// Estável e legível — `pool.saturado`, `worker.mudo.0x5a000044`.
	Key string
	// Title é a primeira linha na tela de bloqueio. Curto.
	Title string
	// Body é o que se lê ao abrir. Cabe em 1024 caracteres no Pushover; quem
	// corta é o driver, não o chamador.
	Body string
	// Severity escolhe a prioridade no canal.
	Severity Severity
	// URL é opcional e vira link tocável.
	URL string
	// Resolved marca a mensagem de recuperação. Ela viaja pelo mesmo caminho da
	// abertura, de propósito: um alarme que avisa que caiu e nunca avisa que
	// voltou deixa quem operou adivinhando.
	Resolved bool
	// Ephemeral marca o que é **acontecimento, e não estado**: o boot do processo
	// é o caso. Um estado abre e um dia fecha; um acontecimento aconteceu e
	// pronto, e não há "resolvido" que faça sentido para ele.
	//
	// A diferença aparece no `/readyz`: sem isto, o boot ficaria para sempre na
	// lista de incidentes em aberto, e quem abrisse a rota na terça leria que o
	// processo "está subindo" desde domingo.
	Ephemeral bool
}

// Notifier entrega um incidente. Um canal.
type Notifier interface {
	Notify(ctx context.Context, in Incident) error
}

// LogNotifier é o driver de desenvolvimento: só registra no log.
//
// Ele é também o driver de produção **quando falta credencial**, e nesse caso o
// `main.go` avisa alto — um alarme desligado em silêncio é pior que nenhum,
// porque dá a impressão de cobertura.
type LogNotifier struct{ Log *slog.Logger }

func (n LogNotifier) Notify(_ context.Context, in Incident) error {
	// `Info`, e não `Error`: o escalador de log do `internal/health` transforma
	// `LevelError` em incidente, e um incidente que se registra como erro
	// nasceria de novo como incidente. O laço se fecharia aqui.
	n.Log.Info("incidente (driver de log, nada foi enviado)",
		"key", in.Key, "severidade", in.Severity.String(),
		"resolvido", in.Resolved, "titulo", in.Title, "corpo", in.Body)
	return nil
}

// MultiNotifier manda pelos vários canais que existirem.
//
// **Ele tenta todos, sempre.** Parar no primeiro erro faria o e-mail depender
// de o Pushover estar de pé, que é justamente a suposição que um alarme não
// pode fazer: os dois canais existem porque um deles pode estar fora. Os erros
// são juntados e devolvidos inteiros; entregar a um canal já é entregar.
type MultiNotifier struct {
	Channels []Notifier
	// Log registra a recusa de **cada** canal, na hora em que ela acontece.
	//
	// Sem isto o fan-out é cego por construção: o `LogNotifier` fecha a fila e
	// nunca falha, então `entregue` é sempre verdadeiro, o erro devolvido é
	// sempre `nil` e quem chamou nunca fica sabendo que o Pushover recusou.
	// Uma chave trocada, a cota do mês estourada ou o teste vencido matariam o
	// alarme **em silêncio** — e um alarme morto que se declara vivo é o
	// defeito que este pacote inteiro existe para não repetir.
	Log *slog.Logger
}

func (m MultiNotifier) Notify(ctx context.Context, in Incident) error {
	var errs []error
	delivered := false
	for _, n := range m.Channels {
		if err := n.Notify(ctx, in); err != nil {
			errs = append(errs, err)
			if m.Log != nil {
				// `Warn`, e não `Error`: o escalador do `internal/health`
				// transforma `LevelError` em incidente, e um canal fora
				// virando incidente novo fecharia o laço justamente durante a
				// falha do canal.
				m.Log.Warn("canal do alarme recusou o incidente",
					"canal", fmt.Sprintf("%T", n), "key", in.Key, "err", err)
			}
			continue
		}
		delivered = true
	}
	if delivered || len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("nenhum canal aceitou o incidente %q: %w", in.Key, errors.Join(errs...))
}

// prefixo monta o começo do título com o ambiente e o estado do incidente.
//
// "[prod] " na frente existe porque o celular recebe de mais de um lugar, e
// "resolvido" na frente existe porque a linha da tela de bloqueio é o que se lê
// de relance — deixar isso para o corpo é deixar para depois de desbloquear.
func prefix(env string, in Incident) string {
	var b strings.Builder
	if env != "" {
		b.WriteString("[" + env + "] ")
	}
	if in.Resolved {
		b.WriteString("resolvido: ")
	}
	b.WriteString(in.Title)
	return b.String()
}

// corta encurta um texto para caber no limite do canal, sem cortar no meio de
// uma rune.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	r := []rune(s)
	// O limite do Pushover é em caracteres UTF-8, não em bytes; converter para
	// runes e medir de novo evita cortar um acento ao meio.
	for len(string(r)) > limit && len(r) > 0 {
		r = r[:len(r)-1]
	}
	return strings.TrimSpace(string(r))
}
