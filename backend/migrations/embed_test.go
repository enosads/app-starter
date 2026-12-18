package migrations_test

import (
	"strings"
	"testing"

	"github.com/enosads/app-starter/backend/migrations"
)

// Duas fatias podem reivindicar o mesmo número, e o golang-migrate não avisa.
//
// Cada uma nasce numa branch. A primeira chega à produção; o deploy da segunda
// encontra o número já aplicado, e o migrador, que identifica migração **pelo
// número e não pelo conteúdo**, conclui que não há nada a fazer.
//
// Nada mais no repositório pega isso: o sqlc não olha, e o smoke roda contra um
// banco virgem que aplica tudo em ordem e passa. O merge é o primeiro encontro —
// e, quando ele chega, uma das duas já está em produção.
func TestMigrationPrefixIsUnique(t *testing.T) {
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("could not read the migrations: %v", err)
	}

	// Cada número guarda o nome da primeira migração que o reivindicou. Up e
	// down do mesmo arquivo compartilham o nome, então a comparação é por nome
	// sem a direção, e não por arquivo.
	owner := map[string]string{}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".sql")
		name = strings.TrimSuffix(strings.TrimSuffix(name, ".up"), ".down")
		number, _, ok := strings.Cut(name, "_")
		if !ok {
			t.Fatalf("migration outside the `0000_name.up.sql` pattern: %s", e.Name())
		}
		if previous, repeated := owner[number]; repeated {
			if previous != name {
				t.Errorf("number %s was claimed twice: %q and %q — "+
					"renumber the one that has not reached production yet", number, previous, name)
				owner[number] = name // o par up/down da segunda não repete o aviso
			}
			continue
		}
		owner[number] = name
	}
}
