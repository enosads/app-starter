package api

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A lista de permissões concedíveis está escrita duas vezes: no `enum` do
// schema do `dev.go`, que o Huma valida **antes** do handler, e nos `case` do
// `parseRole`, no `admin.go`. Quando as duas divergem, a permissão que só está na segunda
// responde 422 sem nunca chegar lá — e nenhum outro teste cai.
func TestDevPromoteEnumMatchesParseRole(t *testing.T) {
	field, ok := reflect.TypeOf(devPromoteInput{}.Body).FieldByName("Role")
	if !ok {
		t.Fatal("devPromoteInput lost the Role field — if it was renamed, change this test with it")
	}
	inSchema := strings.Split(field.Tag.Get("enum"), ",")
	for _, role := range inSchema {
		if _, ok := parseRole(role); !ok {
			t.Errorf("the schema announces %q, and parseRole rejects it", role)
		}
	}

	source, err := os.ReadFile("admin.go")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`case sqlc\.Role([A-Za-z]+):`).FindAllSubmatch(source, -1)
	if len(found) == 0 {
		t.Fatal("no permission read from parseRole: the parser broke, and the test would pass for free")
	}
	for _, f := range found {
		role := regexp.MustCompile(`([a-z])([A-Z])`).ReplaceAllString(string(f[1]), "${1}_$2")
		if role = strings.ToLower(role); !slices.Contains(inSchema, role) {
			t.Errorf("parseRole grants %q, and the schema does not list it", role)
		}
	}
}
