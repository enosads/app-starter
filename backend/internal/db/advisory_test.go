package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOnlyHelperAcquiresFromPool cobra que `pool.Acquire` apareça **só** dentro
// de `internal/db/advisory.go`.
//
// Num projeto anterior isto derrubou a produção: quatro workers
// tinham, cada um, a sua cópia do mesmo `lock()`: pegavam uma conexão para a
// trava consultiva e, segurando-a, pediam a segunda ao mesmo pool para fazer o
// trabalho. Com o pool no tamanho padrão do pgx — `max(4, NumCPU)`, e a máquina
// do Fly tem 1 vCPU — quatro workers segurando uma conexão cada esperam para
// sempre por uma quinta. `/healthz` continua verde porque não toca no banco, e
// todo o resto pendura.
//
// Nada disso aparece em teste de unidade nem no smoke: é corrida, e depende de
// os quatro pegarem a trava antes de qualquer um pedir a segunda conexão — o
// que a latência de rede até o banco do Fly torna provável e o Postgres em
// docker local torna quase impossível. Por isso a regra é verificada onde ela
// é legível: no fonte.
//
// Mesmo idioma do `PublicRoutesTest` no Android, que lê o `router.go` para não
// depender de alguém lembrar. Se um worker novo precisar de trava, ele usa
// `WithAdvisoryLock` — e ganha de graça a conexão única e o prazo de espera.
func TestOnlyHelperAcquiresFromPool(t *testing.T) {
	root := ".."
	allowed := filepath.Join("..", "db", "advisory.go")

	var offenders []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		if path == allowed || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(content), ".Acquire(") {
			offenders = append(offenders, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scanning the source: %v", err)
	}

	if len(offenders) > 0 {
		t.Errorf("these files take a pool connection outside db.WithAdvisoryLock: %v\n"+
			"A worker that holds one connection while asking for a second locks up the process "+
			"when the number of workers reaches the pool size. Use WithAdvisoryLock.",
			offenders)
	}
}
