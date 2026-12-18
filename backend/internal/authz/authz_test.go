package authz

import (
	"slices"
	"testing"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// A matriz inteira, por extenso: permissão nova que esquecer o superset, ou que
// vazar para quem não a tem, cai aqui.
func TestPermissionMatrix(t *testing.T) {
	checks := map[string]func(Actor) bool{
		"administer": Actor.CanAdminister,
		"publish":    Actor.CanPublish,
		"test":       Actor.CanTest,
	}
	want := map[sqlc.Role][]string{
		sqlc.RoleAdmin:   {"administer", "publish", "test"},
		sqlc.RolePublish: {"publish"},
		sqlc.RoleTests:   {"test"},
	}
	for role, allowed := range want {
		actor := Actor{Roles: []sqlc.Role{role}}
		for name, check := range checks {
			expected := slices.Contains(allowed, name)
			if got := check(actor); got != expected {
				t.Errorf("%s → %s = %v, esperava %v", role, name, got, expected)
			}
		}
	}
	for name, check := range checks {
		if check(Anonymous) {
			t.Errorf("anônimo passou em %s", name)
		}
	}
}
