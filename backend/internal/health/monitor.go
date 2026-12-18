// Package health é o vigia dentro do processo.
//
// # O que ele existe para pegar
//
// Num projeto anterior, os workers do backend fecharam o cerco no pool de
// conexões e a produção parou de responder em toda rota que toca o banco.
// Nenhuma rede pegou:
//
//   - o `/healthz` respondeu 200 o tempo todo, porque não toca no banco;
//   - o health check do Fly ficou verde pelo mesmo motivo;
//   - o Sentry não disparou, porque impasse não é pânico — e o Sentry, aqui,
//     só captura pânico.
//
// Quem percebeu foi o dono do produto, tentando abrir o app.
//
// # Os cinco sensores, e por que são cinco
//
// Cada um pega uma família de falha que os outros não pegam:
//
//  1. **Batimento dos workers** — a assinatura exata do apagão. Um worker que
//     trava dentro da trava para de bater, e nada mais no processo percebe.
//  2. **Saturação do pool** — o mesmo sintoma visto do outro lado, e a única
//     leitura que continua funcionando quando não há conexão sobrando, porque
//     `pool.Stat()` são contadores em memória.
//  3. **Banco alcançável** — a pergunta que o `/healthz` nunca fez.
//  4. **Erros no log** — a rede larga. Todo `log.Error` que já existe
//     espalhado pelo backend passa a poder alarmar, sem caçar um por um. Pânico
//     entra por aqui de graça, porque o `recoverPanic` registra com `Error`.
//  5. **Taxa de 5xx** — o que o usuário vê, que nem sempre é o que o log diz.
//
// # O que ele não alcança
//
// Um vigia dentro do processo **não consegue relatar a própria morte**. Se o
// processo cai, é morto pelo OOM ou a máquina some, tudo isto some junto. Essa
// pergunta é de fora, e quem a faz é a sonda de `ops/probe/`.
package health

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/enosads/app-starter/backend/internal/alert"
)

// Os prazos e limiares do vigia.
const (
	// intervalo é de quanto em quanto ele olha. Trinta segundos é o suficiente
	// para "em minutos" e pouco o bastante para não custar nada: quatro
	// leituras de memória e um ping.
	interval = 30 * time.Second

	// prazoDoPing é curto de propósito. Um ping que demora dez segundos já é
	// notícia; esperar por ele seria o vigia adotando o sintoma do vigiado.
	pingTimeout = 2 * time.Second

	// leiturasParaSaturado é o que separa um pico de um impasse. Um pico de
	// tráfego enche o pool por um instante; um impasse o enche
	// para sempre.
	readingsToSaturate = 3

	// janela5xx e limite5xx: cinco respostas 5xx em cinco minutos é pouco para
	// um app pequeno e muito para ser coincidência.
	window5xx = 5 * time.Minute
	limit5xx  = 5
)

// PoolStats é o retrato do pool, do jeito que o `/readyz` o publica.
//
// O pacote não importa `internal/db` de propósito: `db` chama o gancho do
// batimento daqui, e o import de volta fecharia um ciclo. O `main.go` faz a
// ponte com duas funções.
type PoolStats struct {
	Acquired int32 `json:"acquired"`
	Idle     int32 `json:"idle"`
	Max      int32 `json:"max"`
}

// worker é o que o vigia sabe sobre cada trava.
type worker struct {
	name      string
	tolerance time.Duration
	lastBeat  time.Time
	lastError string
}

// WorkerSnapshot é a linha de um worker no `/readyz`.
type WorkerSnapshot struct {
	Name     string `json:"name"`
	Key      string `json:"key"`
	LastBeat string `json:"last_beat,omitempty"`
	Late     bool   `json:"late"`
	Error    string `json:"error,omitempty"`
}

