package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

func TestClientIPOnlyTrustsTheConfiguredHeader(t *testing.T) {
	const peer = "192.0.2.1"
	for name, c := range map[string]struct {
		configured string
		headers    http.Header
		want       string
	}{
		"no configuration ignores every header": {"", http.Header{
			"X-Forwarded-For": {"198.51.100.7"}, "Fly-Client-Ip": {"198.51.100.8"},
		}, peer},
		"another header is ignored":       {"Fly-Client-IP", http.Header{"X-Forwarded-For": {"198.51.100.7"}}, peer},
		"configured header":               {"Fly-Client-IP", http.Header{"Fly-Client-Ip": {"198.51.100.8"}}, "198.51.100.8"},
		"list keeps what the proxy added": {"X-Forwarded-For", http.Header{"X-Forwarded-For": {"1.1.1.1, 198.51.100.7"}}, "198.51.100.7"},
		"repeated header keeps the last":  {"X-Forwarded-For", http.Header{"X-Forwarded-For": {"1.1.1.1", "198.51.100.7"}}, "198.51.100.7"},
		"garbage falls back":              {"X-Forwarded-For", http.Header{"X-Forwarded-For": {"not-an-ip"}}, peer},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header = c.headers
			if got := clientIP(r, c.configured); got != c.want {
				t.Errorf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}

// Trocar o cabeçalho a cada pedido zerava o limite de tentativas de senha.
func TestRotatingTheHeaderDoesNotResetTheLimit(t *testing.T) {
	h := limitByIP(rate.Limit(0), 2, "")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	last := 0
	for _, ip := range []string{"1.1.1.1", "1.1.1.2", "1.1.1.3"} {
		r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
		r.Header.Set("X-Forwarded-For", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		last = rec.Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("third attempt = %d, want 429", last)
	}
}

// Sem esta linha, atrás da Fly todo mundo divide um limite só.
func TestFlyConfigNamesTheClientIPHeader(t *testing.T) {
	for _, file := range []string{"../../fly.toml", "../../fly.homolog.toml"} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "\n  CLIENT_IP_HEADER = \"Fly-Client-IP\"\n") {
			t.Errorf("%s does not set CLIENT_IP_HEADER", file)
		}
	}
}
