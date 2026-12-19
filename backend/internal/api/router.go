package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
)

// Tags agrupam as operações na documentação.
const (
	tagApp     = "App"
	tagAuth    = "Authentication"
	tagProfile = "Profile"
	tagNotes   = "Notes"
	tagMedia   = "Media"
	tagAdmin   = "Administration"
	tagTests   = "Test notebook"
	tagDev     = "Development"
)

// requiresAuth marca a operação como autenticada na documentação. A checagem
// real continua sendo o middleware authenticated, no nível do chi.
var requiresAuth = []map[string][]string{{securityBearer: {}}}

// routeLimits são os limites por IP, um de cada para o servidor inteiro: limitador criado
// de novo em cada domínio contaria separado. Em dev vêm desligados (s.relaxLimits).
type routeLimits struct {
	login, register, password, publicRead, crash func(http.Handler) http.Handler
}

// Router monta o servidor. As rotas moram **no arquivo do domínio**, num método
// `<domínio>Routes`; aqui fica só a chamada. O teste de paridade do Android lê os blocos
// `huma.Operation{` de todos os arquivos desta pasta: mantenha a forma.
func (s *Server) Router() http.Handler {
	r, _ := s.build()
	return r
}

// OpenAPI é o contrato das rotas de produção, em JSON. Não toca em banco nem em rede.
func (s *Server) OpenAPI() ([]byte, error) {
	_, api := s.build()
	return json.MarshalIndent(api.OpenAPI(), "", "  ")
}

func (s *Server) build() (chi.Router, huma.API) {
	useCompatibleErrors()

	r := chi.NewRouter()
	r.Use(recoverPanic(s.log))
	// A taxa de 5xx é o sensor que vê o que o **usuário** vê.
	var countStatus func(int)
	if s.health != nil {
		countStatus = s.health.CountResponse
	}
	r.Use(logRequests(s.log, countStatus))

	api := humachi.New(r, openAPIConfig())

	limits := routeLimits{
		// Login um pouco mais folgado que cadastro e senha.
		login:    s.rateLimit(rate.Every(6*time.Second), 10),
		register: s.rateLimit(rate.Every(12*time.Second), 5),
		password: s.rateLimit(rate.Every(1*time.Minute), 3),
		// A leitura pública recebe tráfego anônimo: serve só para barrar abuso.
		publicRead: s.rateLimit(rate.Every(200*time.Millisecond), 60),
		crash:      s.rateLimit(rate.Every(1*time.Minute), 5),
	}

	// As páginas do notebook, fora do Huma porque devolvem HTML. Registradas
	// depois dos limitadores: a entrada troca código, e código se adivinha.
	s.testNotebookWebRoutes(r, limits.publicRead)

	s.legalRoutes(r, limits.publicRead)

	s.healthRoutes(api)
	s.appRoutes(api, limits)
	s.authRoutes(api, limits)
	s.profileRoutes(api, limits)
	s.pushRoutes(api)
	s.noteRoutes(api, limits)
	s.mediaRoutes(api)
	s.adminRoutes(api)
	s.crashRoutes(api, limits)
	s.testNotebookRoutes(api)
	s.developmentRoutes(api, r)
	return r, api
}

// rateLimit devolve o middleware de rate limit, ou um passa-tudo quando os
// limites estão relaxados (dev/testes locais).
func (s *Server) rateLimit(r rate.Limit, burst int) func(http.Handler) http.Handler {
	if s.relaxLimits {
		return func(next http.Handler) http.Handler { return next }
	}
	return limitByIP(r, burst, s.clientIPHeader)
}
