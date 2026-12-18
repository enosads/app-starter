// Package dbtest dá a um teste um Postgres de verdade, vazio e só dele.
package dbtest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/migrations"
)

// lockKey serializa a montagem do banco-modelo: o `go test ./...` roda um processo por pacote.
const lockKey int64 = 0x5A00_00FE

const templatePrefix = "starter_template_"

// Scratch cria um banco descartável e vazio no servidor do DATABASE_URL, e devolve a URL
// dele. Use quando o assunto do teste é a própria migração.
func Scratch(t *testing.T) string {
	t.Helper()
	return create(t, adminURL(t), "template0")
}

// Migrated devolve um banco descartável **já migrado**. As migrações rodam uma vez só, num
// banco-modelo com o nome tirado do conteúdo delas, e cada teste ganha uma cópia: custa
// dezenas de milissegundos, e não a pilha inteira de migrações. `migrate` é o `db.Migrate`,
// recebido de fora porque o `db` usa este pacote nos próprios testes.
func Migrated(t *testing.T, migrate func(url string) error) string {
	t.Helper()
	base := adminURL(t)
	ctx := context.Background()
	admin := connect(t, base)
	defer func() { _ = admin.Close(ctx) }()

	if _, err := admin.Exec(ctx, "select pg_advisory_lock($1)", lockKey); err != nil {
		t.Fatalf("locking the template: %v", err)
	}
	defer func() { _, _ = admin.Exec(ctx, "select pg_advisory_unlock($1)", lockKey) }()

	name := templatePrefix + migrationsHash(t)
	var ready bool
	if err := admin.QueryRow(ctx, "select exists (select from pg_database where datname = $1)", name).Scan(&ready); err != nil {
		t.Fatalf("looking for the template: %v", err)
	}
	if !ready {
		dropStale(t, admin)
		// Migra com outro nome e só renomeia no fim: processo morto no meio não pode deixar
		// um modelo pela metade com cara de pronto.
		building := name + "_building"
		for _, sql := range []string{
			"drop database if exists " + building + " with (force)",
			"create database " + building + " template template0",
		} {
			if _, err := admin.Exec(ctx, sql); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}
		if err := migrate(withDatabase(t, base, building)); err != nil {
			t.Fatalf("migrating the template: %v", err)
		}
		if _, err := admin.Exec(ctx, "alter database "+building+" rename to "+name); err != nil {
			t.Fatalf("publishing the template: %v", err)
		}
	}
	return create(t, base, name)
}

// adminURL é o servidor em que os bancos nascem. No CI a falta do DATABASE_URL é falha, e
// não pulo: teste que pula sozinho deixa o CI verde sem ter provado nada.
func adminURL(t *testing.T) string {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL is empty in CI: this test needs the service Postgres")
		}
		t.Skip("no DATABASE_URL (run make compose-up and export the local URL)")
	}
	return base
}

func create(t *testing.T, base, template string) string {
	t.Helper()
	ctx := context.Background()
	admin := connect(t, base)
	defer func() { _ = admin.Close(ctx) }()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "starter_test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "create database "+name+" template "+template); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err != nil {
			return
		}
		defer func() { _ = c.Close(context.Background()) }()
		_, _ = c.Exec(context.Background(), "drop database if exists "+name+" with (force)")
	})
	return withDatabase(t, base, name)
}

// dropStale apaga os modelos de migrações antigas, que senão se acumulam a cada mudança.
func dropStale(t *testing.T, admin *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	rows, err := admin.Query(ctx, "select datname from pg_database where starts_with(datname, $1)", templatePrefix)
	if err != nil {
		t.Fatalf("listing templates: %v", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("listing templates: %v", err)
	}
	for _, name := range names {
		// Sem `force`: modelo em uso por outra branch fica, e sai na próxima vez.
		_, _ = admin.Exec(ctx, "drop database if exists "+pgx.Identifier{name}.Sanitize())
	}
}

func migrationsHash(t *testing.T) string {
	t.Helper()
	h := sha256.New()
	err := fs.WalkDir(migrations.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(migrations.FS, path)
		h.Write([]byte(path))
		h.Write(body)
		return err
	})
	if err != nil {
		t.Fatalf("reading migrations: %v", err)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func connect(t *testing.T, url string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatalf("connecting to Postgres: %v", err)
	}
	return c
}

func withDatabase(t *testing.T, base, name string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("unreadable DATABASE_URL: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}
