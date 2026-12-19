package api_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

type accountRow struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
}

type accountPage struct {
	Accounts   []accountRow `json:"accounts"`
	NextCursor string       `json:"next_cursor"`
}

func (a testAPI) accounts(query, token string) accountPage {
	a.t.Helper()
	return decode[accountPage](a.t, a.want(http.StatusOK, "GET", "/v1/admin/users?"+query, nil, token))
}

func TestAdminFindsAnAccount(t *testing.T) {
	a := newAPI(t)
	admin := a.signUp("boss", "admin")
	a.signUp("maria", "tests", "publish")
	gone := a.signUp("carol")
	a.want(http.StatusNoContent, "DELETE", "/v1/me", obj{"password": testPassword}, gone.AccessToken)

	find := func(text string) []string {
		names := []string{}
		for _, found := range a.accounts("query="+url.QueryEscape(text), admin.AccessToken).Accounts {
			names = append(names, found.Name)
		}
		return names
	}
	// A conta excluída não aparece, e o curinga do SQL é texto comum.
	for text, want := range map[string][]string{
		"": {"maria", "boss"}, " MARIA@ ": {"maria"}, "oss": {"boss"}, "carol": {}, "%": {}, "_": {},
	} {
		if got := find(text); !slices.Equal(got, want) {
			t.Errorf("searching %q found %v, want %v", text, got, want)
		}
	}
	if roles := a.accounts("query=maria", admin.AccessToken).Accounts[0].Roles; !slices.Equal(roles, []string{"publish", "tests"}) {
		t.Errorf("maria's roles = %v", roles)
	}
}

func TestAccountsArePaginated(t *testing.T) {
	a := newAPI(t)
	admin := a.signUp("boss", "admin")
	if _, err := a.pool.Exec(t.Context(), `insert into users (name, email)
		select 'person', 'person' || n || '@example.com' from generate_series(1, 35) n`); err != nil {
		t.Fatal(err)
	}
	first := a.accounts("", admin.AccessToken)
	second := a.accounts("cursor="+first.NextCursor, admin.AccessToken)
	seen := map[string]bool{}
	for _, found := range slices.Concat(first.Accounts, second.Accounts) {
		seen[found.ID] = true
	}
	if len(first.Accounts) != 30 || len(seen) != 36 || second.NextCursor != "" {
		t.Errorf("pages of %d and %d, %d distinct people", len(first.Accounts), len(second.Accounts), len(seen))
	}
}

func TestAdminChangesPermissions(t *testing.T) {
	a := newAPI(t)
	admin, maria := a.signUp("boss", "admin"), a.signUp("maria")
	role := func(who session, name string) string { return "/v1/admin/users/" + who.User.ID + "/roles/" + name }
	note := obj{"title": "Hello"}

	a.want(http.StatusForbidden, "POST", "/v1/notes", note, maria.AccessToken)
	// Vale na requisição seguinte, com a mesma sessão. Repetir não é erro.
	for range 2 {
		got := decode[accountRow](t, a.want(http.StatusOK, "PUT", role(maria, "publish"), nil, admin.AccessToken))
		if !slices.Equal(got.Roles, []string{"publish"}) {
			t.Errorf("roles = %v", got.Roles)
		}
	}
	a.want(http.StatusCreated, "POST", "/v1/notes", note, maria.AccessToken)
	if got := decode[accountRow](t, a.want(http.StatusOK, "DELETE", role(maria, "publish"), nil, admin.AccessToken)); len(got.Roles) != 0 {
		t.Errorf("roles = %v", got.Roles)
	}
	a.want(http.StatusForbidden, "POST", "/v1/notes", note, maria.AccessToken)

	a.want(http.StatusUnprocessableEntity, "PUT", role(maria, "owner"), nil, admin.AccessToken)
	a.want(http.StatusNotFound, "PUT", "/v1/admin/users/nobody/roles/publish", nil, admin.AccessToken)
	a.want(http.StatusNotFound, "PUT", "/v1/admin/users/00000000-0000-0000-0000-000000000000/roles/publish", nil, admin.AccessToken)

	// Só outro admin tira o `admin`: o app nunca fica sem nenhum.
	a.want(http.StatusUnprocessableEntity, "DELETE", role(admin, "admin"), nil, admin.AccessToken)
	a.want(http.StatusOK, "PUT", role(maria, "admin"), nil, admin.AccessToken)
	a.want(http.StatusOK, "DELETE", role(admin, "admin"), nil, maria.AccessToken)
	a.want(http.StatusForbidden, "GET", "/v1/admin/users", nil, admin.AccessToken)
}

func TestAdministrationNeedsAdmin(t *testing.T) {
	a := newAPI(t)
	other := a.signUp("other", "publish", "tests")
	for path, method := range map[string]string{
		"/v1/admin/users":    "GET",
		"/v1/admin/features": "GET",
		"/v1/admin/users/" + other.User.ID + "/roles/admin":   "PUT",
		"/v1/admin/users/" + other.User.ID + "/roles/publish": "DELETE",
	} {
		a.want(http.StatusForbidden, method, path, nil, other.AccessToken)
		a.want(http.StatusUnauthorized, method, path, nil, "")
	}
}

// A bandeira que ninguém gravou aparece, e sem valor: o de fábrica é o app quem conhece.
func TestEveryKnownFlagIsListed(t *testing.T) {
	a := newAPI(t)
	admin := a.signUp("boss", "admin")
	enabled := func() *bool {
		list := decode[struct {
			Features []struct {
				Key     string `json:"key"`
				Enabled *bool  `json:"enabled"`
			} `json:"features"`
		}](t, a.want(http.StatusOK, "GET", "/v1/admin/features", nil, admin.AccessToken))
		for _, feature := range list.Features {
			if feature.Key == "note_share" {
				return feature.Enabled
			}
		}
		t.Fatal("note_share is not listed")
		return nil
	}
	if value := enabled(); value != nil {
		t.Errorf("nobody set it, and it came as %v", *value)
	}
	a.want(http.StatusOK, "PUT", "/v1/features/note_share", obj{"enabled": false}, admin.AccessToken)
	if value := enabled(); value == nil || *value {
		t.Errorf("enabled = %v, want false", value)
	}
}
