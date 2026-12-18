package api

import (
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
	tagAuth    = "Autenticação"
	tagProfile = "Perfil"
	tagNotes   = "Avisos"
	tagMedia   = "Mídia"
	tagTests   = "Caderno de testes"
	tagDev     = "Desenvolvimento"
)

// requiresAuth marca a operação como autenticada na documentação. A checagem
// real continua sendo o middleware authenticated, no nível do chi.
var requiresAuth = []map[string][]string{{securityBearer: {}}}

// Router monta as rotas. O teste de paridade do Android lê os blocos
// `huma.Operation{` deste arquivo: mantenha a forma ao acrescentar uma rota.
func (s *Server) Router() http.Handler {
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

	// Limites por IP: login um pouco mais folgado que cadastro e senha. Em dev os
	// limites são desligados (s.relaxLimits).
	loginLimit := s.rateLimit(rate.Every(6*time.Second), 10)
	registerLimit := s.rateLimit(rate.Every(12*time.Second), 5)
	passwordLimit := s.rateLimit(rate.Every(1*time.Minute), 3)
	// A leitura pública recebe tráfego anônimo: serve só para barrar abuso.
	publicReadLimit := s.rateLimit(rate.Every(200*time.Millisecond), 60)

	// As páginas do caderno, fora do Huma porque devolvem HTML. Registradas
	// depois dos limitadores: a entrada troca código, e código se adivinha.
	s.testNotebookWebRoutes(r, publicReadLimit)

	huma.Register(api, huma.Operation{
		OperationID: "healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Verificação de saúde",
		Description: "Liveness: diz se o processo está de pé, e **não toca o banco** de propósito (ADR 02).",
		Tags:        []string{tagDev},
	}, s.healthz)

	huma.Register(api, huma.Operation{
		OperationID: "readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Verificação de prontidão",
		Description: "Readiness: o banco responde, o schema é o deste binário, o pool tem folga e os workers estão batendo. Responde **503** quando não (ADR 02).\n\n" +
			"O retrato é o da última passada do vigia: a rota é pública e não abre conexão por chamada.",
		Tags: []string{tagDev},
	}, s.readyz)

	huma.Register(api, huma.Operation{
		OperationID: "get-app",
		Method:      http.MethodGet,
		Path:        "/v1/app",
		Summary:     "O que o app busca no boot",
		Description: "**Pública, sem login.** Traz as bandeiras de recurso. Chave ausente quer dizer que vale o valor de fábrica do app.",
		Tags:        []string{tagApp},
		Middlewares: huma.Middlewares{asHumaMiddleware(publicReadLimit)},
	}, s.getApp)

	huma.Register(api, huma.Operation{
		OperationID: "put-feature-flag",
		Method:      http.MethodPut,
		Path:        "/v1/features/{key}",
		Summary:     "Ligar ou desligar um recurso do app",
		Description: "Exige **Administrar**. A bandeira é de **apresentação, e só**: desligada, ela esconde a tela — não revoga permissão nem some com rota.\n\n" +
			"Chave que o servidor não conhece responde **422**. A leitura é o `features` do `GET /v1/app`.",
		Tags:        []string{tagApp},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.putFeatureFlag)

	// --- autenticação ---

	huma.Register(api, huma.Operation{
		OperationID:   "register",
		Method:        http.MethodPost,
		Path:          "/v1/auth/register",
		Summary:       "Criar conta",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(registerLimit)},
	}, s.register)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/v1/auth/login",
		Summary:     "Entrar com e-mail e senha",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(loginLimit)},
	}, s.login)

	huma.Register(api, huma.Operation{
		OperationID: "refresh-session",
		Method:      http.MethodPost,
		Path:        "/v1/auth/refresh",
		Summary:     "Renovar a sessão",
		Description: "O refresh token é rotacionado a cada uso. Reusar um token já rotacionado revoga todas as sessões (detecção de roubo).",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(loginLimit)},
	}, s.refresh)

	huma.Register(api, huma.Operation{
		OperationID:   "forgot-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/forgot",
		Summary:       "Pedir código de recuperação",
		Description:   "Responde 204 mesmo para e-mail inexistente, para não revelar quem tem conta.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(passwordLimit)},
	}, s.forgotPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "reset-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/reset",
		Summary:       "Trocar a senha com o código",
		Description:   "Código errado ou expirado responde 400.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(passwordLimit)},
	}, s.resetPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/v1/auth/logout",
		Summary:       "Sair",
		Description:   "Revoga o refresh token informado.",
		Tags:          []string{tagAuth},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.logout)

	// --- perfil ---

	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/v1/me",
		Summary:     "Dados da conta autenticada",
		Description: "Inclui as **permissões**. É com `roles` que o app decide esconder as ações de gestão — a permissão de verdade é sempre checada aqui.",
		Tags:        []string{tagProfile},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.me)

	huma.Register(api, huma.Operation{
		OperationID:   "change-password",
		Method:        http.MethodPut,
		Path:          "/v1/me/password",
		Summary:       "Trocar a senha",
		Description:   "Derruba todas as sessões, inclusive a de quem pediu.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.changePassword)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-me",
		Method:        http.MethodDelete,
		Path:          "/v1/me",
		Summary:       "Excluir a conta",
		Description:   "Anonimiza a conta e derruba as sessões. Exige a senha quando a conta tem uma.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.deleteMe)

	// --- avisos (a fatia de exemplo) ---

	huma.Register(api, huma.Operation{
		OperationID: "list-notes",
		Method:      http.MethodGet,
		Path:        "/v1/notes",
		Summary:     "Listar os avisos",
		Description: "**Pública, sem login.** Da mais nova para a mais velha, paginada por cursor.",
		Tags:        []string{tagNotes},
		Middlewares: huma.Middlewares{asHumaMiddleware(publicReadLimit), asHumaMiddleware(s.optionalAuth)},
	}, s.listNotes)

	huma.Register(api, huma.Operation{
		OperationID:   "create-note",
		Method:        http.MethodPost,
		Path:          "/v1/notes",
		Summary:       "Publicar um aviso",
		Description:   "Exige **Publicar**.",
		Tags:          []string{tagNotes},
		Security:      requiresAuth,
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createNote)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-note",
		Method:        http.MethodDelete,
		Path:          "/v1/notes/{id}",
		Summary:       "Apagar um aviso",
		Description:   "Exige **Publicar**.",
		Tags:          []string{tagNotes},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.deleteNote)

	// --- mídia ---

	huma.Register(api, huma.Operation{
		OperationID: "presign-media",
		Method:      http.MethodPost,
		Path:        "/v1/media/presign",
		Summary:     "Assinar o envio de arquivos",
		Description: "Devolve a URL assinada de cada arquivo. O app faz o PUT direto no bucket e manda de volta só a `key`.",
		Tags:        []string{tagMedia},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.presignMedia)

	// --- o caderno de testes (ADR 03) ---
	// Tudo exige a permissão **Testes**, até o catálogo: ele descreve o app por
	// dentro, com conta de teste e caminho de permissão.

	huma.Register(api, huma.Operation{
		OperationID: "get-test-catalog",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/catalog",
		Summary:     "Ler o catálogo de casos",
		Description: "Exige **Testes**. Os casos são YAML versionado e embutido no binário " +
			"(`backend/testnotebook/cases/`), na ordem das abas. Cada caso traz o `hash` do texto: " +
			"é ele que a marca guarda.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.getTestCatalog)

	huma.Register(api, huma.Operation{
		OperationID: "list-test-runs",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/runs",
		Summary:     "Listar as rodadas",
		Description: "Exige **Testes**. A mais recente primeiro, com as contagens de marca.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.listTestRuns)

	huma.Register(api, huma.Operation{
		OperationID:   "create-test-run",
		Method:        http.MethodPost,
		Path:          "/v1/test-notebook/runs",
		Summary:       "Abrir uma rodada",
		DefaultStatus: http.StatusCreated,
		Description: "Exige **Testes**. A rodada é uma passada pelo caderno, com os builds que foram " +
			"testados. Pode haver mais de uma aberta: o ensaio de uma fatia não espera a passada do mês.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "get-test-run",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/runs/{id}",
		Summary:     "Ler uma rodada e as marcas",
		Description: "Exige **Testes**. Cada marca diz se ainda vale: `retest` é `changed` quando o " +
			"texto do caso mudou depois dela, e `touched` quando uma mudança declarada em " +
			"`backend/testnotebook/touched/` chegou ao servidor depois dela.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.getTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "close-test-run",
		Method:      http.MethodPost,
		Path:        "/v1/test-notebook/runs/{id}/close",
		Summary:     "Fechar uma rodada",
		Description: "Exige **Testes**. Rodada fechada é só leitura e fica no histórico. Fechar de " +
			"novo responde 409 `run_closed`, sem trocar quem fechou.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.closeTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "mark-test-result",
		Method:      http.MethodPut,
		Path:        "/v1/test-notebook/runs/{id}/results",
		Summary:     "Marcar um caso",
		Description: "Exige **Testes**. A marca é por rodada, caso, plataforma e **testador**: " +
			"remarcar substitui a sua, e não mexe na de outra pessoa.\n\n" +
			"Erro sem comentário responde 422 `comment_required` — o comentário é o que diz o que " +
			"se esperava, e o banco também recusa. Caso que não existe responde 422 " +
			"`unknown_case`; plataforma que o caso não tem, 422 `wrong_platform`; rodada " +
			"fechada, 409 `run_closed`.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.markTestResult)

	huma.Register(api, huma.Operation{
		OperationID:   "create-test-sign-in-code",
		Method:        http.MethodPost,
		Path:          "/v1/test-notebook/sign-in-code",
		Summary:       "Gerar o código de entrada no caderno",
		DefaultStatus: http.StatusCreated,
		Description: "Exige **Testes**. O app troca a sessão dele por um código de **uso único** que " +
			"vale **60 segundos**, e abre o navegador no caderno com ele (ADR 03). O servidor " +
			"guarda só o hash.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createTestSignInCode)

	// --- desenvolvimento ---

	if s.devRoutes {
		huma.Register(api, huma.Operation{
			OperationID:   "dev-promote",
			Method:        http.MethodPost,
			Path:          "/v1/dev/promote",
			Summary:       "Conceder uma permissão à própria conta",
			Description:   "Só existe com `ENV=dev`.",
			Tags:          []string{tagDev},
			Security:      requiresAuth,
			DefaultStatus: http.StatusNoContent,
			Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
		}, s.devPromote)
		s.devMediaRoutes(r)
	}

	return r
}

// rateLimit devolve o middleware de rate limit, ou um passa-tudo quando os
// limites estão relaxados (dev/testes locais).
func (s *Server) rateLimit(r rate.Limit, burst int) func(http.Handler) http.Handler {
	if s.relaxLimits {
		return func(next http.Handler) http.Handler { return next }
	}
	return limitByIP(r, burst)
}
