package api

import (
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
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
	config.Info.Description = "API do aplicativo.\n\n" +
		"**Portão aberto**: as rotas de leitura de conteúdo público têm autenticação " +
		"*opcional* — mandar um token inválido ou nenhum token não é erro, apenas " +
		"limita o que é devolvido. As rotas de escrita e de interação exigem conta."
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		securityBearer: {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "Access token devolvido por /v1/auth/login, /v1/auth/register ou /v1/auth/refresh.",
		},
	}
	// A ordem aqui é a ordem da navegação na documentação: primeiro o que se
	// usa todo dia, e as rotas de infraestrutura por último.
	config.Tags = []*huma.Tag{
		{Name: tagApp, Description: "O que o app busca no boot, e as bandeiras de recurso."},
		{Name: tagAuth, Description: "Cadastro, login, sessão e recuperação de senha."},
		{Name: tagProfile, Description: "Dados e exclusão da conta autenticada."},
		{Name: tagNotes, Description: "A fatia de exemplo: leitura pública, escrita com permissão."},
		{Name: tagMedia, Description: "Envio de fotos: a API assina a URL e o app sobe direto para o bucket."},
		{Name: tagTests, Description: "O caderno de testes (ADR 03): catálogo, rodadas e marcas."},
		{Name: tagDev, Description: "Infraestrutura e conveniências que só existem fora de produção."},
	}

	config.DocsPath = "/docs"
	config.DocsRenderer = huma.DocsRendererScalar

	// O hook padrão injeta um campo "$schema" em toda resposta, apontando para
	// a URL do próprio servidor. Os apps ignorariam o campo, mas ele suja o
	// contrato e vaza o host — e nada depende dele.
	config.CreateHooks = nil

	return config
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
// O "detail" é a mensagem em português que o app exibe ao usuário, e o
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
func useCompatibleErrors() {
	defaultNewError := huma.NewError
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		err := defaultNewError(status, translateMessage(message), errs...)
		if model, ok := err.(*huma.ErrorModel); ok {
			model.Type = problemType(defaultErrorCode(status))
			model.Title = problemTitle(status)
		}
		return err
	}
}

// problemTitle é o resumo estável do tipo de problema. Fica no nível do status
// porque não muda entre ocorrências, como o RFC pede — o que varia é o detail.
func problemTitle(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "Requisição inválida"
	case http.StatusUnauthorized:
		return "Não autenticado"
	case http.StatusForbidden:
		return "Sem permissão"
	case http.StatusNotFound:
		return "Não encontrado"
	case http.StatusConflict:
		return "Conflito"
	case http.StatusUnprocessableEntity:
		return "Dados inválidos"
	case http.StatusTooManyRequests:
		return "Muitas tentativas"
	case http.StatusServiceUnavailable:
		return "Serviço indisponível"
	default:
		return "Erro interno"
	}
}

// translateMessage troca as mensagens que o Huma gera internamente, em inglês,
// pelas equivalentes em português: o resto da API responde em português e os
// apps exibem essa mensagem direto ao usuário. O detalhe técnico de cada campo
// continua em errors[], que é para quem está integrando.
func translateMessage(message string) string {
	switch message {
	case "validation failed":
		return "os dados enviados são inválidos"
	case "request body is too large", "request body too large":
		return "o conteúdo enviado é grande demais"
	case "not found":
		return "não encontrado"
	case "method not allowed":
		return "método não permitido para esta rota"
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
