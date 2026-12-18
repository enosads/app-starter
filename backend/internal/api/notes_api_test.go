package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

type notePage struct {
	Notes []struct {
		ID    string
		Title string
	}
	NextCursor string `json:"next_cursor"`
}

func TestPublishingNeedsThePermission(t *testing.T) {
	a := newAPI(t)
	member, publisher := a.signUp("member"), a.signUp("publisher", "publish")
	note := obj{"title": "Hello", "body": "Text"}
	a.want(http.StatusUnauthorized, "POST", "/v1/notes", note, "")
	a.want(http.StatusForbidden, "POST", "/v1/notes", note, member.AccessToken)
	a.want(http.StatusCreated, "POST", "/v1/notes", note, publisher.AccessToken)
	page := decode[notePage](t, a.want(http.StatusOK, "GET", "/v1/notes", nil, ""))
	if len(page.Notes) != 1 || page.Notes[0].Title != "Hello" {
		t.Errorf("someone without an account reads %+v", page.Notes)
	}
}

func TestNoteLimits(t *testing.T) {
	a := newAPI(t)
	token := a.signUp("publisher", "publish").AccessToken
	for _, note := range []obj{
		{"title": "   "},
		{"title": strings.Repeat("\u00e1", 121)},
		{"title": "Long", "body": strings.Repeat("a", 4001)},
	} {
		a.want(http.StatusUnprocessableEntity, "POST", "/v1/notes", note, token)
	}
	a.want(http.StatusCreated, "POST", "/v1/notes", obj{"title": strings.Repeat("\u00e1", 120)}, token)
}

func TestNotesArePaginatedWithoutRepeating(t *testing.T) {
	a := newAPI(t)
	token := a.signUp("publisher", "publish").AccessToken
	for i := range 23 {
		a.want(http.StatusCreated, "POST", "/v1/notes", obj{"title": fmt.Sprintf("Note %d", i)}, token)
	}
	first := decode[notePage](t, a.want(http.StatusOK, "GET", "/v1/notes", nil, ""))
	second := decode[notePage](t, a.want(http.StatusOK, "GET", "/v1/notes?cursor="+first.NextCursor, nil, ""))
	if len(first.Notes) != 20 || len(second.Notes) != 3 || second.NextCursor != "" {
		t.Fatalf("pages of %d and %d, last cursor %q", len(first.Notes), len(second.Notes), second.NextCursor)
	}
	if first.Notes[0].Title != "Note 22" || second.Notes[2].Title != "Note 0" {
		t.Errorf("out of order: %s … %s", first.Notes[0].Title, second.Notes[2].Title)
	}
	a.want(http.StatusBadRequest, "GET", "/v1/notes?cursor=xyz", nil, "")
}

func TestDeletingANoteTwice(t *testing.T) {
	a := newAPI(t)
	token := a.signUp("publisher", "publish").AccessToken
	n := decode[struct{ ID string }](t, a.want(http.StatusCreated, "POST", "/v1/notes", obj{"title": "Gone"}, token))
	a.want(http.StatusNoContent, "DELETE", "/v1/notes/"+n.ID, nil, token)
	a.want(http.StatusNotFound, "DELETE", "/v1/notes/"+n.ID, nil, token)
}

// Os dois apps reconhecem este texto para dizer "o servidor está atrasado" em vez de "dados
// inválidos". Se uma versão do Huma o mudar, a frase some calada: é aqui que se descobre.
func TestUnknownFieldMessage(t *testing.T) {
	a := newAPI(t)
	token := a.signUp("publisher", "publish").AccessToken
	r := decode[struct{ Errors []struct{ Message string } }](t,
		a.want(http.StatusUnprocessableEntity, "POST", "/v1/notes", obj{"title": "Hi", "from_the_future": 1}, token))
	if len(r.Errors) != 1 || r.Errors[0].Message != "unexpected property" {
		t.Errorf("errors = %+v", r.Errors)
	}
}
