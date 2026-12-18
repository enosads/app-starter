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
	tagAuth    = "Authentication"
	tagProfile = "Profile"
	tagNotes   = "Notes"
	tagMedia   = "Media"
	tagTests   = "Test notebook"
	tagDev     = "Development"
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

	// As páginas do notebook, fora do Huma porque devolvem HTML. Registradas
	// depois dos limitadores: a entrada troca código, e código se adivinha.
	s.testNotebookWebRoutes(r, publicReadLimit)

	huma.Register(api, huma.Operation{
		OperationID: "healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Health check",
		Description: "Liveness: says whether the process is up, and **does not touch the database** on purpose (ADR 02).",
		Tags:        []string{tagDev},
	}, s.healthz)

	huma.Register(api, huma.Operation{
		OperationID: "readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness check",
		Description: "Readiness: the database answers, the schema is the one in this binary, the pool has room and the workers are beating. Returns **503** when not (ADR 02).\n\n" +
			"The snapshot is from the monitor's last pass: the route is public and opens no connection per call.",
		Tags: []string{tagDev},
	}, s.readyz)

	huma.Register(api, huma.Operation{
		OperationID: "get-app",
		Method:      http.MethodGet,
		Path:        "/v1/app",
		Summary:     "What the app fetches on boot",
		Description: "**Public, no sign-in.** Brings the feature flags. A missing key means the app's factory value applies.",
		Tags:        []string{tagApp},
		Middlewares: huma.Middlewares{asHumaMiddleware(publicReadLimit)},
	}, s.getApp)

	huma.Register(api, huma.Operation{
		OperationID: "put-feature-flag",
		Method:      http.MethodPut,
		Path:        "/v1/features/{key}",
		Summary:     "Turn an app feature on or off",
		Description: "Requires **Admin**. The flag is **presentation only**: when off, it hides the screen — it does not revoke permissions or remove routes.\n\n" +
			"A key the server does not know returns **422**. Read them from `features` in `GET /v1/app`.",
		Tags:        []string{tagApp},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.putFeatureFlag)

	// --- autenticação ---

	huma.Register(api, huma.Operation{
		OperationID:   "register",
		Method:        http.MethodPost,
		Path:          "/v1/auth/register",
		Summary:       "Create account",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(registerLimit)},
	}, s.register)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/v1/auth/login",
		Summary:     "Sign in with email and password",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(loginLimit)},
	}, s.login)

	huma.Register(api, huma.Operation{
		OperationID: "refresh-session",
		Method:      http.MethodPost,
		Path:        "/v1/auth/refresh",
		Summary:     "Renew the session",
		Description: "The refresh token is rotated on every use. Reusing an already rotated token revokes all sessions (theft detection).",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(loginLimit)},
	}, s.refresh)

	huma.Register(api, huma.Operation{
		OperationID:   "forgot-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/forgot",
		Summary:       "Request a recovery code",
		Description:   "Returns 204 even for an email that does not exist, so it does not reveal who has an account.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(passwordLimit)},
	}, s.forgotPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "reset-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/reset",
		Summary:       "Change the password with the code",
		Description:   "A wrong or expired code returns 400.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(passwordLimit)},
	}, s.resetPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/v1/auth/logout",
		Summary:       "Sign out",
		Description:   "Revokes the given refresh token.",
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
		Summary:     "Data of the authenticated account",
		Description: "Includes the **permissions**. The app uses `roles` to decide to hide management actions — the real permission is always checked here.",
		Tags:        []string{tagProfile},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.me)

	huma.Register(api, huma.Operation{
		OperationID:   "change-password",
		Method:        http.MethodPut,
		Path:          "/v1/me/password",
		Summary:       "Change the password",
		Description:   "Ends every session, including the one that asked.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.changePassword)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-me",
		Method:        http.MethodDelete,
		Path:          "/v1/me",
		Summary:       "Delete the account",
		Description:   "Anonymizes the account and ends its sessions. Requires the password when the account has one.",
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
		Summary:     "List the notes",
		Description: "**Public, no sign-in.** Newest first, paginated by cursor.",
		Tags:        []string{tagNotes},
		Middlewares: huma.Middlewares{asHumaMiddleware(publicReadLimit), asHumaMiddleware(s.optionalAuth)},
	}, s.listNotes)

	huma.Register(api, huma.Operation{
		OperationID:   "create-note",
		Method:        http.MethodPost,
		Path:          "/v1/notes",
		Summary:       "Publish a note",
		Description:   "Requires **Publish**.",
		Tags:          []string{tagNotes},
		Security:      requiresAuth,
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createNote)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-note",
		Method:        http.MethodDelete,
		Path:          "/v1/notes/{id}",
		Summary:       "Delete a note",
		Description:   "Requires **Publish**.",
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
		Summary:     "Sign the file upload",
		Description: "Returns the signed URL of each file. The app PUTs straight to the bucket and sends back only the `key`.",
		Tags:        []string{tagMedia},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.presignMedia)

	// --- o test notebook (ADR 03) ---
	// Tudo exige a permissão **Tests**, até o catálogo: ele descreve o app por
	// dentro, com conta de teste e caminho de permissão.

	huma.Register(api, huma.Operation{
		OperationID: "get-test-catalog",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/catalog",
		Summary:     "Read the case catalog",
		Description: "Requires **Tests**. The cases are versioned YAML embedded in the binary " +
			"(`backend/testnotebook/cases/`), in tab order. Each case carries the `hash` of its text: " +
			"that is what the mark stores.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.getTestCatalog)

	huma.Register(api, huma.Operation{
		OperationID: "list-test-runs",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/runs",
		Summary:     "List the runs",
		Description: "Requires **Tests**. Newest first, with the mark counts.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.listTestRuns)

	huma.Register(api, huma.Operation{
		OperationID:   "create-test-run",
		Method:        http.MethodPost,
		Path:          "/v1/test-notebook/runs",
		Summary:       "Open a run",
		DefaultStatus: http.StatusCreated,
		Description: "Requires **Tests**. A run is one pass through the notebook, with the builds that were " +
			"tested. More than one can be open: rehearsing a slice does not wait for the monthly pass.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "get-test-run",
		Method:      http.MethodGet,
		Path:        "/v1/test-notebook/runs/{id}",
		Summary:     "Read a run and its marks",
		Description: "Requires **Tests**. Each mark says whether it still holds: `retest` is `changed` when the " +
			"case text changed after it, and `touched` when a change declared in " +
			"`backend/testnotebook/touched/` reached the server after it.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.getTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "close-test-run",
		Method:      http.MethodPost,
		Path:        "/v1/test-notebook/runs/{id}/close",
		Summary:     "Close a run",
		Description: "Requires **Tests**. A closed run is read-only and stays in the history. Closing it " +
			"again returns 409 `run_closed`, without changing who closed it.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.closeTestRun)

	huma.Register(api, huma.Operation{
		OperationID: "mark-test-result",
		Method:      http.MethodPut,
		Path:        "/v1/test-notebook/runs/{id}/results",
		Summary:     "Mark a case",
		Description: "Requires **Tests**. A mark belongs to a run, case, platform and **tester**: " +
			"marking again replaces yours, and does not touch anyone else's.\n\n" +
			"A failure with no comment returns 422 `comment_required` — the comment says what was " +
			"expected, and the database refuses it too. A case that does not exist returns 422 " +
			"`unknown_case`; a platform the case does not have, 422 `wrong_platform`; a closed " +
			"run, 409 `run_closed`.",
		Tags:        []string{tagTests},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.markTestResult)

	huma.Register(api, huma.Operation{
		OperationID:   "create-test-sign-in-code",
		Method:        http.MethodPost,
		Path:          "/v1/test-notebook/sign-in-code",
		Summary:       "Create the notebook entry code",
		DefaultStatus: http.StatusCreated,
		Description: "Requires **Tests**. The app exchanges its session for a **single-use** code that " +
			"is valid for **60 seconds**, and opens the browser on the notebook with it (ADR 03). The " +
			"server stores only the hash.",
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
			Summary:       "Grant a permission to your own account",
			Description:   "Only exists with `ENV=dev`.",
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
	return limitByIP(r, burst, s.clientIPHeader)
}
