package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// As bandeiras de recurso.
//
// A bandeira é de **apresentação, e só**: ela esconde o botão, o card e o item
// de menu de um recurso — não revoga permissão nenhuma, não muda o que o backend
// serve e não some com a rota. Desligado ≠ revogado.
//
// A **leitura** não mora aqui: ela viaja no `features` do `GET /v1/app`, que o
// app já busca no boot e que é público.
//
// # A regra de quem apaga uma bandeira
//
// Uma bandeira existe para ser removida. Quando o recurso deixa de ser
// experimental — ou quando ele morre —, a limpeza é em **três** arquivos, e é
// tudo ou nada:
//
//  1. `knownFlags`, aqui;
//  2. o dicionário `factoryDefaults` em `ios/App/Sources/Core/Flags.swift`;
//  3. o mapa `factoryDefaults` em `android/.../data/Flags.kt`.
//
// Quem segura a regra é o `FlagParityTest` do Android, que compara os três
// conjuntos de chaves e falha quando um deles diverge.

// knownFlags é o conjunto que **este servidor** admite escrever.
//
// É este identificador que o teste de paridade lê por regex, e por isso ele é um
// literal com uma chave por linha — nada de construir a lista em execução.
//
// A **escrita** é fechada e a **leitura** é tolerante, de propósito: chave
// desconhecida no PUT responde 422, enquanto o app ignora em silêncio a chave
// que não conhece. É o que faz app antigo continuar de pé depois de uma bandeira
// nova, e app novo continuar de pé contra um servidor que ainda não a conhece.
var knownFlags = []string{
	"note_share",
}

func isKnownFlag(key string) bool {
	for _, c := range knownFlags {
		if c == key {
			return true
		}
	}
	return false
}

type putFeatureFlagInput struct {
	Key  string `path:"key" example:"note_share" doc:"The flag key. Only the ones the server knows; any other returns 422"`
	Body struct {
		Enabled bool `json:"enabled" doc:"Turns the feature on or off for **everyone**"`
	}
}

type featureFlagOutput struct {
	Body struct {
		Key     string `json:"key"`
		Enabled bool   `json:"enabled"`
	}
}

// putFeatureFlag liga ou desliga uma bandeira para todo mundo. Exige
// **Admin**.
func (s *Server) putFeatureFlag(
	ctx context.Context, in *putFeatureFlagInput,
) (*featureFlagOutput, error) {
	actor, err := s.actorFrom(ctx)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if !actor.CanAdminister() {
		return nil, errorf(http.StatusForbidden, "forbidden",
			"you do not have permission to turn app features on or off")
	}

	key := strings.TrimSpace(in.Key)
	if !isKnownFlag(key) {
		if len(knownFlags) == 0 {
			return nil, validationError("unknown feature: " + key +
				". This server has no feature flags at the moment")
		}
		return nil, validationError(
			"unknown feature: " + key +
				". The existing ones are: " + strings.Join(knownFlags, ", "),
		)
	}

	author := userIn(ctx).ID
	row, err := s.q.UpsertFeatureFlag(ctx, sqlc.UpsertFeatureFlagParams{
		Key: key, Enabled: in.Body.Enabled, UpdatedBy: &author,
	})
	if err != nil {
		return nil, businessError(s.log, err)
	}

	out := &featureFlagOutput{}
	out.Body.Key, out.Body.Enabled = row.Key, row.Enabled
	return out, nil
}

// currentFlags lê o que está gravado, para embutir no `GET /v1/app`.
//
// Falhar aqui **não derruba o boot do app**: o mapa volta vazio e o app
// cai nos valores de fábrica, que é exatamente o que ele faz contra um servidor
// que não conhece bandeira nenhuma. O portão aberto não pode fechar porque a
// tabela de bandeiras teve um soluço.
func (s *Server) currentFlags(ctx context.Context) map[string]bool {
	rows, err := s.q.ListFeatureFlags(ctx)
	if err != nil {
		s.log.Warn("could not read the feature flags", "err", err)
		return map[string]bool{}
	}
	out := make(map[string]bool, len(rows))
	for _, f := range rows {
		out[f.Key] = f.Enabled
	}
	return out
}

// appRoutes registra as rotas: app e bandeiras.
func (s *Server) appRoutes(api huma.API, limits routeLimits) {
	huma.Register(api, huma.Operation{
		OperationID: "get-app",
		Method:      http.MethodGet,
		Path:        "/v1/app",
		Summary:     "What the app fetches on boot",
		Description: "**Public, no sign-in.** Brings the feature flags. A missing key means the app's factory value applies.",
		Tags:        []string{tagApp},
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.publicRead)},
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
}