// Snapshot é o que o `/readyz` publica.
type Snapshot struct {
	Status string `json:"status"`
	// Versao é o build que respondeu — o `main.version`, que no deploy é o SHA
	// do commit. Está aqui por causa do gate: num deploy rolante a máquina
	// **antiga** ainda responde 200 enquanto a nova sobe quebrada, e um gate que
	// só olha o código HTTP comemora a saúde de quem ele queria substituir.
	// Com a versão no corpo, "está pronto" e "é este build" viram uma pergunta só.
	Version string `json:"version,omitempty"`
	// Machine é a máquina do Fly que respondeu (`FLY_MACHINE_ID`). O gate do
	// deploy pergunta a cada máquina pelo header `fly-force-instance-id`, e é
	// este campo que prova que o header foi obedecido: sem ele, um header
	// ignorado devolveria a pergunta ao balanceador sem ninguém perceber — e
	// uma máquina quebrada passaria despercebida.
	Machine string `json:"machine,omitempty"`
	// SchemaOK diz se o banco tem as migrações **deste** binário, conferidas
	// por conteúdo e não por número. Falso põe o `/readyz` em
	// 503, e o gate do deploy reverte. SchemaVersion é a versão do banco.
	SchemaOK      bool             `json:"schema_ok"`
	SchemaVersion uint             `json:"schema_version,omitempty"`
	SchemaError   string           `json:"schema_error,omitempty"`
	DBOK          bool             `json:"db_ok"`
	DBLatencyMs   int64            `json:"db_latency_ms"`
	DBError       string           `json:"db_error,omitempty"`
	Pool          PoolStats        `json:"pool"`
	Workers       []WorkerSnapshot `json:"workers"`
	UptimeS       int64            `json:"uptime_s"`
	Incidents     []string         `json:"open_incidents"`
}

// Monitor é o vigia.
type Monitor struct {
	notif alert.Notifier
	log   *slog.Logger

	// PoolStat e Ping são a ponte para o `pgxpool` sem importar `internal/db`.
	poolStat func() PoolStats
	ping     func(context.Context) error

	// Agora existe para o teste poder andar com o relógio.
	Now func() time.Time

	// Versao é o `main.version`, preenchido pelo main. Campo, e não argumento do
	// construtor, pelo mesmo motivo do Agora: quem monta o vigia nos testes não
	// tem build para declarar, e não deve ser obrigado a inventar um.
	Version string

	// Machine é o `FLY_MACHINE_ID`, preenchido pelo main; vazio fora do Fly.
	Machine string

	// Schema confere se o banco tem as migrações deste binário:
	// devolve a versão do banco e nil quando o schema é o deste build. Campo, e
	// não argumento do construtor, pelo mesmo motivo do Versao. Nil desliga a
	// conferência — é o que todo teste que não fala de schema quer.
	Schema func(context.Context) (uint, error)

	mu                sync.Mutex
	startedAt         time.Time
	workers           map[int64]*worker
	saturatedReadings int
	dbOK              bool
	dbLatencyMs       int64
	dbError           string
	// O que o `olharSchema` viu por último; sob o `mu`, como o resto.
	schemaChecked bool
	schemaVersion uint
	schemaError   string
	errorCounts   map[string]int
	serverErrors  []time.Time
	openIncidents map[string]bool
}

// NewMonitor monta o vigia. `notif` já vem embrulhado pelo `alert.Throttled`.
func NewMonitor(
	notif alert.Notifier,
	log *slog.Logger,
	poolStat func() PoolStats,
	ping func(context.Context) error,
) *Monitor {
	m := &Monitor{
		notif:         notif,
		log:           log,
		poolStat:      poolStat,
		ping:          ping,
		workers:       map[int64]*worker{},
		errorCounts:   map[string]int{},
		openIncidents: map[string]bool{},
		dbOK:          true,
	}
	return m
}

// desde devolve o instante em que o vigia começou a contar, marcando-o na
// primeira vez que alguém pergunta.
//
// **Preguiçoso de propósito.** Marcá-lo no construtor amarraria o relógio antes
// de o chamador poder trocá-lo, e o teste passaria a comparar um instante
// falso com um real — o worker recém-nascido nasceria com seis meses de
// atraso, ou com seis meses de folga. Tem de ser chamado com a trava na mão.
func (m *Monitor) since() time.Time {
	if m.startedAt.IsZero() {
		m.startedAt = m.now()
	}
	return m.startedAt
}

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// RegistrarWorker diz ao vigia que existe uma trava, com que nome ela aparece
// no alarme e em quanto tempo o silêncio dela vira notícia.
func (m *Monitor) RegisterWorker(workerKey int64, name string, tolerance time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.workers[workerKey] = &worker{name: name, tolerance: tolerance}
}

