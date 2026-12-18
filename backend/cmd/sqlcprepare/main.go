// Command sqlcprepare manda o Postgres preparar toda consulta que o sqlc gerou.
//
// Existe porque o `sqlc generate` valida a **sintaxe** e os nomes de coluna, mas
// não a dedução de tipos dos parâmetros — e é ali que mora uma classe de erro
// que só aparece na primeira execução de verdade. Foi assim que um projeto anterior mandou
// para produção um `UPDATE` em que o mesmo `$1` era `contribution_status` no
// `SET` e `text` numa comparação com literal: `PREPARE` recusa a consulta
// inteira com 42P08, e nenhum teste tinha chegado a executá-la.
//
// É a única verificação de banco que **não** depende de credencial de terceiro
// nem de servidor no ar: o que ela precisa é do schema, ou seja, das migrations
// aplicadas. O que a torna útil é justamente cobrir as consultas que os testes
// não alcançam — as de funcionalidade desligada por falta de segredo.
//
// Uso:
//
//	make sqlc-prepare              # banco de desenvolvimento, já migrado
//	go run ./cmd/sqlcprepare -migrate   # aplica o schema antes (é o que o CI faz)
//
// Sem `-migrate` ele não escreve nada: `PREPARE` planeja a consulta sem
// executá-la, e a conexão morre no fim levando as preparadas junto.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/enosads/app-starter/backend/internal/db"
)

const defaultDir = "internal/db/sqlc"

type query struct {
	local string // arquivo:linha, para o erro ser clicável
	nome  string
	sql   string
}

func main() {
	// O CI sobe um Postgres vazio: sem schema, toda consulta falharia por tabela
	// inexistente e o resultado não diria nada sobre tipo de parâmetro. As
	// migrations são embutidas, então aplicá-las aqui não custa binário externo.
	migrate := flag.Bool("migrate", false, "aplica as migrations antes de preparar")
	flag.Parse()

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "sqlcprepare: DATABASE_URL vazia — use `make sqlc-prepare`")
		os.Exit(2)
	}

	if *migrate {
		if err := db.Migrate(url); err != nil {
			fmt.Fprintf(os.Stderr, "sqlcprepare: %v\n", err)
			os.Exit(2)
		}
	}

	queries, err := extract(defaultDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sqlcprepare: %v\n", err)
		os.Exit(2)
	}
	// Zero consultas é falha, não sucesso: se o sqlc mudar o formato do código
	// gerado, esta verificação passaria a não verificar nada em silêncio.
	if len(queries) == 0 {
		fmt.Fprintf(os.Stderr, "sqlcprepare: nenhuma consulta encontrada em %s — o extrator quebrou?\n", defaultDir)
		os.Exit(2)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sqlcprepare: sem banco em %s (%v)\n", url, err)
		fmt.Fprintln(os.Stderr, "  suba com `make compose-up` e aplique o schema com `make migrate-up`")
		os.Exit(2)
	}
	defer func() { _ = conn.Close(ctx) }()

	var failures int
	for _, c := range queries {
		if _, err := conn.Prepare(ctx, c.nome, c.sql); err != nil {
			failures++
			fmt.Printf("%s: %s\n    %s\n", c.local, c.nome, reason(err))
		}
	}

	if failures > 0 {
		fmt.Printf("\n%d de %d consultas foram recusadas pelo Postgres\n", failures, len(queries))
		os.Exit(1)
	}
	fmt.Printf("%d consultas preparadas, nenhuma recusada\n", len(queries))
}

// motivo devolve o DETAIL do Postgres junto da mensagem: em erro de tipo é ele
// que diz *quais* dois tipos brigaram, que é a informação que resolve o bug.
func reason(err error) string {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err.Error()
	}
	m := fmt.Sprintf("%s: %s", pg.Code, pg.Message)
	if pg.Detail != "" {
		m += " (" + pg.Detail + ")"
	}
	return m
}

// extrair lê o SQL das constantes que o sqlc gera. Vai pelo AST em vez de por
// expressão regular porque o gerador quebra a string literal em pedaços
// concatenados sempre que o SQL contém uma crase.
func extract(dir string) ([]query, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql.go"))
	if err != nil {
		return nil, err
	}

	fset := token.NewFileSet()
	var out []query
	for _, file := range files {
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, d := range f.Decls {
			gen, ok := d.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, s := range gen.Specs {
				vs, ok := s.(*ast.ValueSpec)
				if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
					continue
				}
				sql, ok := text(vs.Values[0])
				// Toda consulta gerada começa pelo comentário `-- name:`; é ele
				// que separa SQL de qualquer outra constante do pacote.
				if !ok || !strings.Contains(sql, "-- name:") {
					continue
				}
				out = append(out, query{
					local: fmt.Sprintf("%s:%d", file, fset.Position(vs.Pos()).Line),
					nome:  vs.Names[0].Name,
					sql:   sql,
				})
			}
		}
	}
	return out, nil
}

// texto resolve um literal de string, inclusive quando ele é uma soma de
// pedaços — a forma que o sqlc usa para escapar crases.
func text(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		esq, ok := text(v.X)
		if !ok {
			return "", false
		}
		dir, ok := text(v.Y)
		if !ok {
			return "", false
		}
		return esq + dir, true
	}
	return "", false
}
