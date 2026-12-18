package api

import (
	"net/http"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/enosads/app-starter/backend/internal/i18n"
)

// Documentação da API. O OpenAPI 3.1 é gerado a partir dos próprios tipos Go
// das operações, então a documentação não tem como divergir do código.
//
// Disponível em:
//   - /docs         interface de leitura
//   - /openapi.json OpenAPI 3.1 em JSON
//   - /openapi.yaml OpenAPI 3.1 em YAML

const (
	securityBearer = "bearer"
	// Versão da documentação — suba junto com mudanças de contrato.
	apiVersion = "0.1.0"
)

func openAPIConfig() huma.Config {
	config := huma.DefaultConfig("Starter API", apiVersion)
	config.Info.Description = "Application API.\n\n" +
		"**Open gate**: the routes that read public content have *optional* " +
		"authentication — sending an invalid token, or none, is not an error, it only " +
		"limits what is returned. Writing and interacting require an account."
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		securityBearer: {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "Access token returned by /v1/auth/login, /v1/auth/register or /v1/auth/refresh.",
		},
	}
	// A ordem aqui é a ordem da navegação na documentação: primeiro o que se
	// usa todo dia, e as rotas de infraestrutura por último.
	config.Tags = []*huma.Tag{
		{Name: tagApp, Description: "What the app fetches on boot, and the feature flags."},
		{Name: tagAuth, Description: "Sign-up, sign-in, session and password recovery."},
		{Name: tagProfile, Description: "Data and deletion of the authenticated account."},
		{Name: tagNotes, Description: "The example slice: public reading, writing with permission."},
		{Name: tagMedia, Description: "Photo upload: the API signs the URL and the app uploads straight to the bucket."},
		{Name: tagTests, Description: "The test notebook (ADR 03): catalog, runs and marks."},
		{Name: tagDev, Description: "Infrastructure and conveniences that only exist outside production."},
	}

	config.DocsPath = "/docs"
	config.DocsRenderer = huma.DocsRendererScalar

	// O hook padrão injeta um campo "$schema" em toda resposta, apontando para
	// a URL do próprio servidor. Os apps ignorariam o campo, mas ele suja o
	// contrato e vaza o host — e nada depende dele.
	config.CreateHooks = nil
	config.Transformers = append(config.Transformers, translateProblem)

	return config
}

// translateProblem traduz todo erro na saída, pelo `Accept-Language` do pedido (ADR 11).
func translateProblem(ctx huma.Context, _ string, v any) (any, error) {
	problem, ok := v.(*huma.ErrorModel)
	if !ok {
		return v, nil
	}
	lang := i18n.Default.Language(ctx.Header("Accept-Language"))
	// Uma cópia: o erro pode ser uma variável do pacote, dividida entre pedidos.
	translated := *problem
	translated.Title = i18n.Default.Translate(lang, problem.Title)
	translated.Detail = i18n.Default.Translate(lang, problem.Detail)
	return &translated, nil
}

// Os erros seguem o RFC 9457 (Problem Details), que é o formato nativo do
// Huma, servido como application/problem+json:
//
//	{
//	  "type":   "/errors/invalid-credentials",
//	  "title":  "Não autenticado",
//	  "status": 401,
//	  "detail": "e-mail ou senha incorretos",
//	  "errors": [{"message": "...", "location": "body.email"}]
//	}
//
// O "type" carrega o código estável do erro — é o slot que o RFC reserva para
// identificar o tipo do problema, então não precisamos de um campo próprio.
// O "detail" é a mensagem que o app exibe ao usuário, e o
// "errors" aponta o campo exato que falhou, o que o formato anterior não
// conseguia expressar.

const problemTypePrefix = "/errors/"

// problemType converte o código do erro (snake_case) na URI de tipo do RFC.
func problemType(code string) string {
	return problemTypePrefix + strings.ReplaceAll(code, "_", "-")
}

// errorf monta um erro no formato Problem Details.
func errorf(status int, code, message string) huma.StatusError {
	return &huma.ErrorModel{
		Type:   problemType(code),
		Title:  problemTitle(status),
		Status: status,
		Detail: message,
	}
}

// useCompatibleErrors ajusta os erros que o próprio Huma gera (validação de
// corpo, rota inexistente, método não permitido): traduz a mensagem, que vem
// em inglês, e preenche o type, que por padrão fica vazio.
var useCompatibleErrors = sync.OnceFunc(func() {
	defaultNewError := huma.NewError
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		err := defaultNewError(status, translateMessage(message), errs...)
		if model, ok := err.(*huma.ErrorModel); ok {
			model.Type = problemType(defaultErrorCode(status))
			model.Title = problemTitle(status)
		}
		return err
	}
})

// problemTitle é o resumo estável do tipo de problema. Fica no nível do status
// porque não muda entre ocorrências, como o RFC pede — o que varia é o detail.
func problemTitle(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "Invalid request"
	case http.StatusUnauthorized:
		return "Not authenticated"
	case http.StatusForbidden:
		return "No permission"
	case http.StatusNotFound:
		return "Not found"
	case http.StatusConflict:
		return "Conflict"
	case http.StatusUnprocessableEntity:
		return "Invalid data"
	case http.StatusTooManyRequests:
		return "Too many attempts"
	case http.StatusServiceUnavailable:
		return "Service unavailable"
	default:
		return "Internal error"
	}
}

// translateMessage troca as mensagens que o Huma gera internamente, em inglês,
// pelas nossas: o resto da API responde com frases escritas para a tela e os
// apps exibem essa mensagem direto ao usuário. O detalhe técnico de cada campo
// continua em errors[], que é para quem está integrando.
func translateMessage(message string) string {
	switch message {
	case "validation failed":
		return "the data sent is invalid"
	case "request body is too large", "request body too large":
		return "the content sent is too large"
	case "not found":
		return "not found"
	case "method not allowed":
		return "method not allowed for this route"
	default:
		return message
	}
}

// asHumaMiddleware adapta um middleware net/http para o formato do Huma, para
// os middlewares da casa (autenticação e rate limit) continuarem sendo a única
// fonte de verdade, sem uma segunda implementação para conviver com o Huma.
//
// Se o middleware responder sozinho — 401, 429 —, ele simplesmente não chama o
// next, e a operação nunca roda. As mudanças que ele fizer no contexto do
// request (como o usuário autenticado) são repassadas adiante.
func asHumaMiddleware(mw func(http.Handler) http.Handler) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		mw(http.HandlerFunc(func(_ http.ResponseWriter, inner *http.Request) {
			next(huma.WithContext(ctx, inner.Context()))
		})).ServeHTTP(w, r)
	}
}

// defaultErrorCode dá um código aos erros que o Huma gera sozinho, para o
// cliente não receber um code vazio.
func defaultErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request"
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusUnprocessableEntity:
		return "validation"
	case http.StatusTooManyRequests:
		return "too_many_requests"
	default:
		return "internal_error"
	}
}
