// Package ghdispatch dispara um `repository_dispatch` no GitHub: é a ponta do
// backend no conserto automático do caderno de testes (o erro vira PR em rascunho). Quem
// recebe é o workflow `test-notebook-fix.yml`, que roda o Claude Code.
//
// Sem token o despacho é o de log: o caderno funciona igual e o workflow
// simplesmente não roda — o mesmo desligamento por variável do push e do
// gateway de pagamento.
package ghdispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// EventTestMark é o `event_type` que o workflow escuta.
const EventTestMark = "test-notebook-mark"

// Dispatcher manda um evento ao repositório.
type Dispatcher interface {
	Dispatch(ctx context.Context, eventType string, payload map[string]any) error
	Enabled() bool
}

// GitHub fala com a API de verdade. O token precisa de "Contents: write" no
// repositório — é a permissão que o GitHub exige para o repository_dispatch.
type GitHub struct {
	Repo    string // "dono/repo"
	Token   string
	BaseURL string // vazio = https://api.github.com (o teste aponta para o httptest)
	Client  *http.Client
}

func (g GitHub) Enabled() bool { return true }

func (g GitHub) Dispatch(ctx context.Context, eventType string, payload map[string]any) error {
	// O GitHub aceita no máximo 10 chaves no client_payload; passar disso é
	// 422 lá, e melhor descobrir aqui.
	if len(payload) > 10 {
		return fmt.Errorf("client_payload com %d chaves; o GitHub aceita 10", len(payload))
	}
	body, err := json.Marshal(map[string]any{"event_type": eventType, "client_payload": payload})
	if err != nil {
		return err
	}
	base := g.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/repos/"+g.Repo+"/dispatches", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("repository_dispatch respondeu %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// Log é o despacho sem token: só registra o que teria mandado.
type Log struct{ Log *slog.Logger }

func (l Log) Enabled() bool { return false }

func (l Log) Dispatch(_ context.Context, eventType string, payload map[string]any) error {
	l.Log.Info("despacho ao GitHub desligado (sem GITHUB_DISPATCH_TOKEN)", "evento", eventType, "caso", payload["case_id"])
	return nil
}
