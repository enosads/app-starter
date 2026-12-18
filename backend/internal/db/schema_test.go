package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/migrations"
)

func mp(v uint, name, sum string) MigrationPrint {
	return MigrationPrint{Version: v, Name: name, SHA256: sum}
}

// A colisão, em miniatura: o banco recebeu a 0045 de uma branch, e o binário
// traz a 0045 de outra. O número é o mesmo; o conteúdo, não.
var (
	storeBinary  = []MigrationPrint{mp(44, "0044_base", "a"), mp(45, "0045_add_store", "store")}
	chatDatabase = SchemaState{Version: 45, Recorded: map[uint]MigrationPrint{
		44: mp(44, "0044_base", "a"),
		45: mp(45, "0045_add_chat", "aovivo"),
	}}
)

// TestCompareSchemaCatchesTheCollision é o caso inteiro: a versão do
// banco é igual à maior do binário — comparar número daria verde —, e mesmo
// assim o schema não é o deste build.
func TestCompareSchemaCatchesTheCollision(t *testing.T) {
	if chatDatabase.Version != storeBinary[len(storeBinary)-1].Version {
		t.Fatal("the scenario changed: the numbers have to match")
	}
	err := CompareSchema(storeBinary, chatDatabase)
	if err == nil {
		t.Fatal("the database has one 0045, the binary has another, and the comparison passed")
	}
	for _, name := range []string{"0045_add_chat", "0045_add_store"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error did not name %s: %v", name, err)
		}
	}
}

func TestCompareSchema(t *testing.T) {
	bin := []MigrationPrint{mp(1, "0001_a", "a"), mp(2, "0002_b", "b")}
	recorded := map[uint]MigrationPrint{1: mp(1, "0001_a", "a"), 2: mp(2, "0002_b", "b")}

	cases := []struct {
		name     string
		st       SchemaState
		rejected bool
	}{
		{"equal", SchemaState{Version: 2, Recorded: recorded}, false},
		{"no stored fingerprint (development migrate-up)", SchemaState{Version: 2, Recorded: map[uint]MigrationPrint{}}, false},
		{"database ahead (rollback)", SchemaState{Version: 3, Recorded: map[uint]MigrationPrint{
			1: recorded[1], 2: recorded[2], 3: mp(3, "0003_c", "c"),
		}}, false},
		{"database behind", SchemaState{Version: 1, Recorded: map[uint]MigrationPrint{1: recorded[1]}}, true},
		{"dirty", SchemaState{Version: 2, Dirty: true, Recorded: recorded}, true},
		{"different content", SchemaState{Version: 2, Recorded: map[uint]MigrationPrint{
			1: recorded[1], 2: mp(2, "0002_b", "edited"),
		}}, true},
	}
	// O binário sem a 0001 que o banco aplicou: um buraco na numeração.
	withoutFirst := []MigrationPrint{mp(2, "0002_b", "b")}

	for _, c := range cases {
		err := CompareSchema(bin, c.st)
		if (err != nil) != c.rejected {
			t.Errorf("%s: want rejected=%v, got %v", c.name, c.rejected, err)
		}
	}
	if err := CompareSchema(withoutFirst, SchemaState{Version: 2, Recorded: recorded}); err == nil {
		t.Error("the database applied a 0001 this binary does not have, and the comparison passed")
	}
}

// --- com Postgres de verdade ---------------------------------------------------

