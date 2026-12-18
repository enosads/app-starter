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

// O cookie do caderno é a sessão inteira do site: quem forja um vira testador.
func TestNotebookCookieRejectsForgery(t *testing.T) {
	s := &Server{sessionSecret: []byte("segredo-de-teste")}
	id := uuid.New()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	v := s.notebookCookieValue(id, now.Add(time.Hour))

	if got, ok := s.notebookCookieUser(v, now); !ok || got != id {
		t.Fatalf("cookie bom não voltou: %v %v", got, ok)
	}
	if _, ok := s.notebookCookieUser(v, now.Add(2*time.Hour)); ok {
		t.Error("cookie vencido passou")
	}
	other := &Server{sessionSecret: []byte("outro-segredo")}
	if _, ok := other.notebookCookieUser(v, now); ok {
		t.Error("cookie de outra chave passou")
	}
	payload, sig, _ := strings.Cut(v, ".")
	forged := s.notebookCookieValue(uuid.New(), now.Add(time.Hour))
	forgedPayload, _, _ := strings.Cut(forged, ".")
	if _, ok := s.notebookCookieUser(forgedPayload+"."+sig, now); ok {
		t.Error("trocar o usuário mantendo a assinatura passou")
	}
	for _, bad := range []string{"", ".", payload, "x." + sig, payload + ".x"} {
		if _, ok := s.notebookCookieUser(bad, now); ok {
			t.Errorf("valor %q passou", bad)
		}
	}
}

// A página não carrega script: a CSP é a das páginas públicas, sem script-src.
func TestNotebookTemplatesHaveNoScript(t *testing.T) {
	if strings.Contains(strings.ToLower(notebookTemplate), "<script") {
		t.Fatal("o caderno ganhou <script>; a CSP das páginas públicas não o deixaria rodar")
	}
}

// O destaque "sem permissão" compara o `needs` do caso com o papel de quem
// testa. Administrar é superset e nunca recebe destaque; exigência que não é
// permissão (aparelho, segunda conta) não entra.
func TestMissingPermissions(t *testing.T) {
	needs := []string{"permission:publish", "second-account", "permission:tests"}
	cases := []struct {
		name  string
		roles []sqlc.Role
		want  []string
	}{
		{"sem nenhuma", nil, []string{"Publicar", "Testes"}},
		{"com uma", []sqlc.Role{sqlc.RolePublish}, []string{"Testes"}},
		{"com as duas", []sqlc.Role{sqlc.RolePublish, sqlc.RoleTests}, nil},
		{"administra", []sqlc.Role{sqlc.RoleAdmin}, nil},
	}
	for _, c := range cases {
		got := missingPermissions(authz.Actor{Roles: c.roles}, needs)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, queria %v", c.name, got, c.want)
		}
	}
}