// Beat é o que o `db.OnLockDone` chama. É o batimento.
func (m *Monitor) Beat(workerKey int64, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workers[workerKey]
	if !ok {
		return
	}
	w.lastBeat = m.now()
	if err != nil {
		w.lastError = err.Error()
		return
	}
	w.lastError = ""
}

// CountResponse é o que o middleware chama a cada resposta.
//
// **Só 5xx entra.** Um 404 é alguém digitando um caminho errado e um 401 é uma
// sessão vencida; contá-los aqui faria o alarme tocar por uso normal, e um
// alarme que toca por uso normal é desligado na primeira semana.
func (m *Monitor) CountResponse(status int) {
	if status < 500 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverErrors = append(m.serverErrors, m.now())
}

// Start roda o laço até o contexto morrer, e abre com um aviso de boot.
func (m *Monitor) Start(ctx context.Context) {
	m.mu.Lock()
	m.since()
	m.mu.Unlock()

	go func() {
		// O aviso de boot não é cerimônia: com `min_machines_running = 1`,
		// subir é implantar. Um boot que ninguém pediu é a máquina tendo
		// morrido, e isso é o que se quer saber.
		m.notify(ctx, alert.Incident{
			Key:      "process.boot",
			Title:    "the backend started",
			Body:     "process started — if nobody deployed just now, the machine restarted on its own.",
			Severity: alert.Warning,
			// Subir é acontecimento, não estado: não fica em aberto esperando
			// um "resolvido" que nunca vem.
			Ephemeral: true,
		})

		// O schema não muda sozinho entre duas voltas, mas o gate lê o
		// `/readyz` segundos depois do boot: esperar meio minuto pela primeira
		// conferência seria responder "não sei" a pergunta inteira da carência.
		m.checkSchema(ctx)

		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.Sweep(ctx)
			}
		}
	}()
}

// Sweep é uma volta do laço. Exportada porque é assim que o teste anda com o
// relógio sem esperar meio minuto por leitura.
func (m *Monitor) Sweep(ctx context.Context) {
	m.mu.Lock()
	m.since()
	m.mu.Unlock()

	m.checkDB(ctx)
	m.checkSchema(ctx)
	m.checkPool(ctx)
	m.checkWorkers(ctx)
	m.checkErrors(ctx)
	m.check5xx(ctx)
}

func (m *Monitor) checkDB(ctx context.Context) {
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	started := m.now()
	err := m.ping(pingCtx)
	ms := m.now().Sub(started).Milliseconds()

	m.mu.Lock()
	m.dbOK = err == nil
	m.dbLatencyMs = ms
	m.dbError = ""
	if err != nil {
		m.dbError = err.Error()
	}
	m.mu.Unlock()

	if err != nil {
		m.notify(ctx, alert.Incident{
			Key:      "db.fora",
			Title:    "the database is not responding",
			Body:     fmt.Sprintf("ping failed after %d ms: %v", ms, err),
			Severity: alert.Critical,
		})
		return
	}
	m.resolve(ctx, "db.fora", "the database is responding again",
		fmt.Sprintf("ping in %d ms.", ms))
}

