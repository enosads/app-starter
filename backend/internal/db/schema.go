package db

// A impressão do schema: o banco tem as migrações **deste** binário?
//
// # O defeito que isto existe para pegar
//
// O golang-migrate identifica migração **pelo número, não pelo conteúdo**. Duas
// branches criam a 0045 cada uma; a primeira vai para produção, e o deploy da
// segunda vê "já estou na 45", conclui que não há nada a fazer e sobe um binário
// saudável sobre um schema que não é o dele — debaixo de um `/readyz` verde.
//
// Comparar só a versão não pega: os números batem; o conteúdo, não. Por isso o
// `Migrate` grava, ao aplicar cada migração, o sha256 do `.up.sql` que ele
// aplicou (`schema_fingerprints`), e o `CheckSchema` compara essas impressões
// com as do binário. Quem chama o `CheckSchema` é o vigia, e a divergência põe o
// `/readyz` em 503 — e o gate do deploy, que existe para isso, reverte sozinho.
//
// # O que conta como divergência
//
//   - a `schema_migrations` está `dirty` (uma migração parou no meio);
//   - o banco está **atrás** do binário (o `Migrate` não rodou, ou falhou);
//   - uma versão gravada tem impressão diferente da do binário, ou o binário não
//     tem a versão que o banco diz ter aplicado.
//
// O banco **à frente** do binário não é divergência: é o estado normal depois de
// um rollback, quando a imagem anterior sobe sobre um schema que já recebeu a
// migração seguinte. Reprovar ali faria o rollback cair no mesmo 503 de que ele
// está fugindo.
//
// Versão sem impressão gravada também não é divergência: é migração aplicada por
// fora do `Migrate` (o `make migrate-up` do desenvolvimento) ou de antes desta
// tabela existir. Ela não foi atestada, e não há o que comparar.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/migrations"
)

// MigrationPrint é a impressão de uma migração: o número, o nome do arquivo sem
// a direção e o sha256 do `.up.sql`.
type MigrationPrint struct {
	Version uint
	Name    string
	SHA256  string
}

// SchemaState é o que o banco diz de si: a `schema_migrations` e as impressões
// gravadas pelo `Migrate`.
type SchemaState struct {
	Version  uint
	Dirty    bool
	Recorded map[uint]MigrationPrint
}

// embeddedPrints é calculado uma vez: o binário não muda enquanto roda.
var embeddedPrints = sync.OnceValues(func() ([]MigrationPrint, error) {
	return PrintsOf(migrations.FS)
})

// EmbeddedPrints devolve as impressões das migrações embarcadas, em ordem.
func EmbeddedPrints() ([]MigrationPrint, error) { return embeddedPrints() }

// PrintsOf calcula as impressões das migrações de um diretório — o embarcado
// em produção, um `fstest.MapFS` no teste.
func PrintsOf(fsys fs.FS) ([]MigrationPrint, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("reading embedded migrations: %w", err)
	}
	var out []MigrationPrint
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".up.sql")
		if !ok {
			continue
		}
		num, _, ok := strings.Cut(name, "_")
		if !ok {
			return nil, fmt.Errorf("migration outside the `0000_name.up.sql` pattern: %s", e.Name())
		}
		v, err := strconv.ParseUint(num, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("unreadable migration number in %s: %w", e.Name(), err)
		}
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.Name(), err)
		}
		sum := sha256.Sum256(body)
		out = append(out, MigrationPrint{Version: uint(v), Name: name, SHA256: hex.EncodeToString(sum[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// CompareSchema decide se o banco serve a este binário. Nil quando serve; senão,
// um erro que diz por quê, com os nomes dos dois lados — é ele que aparece no
// `/readyz` e no alarme.
func CompareSchema(embedded []MigrationPrint, st SchemaState) error {
	if st.Dirty {
		return fmt.Errorf("migration %04d stopped halfway (schema_migrations dirty)", st.Version)
	}
	if len(embedded) == 0 {
		return errors.New("this binary ships no migrations")
	}
	latest := embedded[len(embedded)-1].Version
	if st.Version < latest {
		return fmt.Errorf("the database is at %04d and this binary expects %04d", st.Version, latest)
	}

	byVersion := make(map[uint]MigrationPrint, len(embedded))
	for _, e := range embedded {
		byVersion[e.Version] = e
	}
	var diverge []string
	versions := make([]uint, 0, len(st.Recorded))
	for v := range st.Recorded {
		versions = append(versions, v)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	for _, v := range versions {
		// À frente do binário: rollback (ver o comentário do pacote).
		if v > latest {
			continue
		}
		rec := st.Recorded[v]
		emb, ok := byVersion[v]
		switch {
		case !ok:
			diverge = append(diverge, fmt.Sprintf("%04d: the database applied %s, and this binary does not have %04d", v, rec.Name, v))
		case emb.SHA256 != rec.SHA256 && emb.Name == rec.Name:
			// Mesmo nome, outro conteúdo: alguém reescreveu uma migração que já
			// tinha sido aplicada — o que a convenção do repositório proíbe.
			diverge = append(diverge, fmt.Sprintf("%04d: %s was applied with different content (migration rewritten after being applied?)", v, rec.Name))
		case emb.SHA256 != rec.SHA256:
			diverge = append(diverge, fmt.Sprintf("%04d: the database applied %s, and this binary ships %s", v, rec.Name, emb.Name))
		}
	}
	if len(diverge) > 0 {
		return fmt.Errorf("the schema is not the one in this binary — %s", strings.Join(diverge, "; "))
	}
	return nil
}

// Querier é o pedaço de pgx que o `CheckSchema` usa — o pool e uma conexão
// avulsa servem igual.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ReadSchemaState lê a `schema_migrations` e as impressões gravadas.
func ReadSchemaState(ctx context.Context, q Querier) (SchemaState, error) {
	st := SchemaState{Recorded: map[uint]MigrationPrint{}}
	var version int64
	err := q.QueryRow(ctx, `select version, dirty from schema_migrations limit 1`).Scan(&version, &st.Dirty)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Tabela existe e está vazia: nenhuma migração aplicada.
	case err != nil:
		return st, fmt.Errorf("reading schema_migrations: %w", err)
	default:
		st.Version = uint(version)
	}

	var exists bool
	if err := q.QueryRow(ctx, `select to_regclass('schema_fingerprints') is not null`).Scan(&exists); err != nil {
		return st, fmt.Errorf("looking for schema_fingerprints: %w", err)
	}
	if !exists {
		return st, nil
	}
	rows, err := q.Query(ctx, `select version, name, sha256 from schema_fingerprints`)
	if err != nil {
		return st, fmt.Errorf("reading schema_fingerprints: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p MigrationPrint
		var v int64
		if err := rows.Scan(&v, &p.Name, &p.SHA256); err != nil {
			return st, fmt.Errorf("reading schema_fingerprints: %w", err)
		}
		p.Version = uint(v)
		st.Recorded[p.Version] = p
	}
	return st, rows.Err()
}

// CheckSchema é o que o vigia chama a cada volta: a versão do banco, e nil
// quando o schema é o deste binário.
func CheckSchema(ctx context.Context, q Querier) (uint, error) {
	embedded, err := EmbeddedPrints()
	if err != nil {
		return 0, err
	}
	st, err := ReadSchemaState(ctx, q)
	if err != nil {
		return st.Version, err
	}
	return st.Version, CompareSchema(embedded, st)
}
