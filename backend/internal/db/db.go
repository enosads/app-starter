package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/migrations"
)

// maxConns é o tamanho do pool quando a URL não diz nada.
//
// O padrão do pgx é `max(4, NumCPU)`, e a máquina do Fly tem **1 vCPU** — ou
// seja, quatro conexões para servir um app inteiro e mais os workers. Um app
// dispara meia dúzia de chamadas ao abrir; com quatro conexões, e os workers
// disputando as mesmas, elas se enfileiram até o telefone desistir e a tela
// nunca terminar de carregar.
//
// Dezesseis é folgado sem ser irresponsável: o Postgres do Fly vem com
// `max_connections = 300`, e duas instâncias da API somam trinta e duas.
const maxConns = 16

// minConns mantém duas quentes. O Fly desliga a máquina ociosa e a religa na
// primeira chamada — sem isto, a rajada de abertura do app paga o aperto de mão
// com o banco uma conexão de cada vez, logo no pior momento.
const minConns = 2

// statementTimeout é o teto de uma consulta. Sem ele, uma consulta presa segura uma das
// conexões do pool para sempre, e dezesseis delas param a API inteira. As migrações não
// passam por aqui: usam conexão própria.
const statementTimeout = "15s"

func NewPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parsing the database URL: %w", err)
	}
	// `pool_max_conns` na URL continua mandando: quem precisar apertar numa
	// instância específica não fica refém de uma recompilação.
	if !strings.Contains(url, "pool_max_conns") {
		cfg.MaxConns = maxConns
	}
	if !strings.Contains(url, "pool_min_conns") {
		cfg.MinConns = minConns
	}
	if _, set := cfg.ConnConfig.RuntimeParams["statement_timeout"]; !set {
		cfg.ConnConfig.RuntimeParams["statement_timeout"] = statementTimeout
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	return pool, nil
}

// Migrate aplica todas as migrations embutidas pendentes e grava a impressão de
// cada uma que aplicar (ver `schema.go`). O golang-migrate usa advisory lock, e
// este passo pega o seu próprio por cima, então é seguro com várias instâncias
// subindo ao mesmo tempo.
func Migrate(databaseURL string) error {
	return MigrateFS(context.Background(), databaseURL, migrations.FS)
}

// migrateLockKey trava o `MigrateFS` inteiro entre instâncias. A trava do
// golang-migrate vale por passo; esta cobre o intervalo entre aplicar uma
// migração e gravar a impressão dela, para outra instância não aplicar a
// seguinte no meio.
const migrateLockKey int64 = 0x5A00_00F0

// MigrateFS é o `Migrate` com o diretório de migrações explícito — é como o
// teste põe duas migrações diferentes no mesmo número.
func MigrateFS(ctx context.Context, databaseURL string, fsys fs.FS) error {
	prints, err := PrintsOf(fsys)
	if err != nil {
		return err
	}
	byVersion := make(map[uint]MigrationPrint, len(prints))
	for _, p := range prints {
		byVersion[p.Version] = p
	}

	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connecting to migrate: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, migrateLockKey); err != nil {
		return fmt.Errorf("taking the migration lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), `select pg_advisory_unlock($1)`, migrateLockKey) }()

	// Fora das migrações numeradas de propósito: é metadado do migrador, como a
	// própria `schema_migrations`, e não pode disputar número com ninguém.
	if _, err := conn.Exec(ctx, `create table if not exists schema_fingerprints (
		version     bigint primary key,
		name        text not null,
		sha256      text not null,
		recorded_at timestamptz not null default now()
	)`); err != nil {
		return fmt.Errorf("creating schema_fingerprints: %w", err)
	}

	src, err := iofs.New(fsys, ".")
	if err != nil {
		return fmt.Errorf("reading embedded migrations: %w", err)
	}
	// O driver database/pgx/v5 do golang-migrate registra o scheme "pgx5".
	url := databaseURL
	for _, p := range []string{"postgresql://", "postgres://"} {
		if rest, ok := strings.CutPrefix(url, p); ok {
			url = "pgx5://" + rest
			break
		}
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, url)
	if err != nil {
		return fmt.Errorf("preparing migration: %w", err)
	}
	defer func() { _, _ = m.Close() }()

	record := func(v uint) error {
		p, ok := byVersion[v]
		if !ok {
			return nil
		}
		_, err := conn.Exec(ctx, `insert into schema_fingerprints (version, name, sha256)
			values ($1, $2, $3) on conflict (version) do nothing`, int64(p.Version), p.Name, p.SHA256)
		if err != nil {
			return fmt.Errorf("storing the fingerprint of %04d: %w", v, err)
		}
		return nil
	}

	// Linha de base, **uma vez só**: na primeira subida com esta tabela, as
	// migrações já aplicadas são dadas como as deste binário. É confiança, não
	// prova — e por isso só acontece com a tabela vazia. Preencher lacunas a
	// cada subida seria gravar a impressão do binário errado justamente no caso
	// que esta tabela existe para pegar.
	current, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return fmt.Errorf("reading the schema version: %w", err)
	}
	var recorded int
	if err := conn.QueryRow(ctx, `select count(*) from schema_fingerprints`).Scan(&recorded); err != nil {
		return fmt.Errorf("counting schema_fingerprints: %w", err)
	}
	if recorded == 0 && !dirty && current > 0 {
		for _, p := range prints {
			if p.Version > current {
				break
			}
			if err := record(p.Version); err != nil {
				return err
			}
		}
	}

	// Uma por vez, gravando a impressão logo depois de cada uma: o `m.Up()` de
	// uma tacada não diria quais aplicou.
	for {
		err := m.Steps(1)
		if errors.Is(err, migrate.ErrNoChange) || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("applying migrations: %w", err)
		}
		v, _, err := m.Version()
		if err != nil {
			return fmt.Errorf("reading the schema version: %w", err)
		}
		if err := record(v); err != nil {
			return err
		}
	}
}
