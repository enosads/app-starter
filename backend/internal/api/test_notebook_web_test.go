package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/google/uuid"
)

// O cookie do notebook é a sessão inteira do site: quem forja um vira testador.
func TestNotebookCookieRejectsForgery(t *testing.T) {
	s := &Server{sessionSecret: []byte("test-secret")}
	id := uuid.New()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	v := s.notebookCookieValue(id, now.Add(time.Hour))

	if got, ok := s.notebookCookieUser(v, now); !ok || got != id {
		t.Fatalf("a good cookie did not come back: %v %v", got, ok)
	}
	if _, ok := s.notebookCookieUser(v, now.Add(2*time.Hour)); ok {
		t.Error("an expired cookie was accepted")
	}
	other := &Server{sessionSecret: []byte("another-secret")}
	if _, ok := other.notebookCookieUser(v, now); ok {
		t.Error("a cookie signed with another key was accepted")
	}
	payload, sig, _ := strings.Cut(v, ".")
	forged := s.notebookCookieValue(uuid.New(), now.Add(time.Hour))
	forgedPayload, _, _ := strings.Cut(forged, ".")
	if _, ok := s.notebookCookieUser(forgedPayload+"."+sig, now); ok {
		t.Error("changing the user while keeping the signature was accepted")
	}
	for _, bad := range []string{"", ".", payload, "x." + sig, payload + ".x"} {
		if _, ok := s.notebookCookieUser(bad, now); ok {
			t.Errorf("value %q was accepted", bad)
		}
	}
}

// A página não carrega script: a CSP é a das páginas públicas, sem script-src.
func TestNotebookTemplatesHaveNoScript(t *testing.T) {
	if strings.Contains(strings.ToLower(notebookTemplate), "<script") {
		t.Fatal("the notebook gained a <script>; the CSP of the public pages would not let it run")
	}
}

// O destaque "sem permissão" compara o `needs` do caso com o papel de quem
// testa. Admin é superset e nunca recebe destaque; exigência que não é
// permissão (aparelho, segunda conta) não entra.
func TestMissingPermissions(t *testing.T) {
	needs := []string{"permission:publish", "second-account", "permission:tests"}
	cases := []struct {
		name  string
		roles []sqlc.Role
		want  []string
	}{
		{"with none", nil, []string{"Publish", "Tests"}},
		{"with one", []sqlc.Role{sqlc.RolePublish}, []string{"Tests"}},
		{"with both", []sqlc.Role{sqlc.RolePublish, sqlc.RoleTests}, nil},
		{"is admin", []sqlc.Role{sqlc.RoleAdmin}, nil},
	}
	for _, c := range cases {
		got := missingPermissions(authz.Actor{Roles: c.roles}, needs)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
