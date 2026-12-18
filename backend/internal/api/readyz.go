package api

// O `/readyz`, e por que ele não é o `/healthz`.
//
// # A pergunta que o `/healthz` nunca fez
//
// Num projeto anterior, a produção parou de responder em toda rota que toca o banco, e
// o `/healthz` respondeu 200 o tempo todo — porque ele não toca no banco. O
// health check do Fly ficou verde, e a única forma de descobrir foi alguém
// tentar abrir o app.
//
// A saída **não** é fazer o `/healthz` consultar o banco. Ele é o check do
// orquestrador, chamado a cada trinta segundos; se ele reprovasse quando o
// Postgres oscila, o Fly mataria e reiniciaria a máquina — o que não conserta
// banco nenhum e transforma uma oscilação em laço de reboot. Liveness e
// readiness são perguntas diferentes:
//
//   - **liveness** (`/healthz`): o processo está de pé? Quem pergunta é o Fly, e
//     a resposta certa a "não" é reiniciar.
//   - **readiness** (`/readyz`): ele consegue fazer o trabalho? Quem pergunta é
//     o alarme, e a resposta certa a "não" é **avisar alguém**.
//
// Por isso são duas rotas, e por isso o check do `fly.toml` continua no
// `/healthz`. Ver a ADR 02.
//
// # Por que ele não pinga aqui dentro
//
// A rota é pública, e uma rota pública que abre conexão a cada chamada é uma
// rota pública que derruba o banco quando alguém a chama em série. O que ela
// publica é o **último retrato do vigia**, que olha a cada trinta segundos —
// cache de graça, e o número que ela devolve é o mesmo que o alarme está
// usando para decidir.

import (
	"context"
	"net/http"

	"github.com/enosads/app-starter/backend/internal/health"
)

type readyzOutput struct {
	// Status é o código HTTP: 200 quando dá para trabalhar, **503 quando não**.
	// A sonda externa (`ops/probe/`) olha só isto — um Cloudflare Worker com
	// dez milissegundos de CPU não é lugar de interpretar corpo de JSON.
	Status int
	Body   health.Snapshot
}

func (s *Server) readyz(_ context.Context, _ *struct{}) (*readyzOutput, error) {
	// Sem vigia — todo teste de handler — a rota responde o que
	// o `/healthz` responderia. Ela não deve inventar saúde que não mediu, mas
	// também não pode ser 503 por ausência de instrumentação: um "fora do ar"
	// falso ensina a ignorar o alarme tão rápido quanto um verde falso.
	if s.health == nil {
		return &readyzOutput{
			Status: http.StatusOK,
			Body:   health.Snapshot{Status: "ok", DBOK: true, SchemaOK: true, Workers: []health.WorkerSnapshot{}, Incidents: []string{}},
		}, nil
	}

	r := s.health.Snapshot()
	status := http.StatusServiceUnavailable
	if r.Ready() {
		status = http.StatusOK
	}
	return &readyzOutput{Status: status, Body: r}, nil
}
