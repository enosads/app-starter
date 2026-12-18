package db

// A trava consultiva dos workers, e a conexão em que o trabalho roda.
//
// # O impasse que isto existe para impedir
//
// Os workers fazem todos a mesma dança: pegar uma trava de sessão,
// para que numa implantação rolante só uma instância trabalhe, e então
// trabalhar. Cada um tinha a sua cópia do mesmo `lock()`, e todas as cópias
// erravam do mesmo jeito — pegavam a trava numa conexão e faziam as consultas
// **noutra**, tirada do mesmo pool.
//
// Advisory lock é de sessão: devolver a conexão ao pool no meio do caminho
// espalharia a trava por requisições que nada têm a ver com o worker. Até aí a
// conexão dedicada estava certa. O erro era **segurá-la enquanto se pede a
// segunda**.
//
// `pgxpool.New` sem configuração usa `max(4, NumCPU)`, e a máquina do Fly tem
// 1 vCPU — o pool padrão tem **quatro** conexões. Com quatro workers, um
// arranque em que os quatro peguem a trava antes de qualquer um pedir a segunda
// conexão trava o processo inteiro: as quatro conexões presas, os quatro
// esperando uma quinta que não existe, e `Acquire` no contexto do servidor não
// tem prazo. O banco fica ocioso, `/healthz` responde 200 porque não toca no
// banco, e todo o resto pendura até o cliente desistir — que foi exatamente o
// que aconteceu ao acrescentar o quarto worker num projeto anterior.
//
// A saída não é um pool maior. Pool maior adia: enquanto um worker puder
// esperar segurando conexão, existe um número de workers que fecha o cerco. A
// saída é **não pedir a segunda** — quem tem a trava trabalha na conexão da
// trava. Aí cada worker vale uma conexão, o impasse deixa de ser possível em
// qualquer tamanho de pool, e o tamanho do pool volta a ser o que devia sempre
// ter sido: uma questão de vazão.

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// esperaPelaTrava é o quanto um worker espera por conexão antes de desistir da
// passada.
//
// Ele **não** pode esperar para sempre. Um worker que espera indefinidamente
// por uma conexão é um worker que, no dia em que o pool aperta, some sem dizer
// nada e leva junto a única pista — e a passada seguinte vem em trinta segundos
// de qualquer jeito. Desistir e registrar é melhor que pendurar.
const lockWait = 5 * time.Second

// OnLockDone é o batimento dos workers, e é opcional.
//
// **Por que um gancho, e não um parâmetro.** Os workers passam por aqui
// e por mais nenhum lugar em comum. Um parâmetro novo mudaria todas as
// assinaturas, construtores e testes deles para dizer a mesma coisa N vezes; o gancho diz uma vez, no único ponto por onde todos
// passam — e um worker novo ganha batimento de graça, do mesmo jeito que já
// ganha a conexão única e o prazo de espera.
//
// O `main.go` liga isto no `health.Monitor`. Nulo é o padrão, e é o que vale nos
// testes: sem vigia, nenhum custo.
var OnLockDone func(key int64, err error)

// WithAdvisoryLock roda `fn` com a trava `key` presa, e com um `*sqlc.Queries`
// amarrado à **mesma** conexão que segura a trava.
//
// O booleano diz se a trava foi conseguida. Falso não é erro: significa que
// outra instância está com ela, e a passada dela cobre o mesmo trabalho.
//
// Um worker em teste, sem pool, chama a própria passada direto.
func WithAdvisoryLock(
	ctx context.Context,
	pool *pgxpool.Pool,
	log *slog.Logger,
	key int64,
	fn func(q *sqlc.Queries) error,
) (acquired bool, err error) {
	// O batimento sai **de toda saída**, inclusive das que falham: o que ele
	// prova é que a goroutine do worker está viva e voltou. O impasse
	// é exatamente o caso em que ela não volta — quatro workers
	// presos em `Acquire`, esperando uma quinta conexão que não vinha —, e um
	// worker que trava **dentro** da trava também para de bater. Ver
	// `internal/health`.
	defer func() {
		if OnLockDone != nil {
			OnLockDone(key, err)
		}
	}()

	// A espera é só pela conexão. O trabalho em si roda no contexto do
	// chamador, que é o do servidor: uma passada demorada não pode ser cortada
	// no meio por um prazo que existe para outra coisa.
	waitCtx, cancelWait := context.WithTimeout(ctx, lockWait)
	defer cancelWait()

	conn, err := pool.Acquire(waitCtx)
	if err != nil {
		return false, fmt.Errorf("conexão para a trava %#x: %w", key, err)
	}
	defer conn.Release()

	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&acquired); err != nil {
		return false, fmt.Errorf("pegando a trava %#x: %w", key, err)
	}
	if !acquired {
		return false, nil
	}
	defer func() {
		// `WithoutCancel` porque a trava tem de ser solta mesmo quando o
		// servidor está descendo: a conexão volta ao pool, e uma conexão
		// reaproveitada com trava presa envenenaria a próxima requisição.
		if _, err := conn.Exec(context.WithoutCancel(ctx),
			"SELECT pg_advisory_unlock($1)", key); err != nil {
			log.Error("não foi possível soltar a trava", "chave", fmt.Sprintf("%#x", key), "err", err)
		}
	}()

	return true, fn(sqlc.New(conn))
}
