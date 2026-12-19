// Package push entrega notificações aos aparelhos (ADR 14).
//
// Quem publica só **enfileira**, depois de gravar; quem envia é o worker, noutra goroutine.
// Publicar não pode falhar porque o servidor da Apple está fora do ar.
//
// Sem credencial de uma plataforma, nada se enfileira para ela, e o resto funciona igual.
package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/db"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

const (
	IOS     = "ios"
	Android = "android"

	// LockKey trava o worker entre instâncias e o identifica no monitor de saúde.
	LockKey int64 = 0x5A00_0003

	// Cinco esperas dobrando a partir de 30 s somam uns 15 minutos. Passado disso o aviso já
	// perdeu a hora.
	maxAttempts = 6
	batchSize   = 50
	// Quantos envios ao mesmo tempo: os provedores respondem em dezenas de milissegundos.
	parallel = 10
	// O corpo inteiro não cabe numa notificação, e a Apple recusa acima de 4 KB.
	maxBody = 180
)

// ErrUnregistered é o token que não existe mais: o app foi desinstalado. O aparelho se apaga.
var ErrUnregistered = errors.New("the device is no longer registered")

// Message é o que se entrega.
type Message struct {
	Title, Body string
	// Screen é a tela que o toque abre.
	Screen string
}

// Device é o destino. APNsEnv vazio quer dizer que ainda não se sabe.
type Device struct {
	Token, APNsEnv string
}

// Sender fala com um provedor. Devolve o ambiente da Apple que aceitou o token, ou vazio.
type Sender interface {
	Send(ctx context.Context, to Device, msg Message) (apnsEnv string, err error)
}

type Service struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	senders map[string]Sender
	wake    chan struct{}
}

// New recebe um remetente por plataforma. Mapa vazio é válido: é o ambiente sem segredo.
func New(pool *pgxpool.Pool, log *slog.Logger, senders map[string]Sender) *Service {
	return &Service{pool: pool, log: log, senders: senders, wake: make(chan struct{}, 1)}
}

// Platforms são as que têm credencial. É por aqui que o app sabe se oferece notificação.
func (s *Service) Platforms() []string {
	platforms := make([]string, 0, 2)
	for p := range s.senders {
		platforms = append(platforms, p)
	}
	slices.Sort(platforms)
	return platforms
}

// QueueForEveryone avisa todos os aparelhos, menos os de `author`. Chame **depois** de gravar o
// que aconteceu. Não devolve erro: o que foi publicado já está publicado.
func (s *Service) QueueForEveryone(ctx context.Context, q sqlc.Querier, author uuid.UUID, msg Message) {
	if len(s.senders) == 0 {
		return
	}
	n, err := q.QueuePushForEveryone(ctx, sqlc.QueuePushForEveryoneParams{
		Title: msg.Title, Body: shorten(msg.Body), Screen: msg.Screen, AuthorID: author, Platforms: s.Platforms(),
	})
	if err != nil {
		s.log.Error("could not queue the notification", "screen", msg.Screen, "err", err)
		return
	}
	if n > 0 {
		select {
		case s.wake <- struct{}{}:
		default: // já há um aviso esperando, e a passada dele cobre esta
		}
	}
}

func shorten(text string) string {
	runes := []rune(text)
	if len(runes) <= maxBody {
		return text
	}
	return string(runes[:maxBody-1]) + "…"
}

// Start envia quando alguém enfileira, e a cada `every` para as novas tentativas.
func (s *Service) Start(ctx context.Context, every time.Duration) {
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			if err := s.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				s.log.Error("sending notifications failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-s.wake:
			}
		}
	}()
}

// Run esvazia o que está vencido. Nenhuma transação fica aberta durante o envio: a linha foi
// remarcada ao ser pega (ver ClaimPushes).
func (s *Service) Run(ctx context.Context) error {
	_, err := db.WithAdvisoryLock(ctx, s.pool, s.log, LockKey, func(q *sqlc.Queries) error {
		for {
			rows, err := q.ClaimPushes(ctx, batchSize)
			if err != nil {
				return fmt.Errorf("claiming notifications: %w", err)
			}
			if err := s.deliver(ctx, q, rows); err != nil {
				return err
			}
			if len(rows) < batchSize {
				return nil
			}
		}
	})
	return err
}

type outcome struct {
	env string
	err error
}

func (s *Service) deliver(ctx context.Context, q *sqlc.Queries, rows []sqlc.ClaimPushesRow) error {
	// Os envios correm juntos; o banco, depois e em fila, porque a conexão é uma só.
	outcomes := make([]outcome, len(rows))
	slots := make(chan struct{}, parallel)
	var all sync.WaitGroup
	for i, row := range rows {
		all.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			outcomes[i] = s.send(ctx, row)
		})
	}
	all.Wait()

	for i, row := range rows {
		if err := s.settle(ctx, q, row, outcomes[i]); err != nil {
			return fmt.Errorf("recording the delivery: %w", err)
		}
	}
	return nil
}

func (s *Service) send(ctx context.Context, row sqlc.ClaimPushesRow) outcome {
	sender := s.senders[row.Platform]
	if sender == nil {
		// A credencial saiu com linhas na fila. O aparelho não tem culpa.
		return outcome{err: fmt.Errorf("no credential for %s", row.Platform)}
	}
	to := Device{Token: row.Token}
	if row.ApnsEnv != nil {
		to.APNsEnv = *row.ApnsEnv
	}
	env, err := sender.Send(ctx, to, Message{Title: row.Title, Body: row.Body, Screen: row.Screen})
	return outcome{env: env, err: err}
}

func (s *Service) settle(ctx context.Context, q *sqlc.Queries, row sqlc.ClaimPushesRow, result outcome) error {
	switch {
	case errors.Is(result.err, ErrUnregistered):
		return q.DeleteDevice(ctx, row.DeviceID) // leva junto o que havia na fila para ele
	case result.err != nil && row.Attempts < maxAttempts:
		s.log.Warn("notification not delivered, will try again", "attempt", row.Attempts, "err", result.err)
		return nil
	case result.err != nil:
		s.log.Warn("gave up on a notification", "err", result.err)
		return q.DeletePush(ctx, row.ID)
	}
	if result.env != "" && (row.ApnsEnv == nil || *row.ApnsEnv != result.env) {
		if err := q.SetDeviceAPNsEnv(ctx, sqlc.SetDeviceAPNsEnvParams{ID: row.DeviceID, ApnsEnv: &result.env}); err != nil {
			return err
		}
	}
	return q.DeletePush(ctx, row.ID)
}

func newClient() *http.Client { return &http.Client{Timeout: 15 * time.Second} }

// providerError leva o começo da resposta, para o log dizer o que houve.
func providerError(provider string, status int, body []byte) error {
	return fmt.Errorf("%s answered %d: %.200s", provider, status, body)
}
