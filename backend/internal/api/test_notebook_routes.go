package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// testNotebookRoutes registra as rotas: o test notebook (ADR 03).
func (s *Server) testNotebookRoutes(api huma.API) {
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
}
