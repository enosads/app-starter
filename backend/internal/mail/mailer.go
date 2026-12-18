// Package mail abstrai o envio de e-mails transacionais.
package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// LogMailer é o driver de desenvolvimento: só registra no log.
type LogMailer struct{ Log *slog.Logger }

func (m LogMailer) Send(_ context.Context, to, subject, body string) error {
	m.Log.Info("e-mail (driver de dev, nada foi enviado)",
		"to", to, "subject", subject, "body", body)
	return nil
}

// ResendMailer envia via API do Resend (https://resend.com).
type ResendMailer struct {
	APIKey string
	From   string
	HTTP   *http.Client
}

func NewResend(apiKey, from string) ResendMailer {
	return ResendMailer{APIKey: apiKey, From: from, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

func (m ResendMailer) Send(ctx context.Context, to, subject, body string) error {
	payload, err := json.Marshal(map[string]any{
		"from": m.From, "to": []string{to}, "subject": subject, "text": body,
	})
	if err != nil {
		return fmt.Errorf("montando payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("criando request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+m.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("enviando e-mail: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("resend respondeu %d", resp.StatusCode)
	}
	return nil
}
