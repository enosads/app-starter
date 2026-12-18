package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// limiter mantém um rate.Limiter por chave (IP, e-mail...), com limpeza
// periódica das entradas ociosas para não crescer sem limite.
type limiter struct {
	mu      sync.Mutex
	entries map[string]*rateEntry
	rate    rate.Limit
	burst   int
}

type rateEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func newLimiter(r rate.Limit, burst int) *limiter {
	l := &limiter{entries: map[string]*rateEntry{}, rate: r, burst: burst}
	go l.cleanup()
	return l
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		e = &rateEntry{limiter: rate.NewLimiter(l.rate, l.burst)}
		l.entries[key] = e
	}
	e.lastSeen = time.Now()
	return e.limiter.Allow()
}

func (l *limiter) cleanup() {
	for range time.Tick(10 * time.Minute) {
		l.mu.Lock()
		for key, e := range l.entries {
			if time.Since(e.lastSeen) > 30*time.Minute {
				delete(l.entries, key)
			}
		}
		l.mu.Unlock()
	}
}

// clientIP é a chave do limite. Cabeçalho qualquer pessoa escreve, então só vale o
// que a configuração nomeia (`CLIENT_IP_HEADER`), que tem de ser um que o **seu** proxy
// preenche. Sem ele, vale o endereço da conexão.
//
// Numa lista, como a do X-Forwarded-For, vale o **último** item: é o que o proxy
// acrescentou. Os anteriores vieram de fora, e trocá-los zeraria o limite.
func clientIP(r *http.Request, header string) string {
	if header != "" {
		if values := r.Header.Values(header); len(values) > 0 {
			list := strings.Split(values[len(values)-1], ",")
			if ip := net.ParseIP(strings.TrimSpace(list[len(list)-1])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitByIP devolve um middleware que limita requisições por IP de origem.
func limitByIP(r rate.Limit, burst int, header string) func(http.Handler) http.Handler {
	l := newLimiter(r, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !l.allow(clientIP(req, header)) {
				writeError(w, req, http.StatusTooManyRequests, "too_many_requests",
					"too many attempts, wait a moment and try again")
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}
