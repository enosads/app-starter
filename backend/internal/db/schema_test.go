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
	storeBinary  = []MigrationPrint{mp(44, "0044_base", "a"), mp(45, "0045_add_store", "loja")}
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
		t.Fatal("o cenário mudou: os números têm de bater")
	}
	err := CompareSchema(storeBinary, chatDatabase)
	if err == nil {
		t.Fatal("o banco tem uma 0045, o binário tem outra, e a comparação aprovou")
	}
	for _, name := range []string{"0045_add_chat", "0045_add_store"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("o erro não nomeou %s: %v", name, err)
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
		{"igual", SchemaState{Version: 2, Recorded: recorded}, false},
		{"sem impressão gravada (migrate-up do desenvolvimento)", SchemaState{Version: 2, Recorded: map[uint]MigrationPrint{}}, false},
		{"banco à frente (rollback)", SchemaState{Version: 3, Recorded: map[uint]MigrationPrint{
			1: recorded[1], 2: recorded[2], 3: mp(3, "0003_c", "c"),
		}}, false},
		{"banco atrás", SchemaState{Version: 1, Recorded: map[uint]MigrationPrint{1: recorded[1]}}, true},
		{"dirty", SchemaState{Version: 2, Dirty: true, Recorded: recorded}, true},
		{"conteúdo diferente", SchemaState{Version: 2, Recorded: map[uint]MigrationPrint{
			1: recorded[1], 2: mp(2, "0002_b", "editada"),
		}}, true},
	}
	// O binário sem a 0001 que o banco aplicou: um buraco na numeração.
	withoutFirst := []MigrationPrint{mp(2, "0002_b", "b")}

	for _, c := range cases {
		err := CompareSchema(bin, c.st)
		if (err != nil) != c.rejected {
			t.Errorf("%s: esperava reprovar=%v, veio %v", c.name, c.rejected, err)
		}
	}
	if err := CompareSchema(withoutFirst, SchemaState{Version: 2, Recorded: recorded}); err == nil {
		t.Error("o banco aplicou a 0001 que este binário não tem, e a comparação aprovou")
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
			t.Fatal("DATABASE_URL vazio no CI: o teste do schema precisa do Postgres de serviço")
		}
		t.Skip("sem DATABASE_URL (make compose-up e exporte a URL local)")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("conectando ao Postgres: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "starter_schema_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("criando %s: %v", name, err)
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
		t.Fatalf("DATABASE_URL ilegível: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatalf("conectando a %s: %v", dsn, err)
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
		t.Fatalf("migrando: %v", err)
	}
	conn := connect(t, dsn)
	v, err := CheckSchema(ctx, conn)
	if err != nil {
		t.Fatalf("schema recém-migrado reprovado: %v", err)
	}
	emb, _ := EmbeddedPrints()
	if v != emb[len(emb)-1].Version {
		t.Fatalf("banco na %d, binário até %d", v, emb[len(emb)-1].Version)
	}
	st, err := ReadSchemaState(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Recorded) != len(emb) {
		t.Fatalf("gravou %d impressões para %d migrações", len(st.Recorded), len(emb))
	}
	// Subir de novo não muda nada e não reprova.
	if err := MigrateFS(ctx, dsn, migrations.FS); err != nil {
		t.Fatalf("segunda subida: %v", err)
	}
	if _, err := CheckSchema(ctx, conn); err != nil {
		t.Fatalf("segunda subida reprovou: %v", err)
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
		t.Fatalf("migrando o chat: %v", err)
	}
	// O defeito: a migração da loja "passa" sem aplicar nada.
	if err := MigrateFS(ctx, dsn, store); err != nil {
		t.Fatalf("o migrate da loja deveria passar calado: %v", err)
	}
	conn := connect(t, dsn)
	var exists bool
	_ = conn.QueryRow(ctx, `select to_regclass('store_products') is not null`).Scan(&exists)
	if exists {
		t.Fatal("o cenário mudou: o golang-migrate aplicou a 0002 da loja")
	}

	st, err := ReadSchemaState(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	storePrints, _ := PrintsOf(store)
	err = CompareSchema(storePrints, st)
	if err == nil || !strings.Contains(err.Error(), "0002_add_chat") || !strings.Contains(err.Error(), "0002_add_store") {
		t.Fatalf("o binário da loja sobre o banco do chat deveria reprovar nomeando as duas, veio: %v", err)
	}
	chatPrints, _ := PrintsOf(chat)
	if err := CompareSchema(chatPrints, st); err != nil {
		t.Fatalf("o binário do chat sobre o próprio banco reprovou: %v", err)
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
		t.Fatal("a subida da loja preencheu a lacuna da 0002 com a própria impressão")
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
		t.Fatalf("primeira subida com a tabela vazia gravou %d impressões, e não 2", len(st.Recorded))
	}
}
