package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Limites do Pushover, do contrato deles. Estourá-los é 4xx, não truncamento
// silencioso — por isso quem corta somos nós.
const (
	maxMessage = 1024
	maxTitle   = 250
	maxURL     = 512
)

// pushoverEndpoint é único e obrigatoriamente HTTPS.
const pushoverEndpoint = "https://api.pushover.net/1/messages.json"

// PushoverNotifier entrega pelo Pushover.
//
// Sem SDK, no molde do `mail.ResendMailer`: um `POST` com formulário e um
// `http.Client` com prazo. A dependência externa de um alarme é a coisa que
// menos se quer atualizar às pressas.
type PushoverNotifier struct {
	Token string // a chave da aplicação, 30 caracteres
	User  string // a chave do usuário ou do grupo, 30 caracteres
	Env   string // rótulo do ambiente no título ("prod", "local")
	HTTP  *http.Client
}

// NewPushover monta o driver com o prazo de sempre.
func NewPushover(token, user, env string) PushoverNotifier {
	return PushoverNotifier{
		Token: token,
		User:  user,
		Env:   env,
		HTTP:  &http.Client{Timeout: 10 * time.Second},
	}
}

// prioridade traduz a severidade para a escala do Pushover.
//
// `1` (alta) fura o horário silencioso do aparelho, que é o ponto de existir
// uma severidade grave. **Não uso `2`** — a emergência, que repete até alguém
// confirmar e exige `retry`/`expire`: um
// alarme que insiste às 3h da manhã ensina a desligar o alarme. No dia em
// que valer, é aqui que muda, mais os dois campos no formulário.
func priority(in Incident) string {
	if in.Resolved {
		// Recuperação nunca fura o silêncio. Quem foi acordado pela queda já
		// está de pé; quem não foi lê de manhã.
		return "0"
	}
	if in.Severity == Critical {
		return "1"
	}
	return "0"
}

// mensagem é o corpo que vai ao Pushover, e ela nunca vai em branco.
//
// **A API recusa com 400 e "message cannot be blank"**: um incidente só com título não chega.
//
// A guarda fica **aqui**, e não só em quem chama: a regra é do Pushover, e a
// próxima chave de incidente escrita daqui a um ano não vai lembrar dela.
func message(in Incident) string {
	if m := strings.TrimSpace(in.Body); m != "" {
		return m
	}
	// O título dito duas vezes é feio; um alarme que não chega é pior.
	if t := strings.TrimSpace(in.Title); t != "" {
		return t
	}
	return "(no details)"
}

func (n PushoverNotifier) Notify(ctx context.Context, in Incident) error {
	form := url.Values{}
	form.Set("token", n.Token)
	form.Set("user", n.User)
	form.Set("title", truncate(prefix(n.Env, in), maxTitle))
	form.Set("message", truncate(message(in), maxMessage))
	form.Set("priority", priority(in))
	if in.URL != "" {
		form.Set("url", truncate(in.URL, maxURL))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		pushoverEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("building the pushover request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := n.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("sending to pushover: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK {
		return nil
	}

	// O Pushover explica a recusa no corpo, e a explicação é a diferença entre
	// "a chave está errada" e "acabou a cota do mês". Sem ela, um alarme que
	// não chega vira investigação.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("pushover rejected it for quota (429): %s", reasons(body))
	}
	return fmt.Errorf("pushover returned %d: %s", resp.StatusCode, reasons(body))
}

// motivos extrai a lista de erros da resposta, e devolve o corpo cru quando ela
// não vem no formato esperado.
func reasons(body []byte) string {
	var r struct {
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal(body, &r); err == nil && len(r.Errors) > 0 {
		return strings.Join(r.Errors, "; ")
	}
	return strconv.Quote(string(body))
}
