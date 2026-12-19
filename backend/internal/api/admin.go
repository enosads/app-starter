package api

// A administração, para quem tem `admin`: quem pode o quê, e as bandeiras. É o que tira do banco
// tudo o que vem depois da primeira permissão (docs/going-live.md).

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

const accountsPageSize = 30

// parseRole lê uma permissão concedível. Os testes leem os `case` daqui por
// regex: permissão nova entra como um `case` por linha, e também no `enum` do `devPromoteInput`.
func parseRole(raw string) (sqlc.Role, bool) {
	switch role := sqlc.Role(raw); role {
	case sqlc.RoleAdmin:
		return role, true
	case sqlc.RolePublish:
		return role, true
	case sqlc.RoleTests:
		return role, true
	default:
		return "", false
	}
}

// requireAdmin é o portão da administração.
func (s *Server) requireAdmin(ctx context.Context) (authz.Actor, error) {
	actor, err := s.actorFrom(ctx)
	if err != nil {
		return actor, businessError(s.log, err)
	}
	if !actor.CanAdminister() {
		return actor, errorf(http.StatusForbidden, "forbidden", "you do not have permission to manage the app")
	}
	return actor, nil
}

type accountJSON struct {
	ID       uuid.UUID `json:"id" format:"uuid"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	PhotoURL string    `json:"photo_url,omitempty"`
	Roles    []string  `json:"roles"`
}

type listAccountsInput struct {
	Query  string `query:"query" doc:"Part of the name or of the email"`
	Cursor string `query:"cursor" doc:"The next_cursor of the previous page. Opaque: do not build it by hand"`
}

type listAccountsOutput struct {
	Body struct {
		Accounts   []accountJSON `json:"accounts"`
		NextCursor string        `json:"next_cursor,omitempty" doc:"Missing on the last page"`
	}
}

func (s *Server) listAccounts(ctx context.Context, in *listAccountsInput) (*listAccountsOutput, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	at, id, err := decodeCursorDesc(in.Cursor)
	if err != nil {
		return nil, errorf(http.StatusBadRequest, "invalid_cursor", "invalid cursor")
	}
	rows, err := s.q.ListAccounts(ctx, sqlc.ListAccountsParams{
		Query: strings.TrimSpace(in.Query), BeforeAt: at, BeforeID: id, PageLimit: accountsPageSize + 1,
	})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	out := &listAccountsOutput{}
	if len(rows) > accountsPageSize {
		rows = rows[:accountsPageSize]
		last := rows[len(rows)-1].User
		out.Body.NextCursor = encodeCursor(last.CreatedAt, last.ID)
	}
	out.Body.Accounts = make([]accountJSON, 0, len(rows))
	for _, row := range rows {
		out.Body.Accounts = append(out.Body.Accounts, s.accountJSON(row.User, row.Roles))
	}
	return out, nil
}

func (s *Server) accountJSON(u sqlc.User, roles []string) accountJSON {
	return accountJSON{ID: u.ID, Name: u.Name, Email: u.Email, PhotoURL: s.photoURL(u), Roles: roles}
}

type accountRoleInput struct {
	ID   string `path:"id"`
	Role string `path:"role" example:"publish" doc:"The permission. Only the ones the server knows; any other returns 422"`
}

type accountOutput struct {
	Body accountJSON
}

func (s *Server) grantRole(ctx context.Context, in *accountRoleInput) (*accountOutput, error) {
	return s.changeRole(ctx, in, true)
}

func (s *Server) revokeRole(ctx context.Context, in *accountRoleInput) (*accountOutput, error) {
	return s.changeRole(ctx, in, false)
}

// changeRole vale na hora: a permissão é lida a cada requisição (ADR 04).
func (s *Server) changeRole(ctx context.Context, in *accountRoleInput, grant bool) (*accountOutput, error) {
	actor, err := s.requireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	role, ok := parseRole(in.Role)
	if !ok {
		return nil, validationError("invalid permission")
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, errorf(http.StatusNotFound, "not_found", "not found")
	}
	user, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	// Só outro admin tira o `admin` de alguém: assim o app nunca fica sem nenhum.
	if !grant && role == sqlc.RoleAdmin && id == actor.UserID {
		return nil, validationError("you cannot remove your own admin permission")
	}
	if grant {
		err = s.q.GrantUserRole(ctx, sqlc.GrantUserRoleParams{UserID: id, Role: role})
	} else {
		err = s.q.RevokeUserRole(ctx, sqlc.RevokeUserRoleParams{UserID: id, Role: role})
	}
	if err != nil {
		return nil, businessError(s.log, err)
	}
	// É o registro de quem mudou o quê.
	s.log.Info("permission changed", "by", actor.UserID, "user_id", id, "role", role, "granted", grant)
	roles := s.userRoles(ctx, user)
	slices.Sort(roles)
	return &accountOutput{Body: s.accountJSON(user, roles)}, nil
}

type featureJSON struct {
	Key     string `json:"key"`
	Enabled *bool  `json:"enabled,omitempty" doc:"Missing while nobody has set it: the app's factory value applies"`
}

type listFeaturesOutput struct {
	Body struct {
		Features []featureJSON `json:"features"`
	}
}

// listFeatures parte do que o servidor conhece, e não do que está gravado: é o que faz a bandeira
// nova aparecer para alguém ligar.
func (s *Server) listFeatures(ctx context.Context, _ *struct{}) (*listFeaturesOutput, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	stored := s.currentFlags(ctx)
	out := &listFeaturesOutput{}
	out.Body.Features = make([]featureJSON, 0, len(knownFlags))
	for _, key := range knownFlags {
		feature := featureJSON{Key: key}
		if enabled, ok := stored[key]; ok {
			feature.Enabled = &enabled
		}
		out.Body.Features = append(out.Body.Features, feature)
	}
	return out, nil
}

// adminRoutes registra as rotas: administração.
func (s *Server) adminRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-accounts",
		Method:      http.MethodGet,
		Path:        "/v1/admin/users",
		Summary:     "Find an account",
		Description: "Requires **Admin**. Newest first, paginated by cursor.",
		Tags:        []string{tagAdmin},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.listAccounts)

	huma.Register(api, huma.Operation{
		OperationID: "grant-role",
		Method:      http.MethodPut,
		Path:        "/v1/admin/users/{id}/roles/{role}",
		Summary:     "Give someone a permission",
		Description: "Requires **Admin**. Takes effect on the person's next request.",
		Tags:        []string{tagAdmin},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.grantRole)

	huma.Register(api, huma.Operation{
		OperationID: "revoke-role",
		Method:      http.MethodDelete,
		Path:        "/v1/admin/users/{id}/roles/{role}",
		Summary:     "Take a permission from someone",
		Description: "Requires **Admin**. Nobody removes their own `admin`: that returns **422**.",
		Tags:        []string{tagAdmin},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.revokeRole)

	huma.Register(api, huma.Operation{
		OperationID: "list-features",
		Method:      http.MethodGet,
		Path:        "/v1/admin/features",
		Summary:     "List the feature flags",
		Description: "Requires **Admin**. Every flag this server knows, set or not. To change one, `PUT /v1/features/{key}`.",
		Tags:        []string{tagAdmin},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.listFeatures)
}
