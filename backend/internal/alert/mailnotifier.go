package alert

import (
	"context"
	"fmt"

	"github.com/enosads/app-starter/backend/internal/mail"
)

// MailNotifier é o segundo canal: e-mail, pelo Resend que já existe.
//
// Ele existe porque **dois canais independentes é o mínimo de um alarme**. O
// push do Pushover chega em segundos e é o que acorda; o e-mail é o que
// sobrevive a uma conta suspensa, a uma cota estourada e a um aparelho
// esquecido em casa. Nenhum dos dois é confiável sozinho, e os dois falharem ao
// mesmo tempo é bem menos provável que qualquer um falhar.
//
// Ele **embrulha** o `mail.Mailer` em vez de reimplementar o Resend: o driver
// por credencial já foi escolhido no `main.go`, e em desenvolvimento isso
// significa que o segundo canal também cai no log, de graça.
type MailNotifier struct {
	Mailer mail.Mailer
	To     string
	Env    string
}

func (n MailNotifier) Notify(ctx context.Context, in Incident) error {
	if n.To == "" {
		return fmt.Errorf("sem destinatário para o incidente %q", in.Key)
	}
	subject := prefix(n.Env, in)
	body := in.Body
	if in.URL != "" {
		body += "\n\n" + in.URL
	}
	// A chave entra no corpo porque é ela que liga esta mensagem à próxima —
	// "resolvido" de um incidente que ninguém reconhece não resolve nada.
	body += "\n\n—\nincidente: " + in.Key + " (" + in.Severity.String() + ")"
	if err := n.Mailer.Send(ctx, n.To, subject, body); err != nil {
		return fmt.Errorf("e-mail do incidente %q: %w", in.Key, err)
	}
	return nil
}
