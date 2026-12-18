// Package authz decide quem pode o quê. É o **único** lugar: handler nenhum
// compara papel por conta própria, e a tela só esconde botão — quem barra é
// daqui.
//
// O modelo é de permissões, e não de cargos: `publish` diz o que a pessoa faz, e
// não quem ela é. `admin` é superset de todas.
//
// Papel não entra no JWT de propósito: ele é lido a cada requisição, para que
// revogar valha na hora.
package authz

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// Actor é quem está pedindo.
type Actor struct {
	UserID uuid.UUID
	Roles  []sqlc.Role
}

// Anonymous é quem não tem conta, ou não entrou nela.
var Anonymous = Actor{}

// HasAnyRole diz se o ator tem alguma das permissões, sem aplicar o superset.
func (a Actor) HasAnyRole(roles ...sqlc.Role) bool {
	return slices.ContainsFunc(roles, func(r sqlc.Role) bool { return slices.Contains(a.Roles, r) })
}

// can aplica o superset: Administrar pode tudo.
func (a Actor) can(role sqlc.Role) bool { return a.HasAnyRole(sqlc.RoleAdmin, role) }

// CanAdminister: configurar o app e ligar bandeiras.
func (a Actor) CanAdminister() bool { return a.can(sqlc.RoleAdmin) }

// CanPublish: escrever e apagar avisos.
func (a Actor) CanPublish() bool { return a.can(sqlc.RolePublish) }

// CanTest: abrir o caderno de testes (ADR 03).
func (a Actor) CanTest() bool { return a.can(sqlc.RoleTests) }

// Querier é o que o Loader precisa do banco.
type Querier interface {
	ListUserRoles(ctx context.Context, userID uuid.UUID) ([]sqlc.Role, error)
}

// Loader monta o Actor de um usuário.
type Loader struct{ q Querier }

func NewLoader(q Querier) *Loader { return &Loader{q: q} }

func (l *Loader) ActorFor(ctx context.Context, u sqlc.User) (Actor, error) {
	roles, err := l.q.ListUserRoles(ctx, u.ID)
	if err != nil {
		return Anonymous, err
	}
	return Actor{UserID: u.ID, Roles: roles}, nil
}
