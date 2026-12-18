package api

import (
	"context"
	"net/http"
	"strings"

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
	Key  string `path:"key" example:"note_share" doc:"A chave da bandeira. Só as que o servidor conhece; qualquer outra responde 422"`
	Body struct {
		Enabled bool `json:"enabled" doc:"Liga ou desliga o recurso para **todo mundo**"`
	}
}

type featureFlagOutput struct {
	Body struct {
		Key     string `json:"key"`
		Enabled bool   `json:"enabled"`
	}
}

// putFeatureFlag liga ou desliga uma bandeira para todo mundo. Exige
// **Administrar**.
func (s *Server) putFeatureFlag(
	ctx context.Context, in *putFeatureFlagInput,
) (*featureFlagOutput, error) {
	actor, err := s.actorFrom(ctx)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if !actor.CanAdminister() {
		return nil, errorf(http.StatusForbidden, "forbidden",
			"você não tem permissão para ligar e desligar recursos do app")
	}

	key := strings.TrimSpace(in.Key)
	if !isKnownFlag(key) {
		if len(knownFlags) == 0 {
			return nil, validationError("recurso desconhecido: " + key +
				". Este servidor não tem nenhuma bandeira de recurso no momento")
		}
		return nil, validationError(
			"recurso desconhecido: " + key +
				". Os que existem são: " + strings.Join(knownFlags, ", "),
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
		s.log.Warn("não foi possível ler as bandeiras de recurso", "err", err)
		return map[string]bool{}
	}
	out := make(map[string]bool, len(rows))
	for _, f := range rows {
		out[f.Key] = f.Enabled
	}
	return out
}
