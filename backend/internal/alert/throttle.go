package alert

import (
	"context"
	"sort"
	"sync"
	"time"
)

// DefaultCooldown é o quanto o mesmo incidente espera para repetir.
//
// Quinze minutos é o meio-termo entre duas formas de falhar. Curto demais, e um
// pool saturado por meia hora manda sessenta pushes — que é como se ensina
// alguém a arrastar a notificação sem ler. Longo demais, e um incidente que
// piorou parece ter parado.
const DefaultCooldown = 15 * time.Minute

// Throttled é um `Notifier` que lembra o que já contou.
//
// Ele resolve duas coisas que o `Monitor` não deve saber fazer:
//
//  1. **Repetição.** O vigia olha a cada 30 s, e um problema que dura uma hora
//     é o mesmo problema em 120 leituras. Só a primeira de cada janela passa.
//  2. **Recuperação.** Quando o incidente some, sai um "resolvido" — mas
//     **apenas se ele tinha sido aberto**. Um "resolvido" sem queda anterior é
//     ruído, e ruído num alarme é o começo do fim da confiança nele.
//
// O estado é um mapa em memória, e isso é decisão: ver o comentário do pacote.
// Um alarme que precisa do banco para lembrar do que já contou fica mudo
// justamente no incidente que importa.
type Throttled struct {
	Next     Notifier
	Cooldown time.Duration
	// Agora existe para o teste poder andar com o relógio. Nulo é `time.Now`.
	Now func() time.Time

	mu   sync.Mutex
	open map[string]time.Time // chave → quando foi contado pela última vez
}

// NewThrottled embrulha um canal com a memória do que já foi dito.
func NewThrottled(next Notifier, cooldown time.Duration) *Throttled {
	if cooldown <= 0 {
		cooldown = DefaultCooldown
	}
	return &Throttled{Next: next, Cooldown: cooldown, open: map[string]time.Time{}}
}

func (t *Throttled) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Throttled) Notify(ctx context.Context, in Incident) error {
	t.mu.Lock()
	if t.open == nil {
		t.open = map[string]time.Time{}
	}
	lastBeat, isOpen := t.open[in.Key]
	now := t.now()

	var passes bool
	switch {
	case in.Ephemeral:
		// Acontecimento não abre nada: passa e não deixa rastro. Também não
		// entra no cooldown — quem manda um efêmero é quem já decidiu que
		// aquilo aconteceu uma vez.
		passes = true
	case in.Resolved:
		// Só resolve o que abriu.
		passes = isOpen
		if isOpen {
			delete(t.open, in.Key)
		}
	case !isOpen:
		passes = true
		t.open[in.Key] = now
	case now.Sub(lastBeat) >= t.Cooldown:
		passes = true
		t.open[in.Key] = now
	default:
		passes = false
	}
	t.mu.Unlock()

	if !passes {
		return nil
	}
	return t.Next.Notify(ctx, in)
}

// Abertos devolve as chaves dos incidentes em aberto, para o `/readyz` poder
// dizer o que o vigia está vendo neste instante.
func (t *Throttled) OpenKeys() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	keys := make([]string, 0, len(t.open))
	for k := range t.open {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