// scratchDB cria um banco descartável no servidor do DATABASE_URL e devolve a
// URL dele. No CI a falta do DATABASE_URL é falha, não pulo: teste que pula
// sozinho deixa o CI verde sem ter provado nada.
func scratchDB(t *testing.T) string {
	t.Helper()
	base := os.Getenv("DATABASE_URL")
	if base == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL is empty in CI: the schema test needs the service Postgres")
		}
		t.Skip("no DATABASE_URL (run make compose-up and export the local URL)")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connecting to Postgres: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "starter_schema_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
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

	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("unreadable DATABASE_URL: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connecting to %s: %v", dsn, err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func mapFS(files map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for name, body := range files {
		out[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return out
}

// TestMigrateGravaAImpressaoDeTodasAsMigracoesReais roda as migrações de
// verdade, uma a uma, e confere que o `/readyz` diria "é este schema". É o que
// garante que o `Steps(1)` aplica o mesmo que o `Up()` aplicava.
func TestMigrateStoresTheFingerprintOfEveryRealMigration(t *testing.T) {
	dsn := scratchDB(t)
	ctx := context.Background()
	if err := MigrateFS(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	conn := connect(t, dsn)
	v, err := CheckSchema(ctx, conn)
	if err != nil {
		t.Fatalf("freshly migrated schema was rejected: %v", err)
	}
	emb, _ := EmbeddedPrints()
	if v != emb[len(emb)-1].Version {
		t.Fatalf("database at %d, binary up to %d", v, emb[len(emb)-1].Version)
	}
	st, err := ReadSchemaState(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Recorded) != len(emb) {
		t.Fatalf("stored %d fingerprints for %d migrations", len(st.Recorded), len(emb))
	}
	// Subir de novo não muda nada e não reprova.
	if err := MigrateFS(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("second startup: %v", err)
	}
	if _, err := CheckSchema(ctx, conn); err != nil {
		t.Fatalf("the second startup was rejected: %v", err)
	}
}

// TestCollisionAgainstPostgres repete a colisão contra um banco de verdade: o
// chat migra primeiro, a loja sobe depois com outra 0002, o golang-migrate não
// faz nada — e a conferência reprova, nomeando as duas.
func TestCollisionAgainstPostgres(t *testing.T) {
	dsn := scratchDB(t)
	ctx := context.Background()
	base := "create table base (id int);"
	chat := mapFS(map[string]string{
		"0001_base.up.sql": base, "0001_base.down.sql": "drop table base;",
		"0002_add_chat.up.sql":   "create table chat_messages (id int);",
		"0002_add_chat.down.sql": "drop table chat_messages;",
	})
	store := mapFS(map[string]string{
		"0001_base.up.sql": base, "0001_base.down.sql": "drop table base;",
		"0002_add_store.up.sql":   "create table store_products (id int);",
		"0002_add_store.down.sql": "drop table store_products;",
	})

	if err := MigrateFS(ctx, dsn, chat); err != nil {
		t.Fatalf("migrating the chat: %v", err)
	}
	// O defeito: a migração da loja "passa" sem aplicar nada.
	if err := MigrateFS(ctx, dsn, store); err != nil {
		t.Fatalf("the store's migrate should pass quietly: %v", err)
	}
	conn := connect(t, dsn)
	var exists bool
	_ = conn.QueryRow(ctx, `select to_regclass('store_products') is not null`).Scan(&exists)
	if exists {
		t.Fatal("the scenario changed: golang-migrate applied the store's 0002")
	}

	st, err := ReadSchemaState(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	storePrints, _ := PrintsOf(store)
	err = CompareSchema(storePrints, st)
	if err == nil || !strings.Contains(err.Error(), "0002_add_chat") || !strings.Contains(err.Error(), "0002_add_store") {
		t.Fatalf("the store binary on the chat database should be rejected naming both, got: %v", err)
	}
	chatPrints, _ := PrintsOf(chat)
	if err := CompareSchema(chatPrints, st); err != nil {
		t.Fatalf("the chat binary on its own database was rejected: %v", err)
	}
}

// TestBaselineOnlyWithEmptyTable — a linha de base dá as migrações já
// aplicadas como as do binário, e isso é confiança, não prova. Se ela também
// preenchesse lacunas, a loja gravaria a própria impressão por cima do
// buraco e passaria.
func TestBaselineOnlyWithEmptyTable(t *testing.T) {
	dsn := scratchDB(t)
	ctx := context.Background()
	chat := mapFS(map[string]string{
		"0001_base.up.sql": "create table base (id int);", "0001_base.down.sql": "drop table base;",
		"0002_live.up.sql": "create table live (id int);", "0002_live.down.sql": "drop table live;",
	})
	store := mapFS(map[string]string{
		"0001_base.up.sql": "create table base (id int);", "0001_base.down.sql": "drop table base;",
		"0002_store.up.sql": "create table store (id int);", "0002_store.down.sql": "drop table store;",
	})
	if err := MigrateFS(ctx, dsn, chat); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, dsn)

	// Lacuna: a impressão da 0002 some, a da 0001 fica.
	if _, err := conn.Exec(ctx, `delete from schema_fingerprints where version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateFS(ctx, dsn, store); err != nil {
		t.Fatal(err)
	}
	st, _ := ReadSchemaState(ctx, conn)
	if _, ok := st.Recorded[2]; ok {
		t.Fatal("the store startup filled the 0002 gap with its own fingerprint")
	}

	// Tabela vazia: aí sim é a primeira subida, e a linha de base entra.
	if _, err := conn.Exec(ctx, `delete from schema_fingerprints`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateFS(ctx, dsn, chat); err != nil {
		t.Fatal(err)
	}
	st, _ = ReadSchemaState(ctx, conn)
	if len(st.Recorded) != 2 {
		t.Fatalf("first startup with an empty table stored %d fingerprints, not 2", len(st.Recorded))
	}
}
