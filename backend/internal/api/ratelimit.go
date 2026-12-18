package api

import (
	"net"
	"net/http"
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

func clientIP(r *http.Request) string {
	// Fly.io coloca o IP real em Fly-Client-IP; X-Forwarded-For como fallback.
	if ip := r.Header.Get("Fly-Client-IP"); ip != "" {
		return ip
	}
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitByIP devolve um middleware que limita requisições por IP de origem.
func limitByIP(r rate.Limit, burst int) func(http.Handler) http.Handler {
	l := newLimiter(r, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if !l.allow(clientIP(req)) {
				writeError(w, http.StatusTooManyRequests, "too_many_requests",
					"muitas tentativas, aguarde um pouco e tente de novo")
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}