// olharSchema confere se o banco tem as migrações deste binário. Pula quando o
// banco não responde: aí o `db.fora` já diz tudo, e um segundo alarme sobre o
// mesmo ping só faria barulho.
func (m *Monitor) checkSchema(ctx context.Context) {
	if m.Schema == nil {
		return
	}
	m.mu.Lock()
	dbOK := m.dbOK
	m.mu.Unlock()
	if !dbOK {
		return
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	v, err := m.Schema(pingCtx)

	m.mu.Lock()
	m.schemaChecked = true
	m.schemaVersion = v
	m.schemaError = ""
	if err != nil {
		m.schemaError = err.Error()
	}
	m.mu.Unlock()

	if err != nil {
		m.notify(ctx, alert.Incident{
			Key:      "db.schema",
			Title:    "the database schema is not the one in this binary",
			Body:     err.Error(),
			Severity: alert.Critical,
		})
		return
	}
	m.resolve(ctx, "db.schema", "the database schema matches this binary again",
		fmt.Sprintf("database at %04d.", v))
}

func (m *Monitor) checkPool(ctx context.Context) {
	s := m.poolStat()

	m.mu.Lock()
	if s.Max > 0 && s.Acquired >= s.Max {
		m.saturatedReadings++
	} else {
		m.saturatedReadings = 0
	}
	consecutive := m.saturatedReadings
	m.mu.Unlock()

	if consecutive >= readingsToSaturate {
		m.notify(ctx, alert.Incident{
			Key:   "pool.saturated",
			Title: "the connection pool is full",
			Body: fmt.Sprintf(
				"%d of %d connections in use for %d readings in a row (%s). "+
					"That is the signature of a deadlock: someone is holding a connection and waiting for another.",
				s.Acquired, s.Max, consecutive, time.Duration(consecutive)*interval,
			),
			Severity: alert.Critical,
		})
		return
	}
	m.resolve(ctx, "pool.saturated", "the connection pool has room again",
		fmt.Sprintf("%d of %d connections in use.", s.Acquired, s.Max))
}

func (m *Monitor) checkWorkers(ctx context.Context) {
	now := m.now()

	type staleWorker struct {
		workerKey int64
		name      string
		isLate    bool
		since     time.Duration
	}
	var stale []staleWorker

	m.mu.Lock()
	for workerKey, w := range m.workers {
		// Worker que ainda não bateu desde o boot conta a partir do boot: no
		// primeiro minuto de vida do processo ninguém está atrasado.
		ref := w.lastBeat
		if ref.IsZero() {
			ref = m.since()
		}
		stale = append(stale, staleWorker{
			workerKey: workerKey,
			name:      w.name,
			isLate:    now.Sub(ref) > w.tolerance,
			since:     now.Sub(ref),
		})
	}
	m.mu.Unlock()

	for _, p := range stale {
		workerKey := fmt.Sprintf("worker.silent.%#x", p.workerKey)
		if p.isLate {
			m.notify(ctx, alert.Incident{
				Key:      workerKey,
				Title:    "o worker " + p.name + " stopped beating",
				Body:     fmt.Sprintf("no signal for %s. A worker stuck inside the lock disappears like this.", p.since.Round(time.Second)),
				Severity: alert.Critical,
			})
			continue
		}
		m.resolve(ctx, workerKey, "o worker "+p.name+" is beating again",
			fmt.Sprintf("The heartbeat is back; key %#x left the /readyz list.", p.workerKey))
	}
}

func (m *Monitor) checkErrors(ctx context.Context) {
	m.mu.Lock()
	pendingErrors := m.errorCounts
	m.errorCounts = map[string]int{}
	m.mu.Unlock()

	msgs := make([]string, 0, len(pendingErrors))
	for msg := range pendingErrors {
		msgs = append(msgs, msg)
	}
	sort.Strings(msgs)

	for _, msg := range msgs {
		n := pendingErrors[msg]
		body := msg
		if n > 1 {
			body = fmt.Sprintf("%s (%d times in the last %s)", msg, n, interval)
		}
		m.notify(ctx, alert.Incident{
			Key:      "log.error." + msg,
			Title:    "backend error",
			Body:     body,
			Severity: alert.Warning,
		})
	}
}

func (m *Monitor) check5xx(ctx context.Context) {
	now := m.now()

	m.mu.Lock()
	cutoff := now.Add(-window5xx)
	viva := m.serverErrors[:0]
	for _, t := range m.serverErrors {
		if t.After(cutoff) {
			viva = append(viva, t)
		}
	}
	m.serverErrors = viva
	n := len(viva)
	m.mu.Unlock()

	if n >= limit5xx {
		m.notify(ctx, alert.Incident{
			Key:      "http.5xx",
			Title:    "the app is returning errors",
			Body:     fmt.Sprintf("%d 5xx responses in the last %s.", n, window5xx),
			Severity: alert.Critical,
		})
		return
	}
	m.resolve(ctx, "http.5xx", "the 5xx responses stopped",
		fmt.Sprintf("fewer than %d 5xx responses in the last %s.", limit5xx, window5xx))
}

// avisar entrega o incidente e marca a chave como aberta.
//
// A entrega é síncrona porque quem chama é o laço do vigia, e não uma
// requisição — e o canal tem prazo de 10 s. O que **não** pode ser síncrono é o
// escalador de log, e por isso ele só conta aqui e deixa o laço falar.
func (m *Monitor) notify(ctx context.Context, in alert.Incident) {
	// O efêmero não abre nada: ele aconteceu, e não há estado para fechar
	// depois. Sem esta guarda o boot ficaria para sempre na lista do `/readyz`.
	if !in.Ephemeral {
		m.mu.Lock()
		m.openIncidents[in.Key] = true
		m.mu.Unlock()
	}
	if err := m.notif.Notify(ctx, in); err != nil {
		// `Warn`, e não `Error`: um alarme que não saiu virando um `log.Error`
		// que vira um alarme é um laço, e ele fecharia exatamente quando o
		// canal está fora.
		m.log.Warn("could not alert about the incident", "key", in.Key, "err", err)
	}
}

// resolver manda o "voltou" — o `alert.Throttled` engole quando não houve
// queda.
//
// **O corpo é obrigatório na prática**, mesmo o compilador aceitando `""`: o
// Pushover recusa mensagem em branco com 400, e sem corpo o aviso de
// recuperação simplesmente não chega. O driver
// hoje se defende sozinho (ver `PushoverNotifier.Notify`), e ainda assim o corpo
// se escreve aqui: o título diz *que* voltou, e o corpo diz o que isso significa
// para quem está lendo às sete da manhã.
func (m *Monitor) resolve(ctx context.Context, key, title, body string) {
	m.mu.Lock()
	wasOpen := m.openIncidents[key]
	delete(m.openIncidents, key)
	m.mu.Unlock()
	if !wasOpen {
		return
	}
	if err := m.notif.Notify(ctx, alert.Incident{
		Key: key, Title: title, Body: body, Severity: alert.Warning, Resolved: true,
	}); err != nil {
		m.log.Warn("could not alert about the recovery", "key", key, "err", err)
	}
}

// Snapshot é o que o `/readyz` publica.
//
// **Ele não pinga aqui.** O ping é do laço, e o retrato é do que o laço viu por
// último: uma rota pública que abre conexão a cada chamada é uma rota pública
// que derruba o banco quando alguém a chama em série. O cache é o próprio
// intervalo do vigia.
func (m *Monitor) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	r := Snapshot{
		Version:     m.Version,
		Machine:     m.Machine,
		DBOK:        m.dbOK,
		DBLatencyMs: m.dbLatencyMs,
		DBError:     m.dbError,
		Pool:        m.poolStat(),
		UptimeS:     int64(now.Sub(m.since()).Seconds()),
		Incidents:   []string{},
		Workers:     []WorkerSnapshot{},
	}

	// Sem conferência configurada, não há o que dizer contra o schema. Com ela
	// e ainda sem resposta, o retrato **não** diz "ok": verde antes de olhar
	// seria mentira.
	schemaOK := true
	if m.Schema != nil {
		schemaOK = m.schemaChecked && m.schemaError == ""
		r.SchemaVersion = m.schemaVersion
		r.SchemaError = m.schemaError
		if !m.schemaChecked {
			r.SchemaError = "not checked yet"
		}
	}
	r.SchemaOK = schemaOK

	isLate := false
	for workerKey, w := range m.workers {
		ref := w.lastBeat
		if ref.IsZero() {
			ref = m.since()
		}
		late := now.Sub(ref) > w.tolerance
		isLate = isLate || late
		entry := WorkerSnapshot{
			Name:  w.name,
			Key:   fmt.Sprintf("%#x", workerKey),
			Late:  late,
			Error: w.lastError,
		}
		if !w.lastBeat.IsZero() {
			entry.LastBeat = w.lastBeat.UTC().Format(time.RFC3339)
		}
		r.Workers = append(r.Workers, entry)
	}
	sort.Slice(r.Workers, func(i, j int) bool { return r.Workers[i].Key < r.Workers[j].Key })

	for k := range m.openIncidents {
		r.Incidents = append(r.Incidents, k)
	}
	sort.Strings(r.Incidents)

	switch {
	case !m.dbOK:
		r.Status = "down"
	case !schemaOK, isLate:
		r.Status = "degraded"
	default:
		r.Status = "ok"
	}
	return r
}

// Pronto diz se o processo está apto a servir.
//
// É o que decide entre 200 e 503 no `/readyz`. **"degraded" também é 503**: um
// worker mudo significa que push não sai e lembrete não chega, e um app que
// responde sem fazer o trabalho é o tipo de meia-falha que passa meses sem
// ninguém notar.
func (r Snapshot) Ready() bool { return r.Status == "ok" }
