package api

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A lista de permissões concedíveis está escrita duas vezes no `dev.go`: no
// `enum` do schema, que o Huma valida **antes** do handler, e nos `case` do
// `parseRole`. Quando as duas divergem, a permissão que só está na segunda
// responde 422 sem nunca chegar lá — e nenhum outro teste cai.
func TestDevPromoteEnumMatchesParseRole(t *testing.T) {
	field, ok := reflect.TypeOf(devPromoteInput{}.Body).FieldByName("Role")
	if !ok {
		t.Fatal("devPromoteInput perdeu o campo Role — se ele mudou de nome, mude este teste junto")
	}
	inSchema := strings.Split(field.Tag.Get("enum"), ",")
	for _, role := range inSchema {
		if _, ok := parseRole(role); !ok {
			t.Errorf("o schema anuncia %q, e o parseRole o recusa", role)
		}
	}

	source, err := os.ReadFile("dev.go")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`case sqlc\.Role([A-Za-z]+):`).FindAllSubmatch(source, -1)
	if len(found) == 0 {
		t.Fatal("nenhuma permissão lida do parseRole: o parser quebrou, e o teste passaria de graça")
	}
	for _, f := range found {
		role := regexp.MustCompile(`([a-z])([A-Z])`).ReplaceAllString(string(f[1]), "${1}_$2")
		if role = strings.ToLower(role); !slices.Contains(inSchema, role) {
			t.Errorf("o parseRole concede %q, e o schema não o lista", role)
		}
	}
}
