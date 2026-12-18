package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

type ctxKey string

const ctxUser ctxKey = "user"

// As operações do Huma recebem context.Context em vez de *http.Request, mas os
// middlewares do chi continuam sendo quem popula o contexto — daí as duas
// variantes abaixo, que são a forma canônica para os handlers.

// userIn devolve o usuário autenticado. O pânico quando não há é proposital: é
// a rede de segurança contra registrar por engano uma operação de escrita sem o
// middleware authenticated. Em rota pública use optionalUserIn.
func userIn(ctx context.Context) sqlc.User {
	return ctx.Value(ctxUser).(sqlc.User)
}

func optionalUserIn(ctx context.Context) (sqlc.User, bool) {
	u, ok := ctx.Value(ctxUser).(sqlc.User)
	return u, ok
}

func (s *Server) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			writeError(w, r, http.StatusUnauthorized, "unauthenticated", "sign in to continue")
			return
		}
		userID, err := s.svc.ValidateAccess(token)
		if err != nil {
			writeError(w, r, http.StatusUnauthorized, "invalid_session", "invalid or expired session")
			return
		}
		user, err := s.q.GetUserByID(r.Context(), userID)
		if err != nil {
			// Conta que não existe é 401. Qualquer outro erro é nosso: com o banco fora,
			// um 401 diria ao app que a sessão dele não vale.
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, r, http.StatusUnauthorized, "invalid_session", "invalid or expired session")
				return
			}
			s.log.Error("authentication: looking up user", "err", err)
			writeError(w, r, http.StatusInternalServerError, "internal_error", "something went wrong, please try again")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUser, user)))
	})
}

// optionalAuth resolve o usuário quando há um Bearer válido e segue em frente
// quando não há. O portão aberto exige que rota pública nunca responda 401:
// token ausente, inválido ou expirado é tratado como visitante anônimo.
func (s *Server) optionalAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			next.ServeHTTP(w, r)
			return
		}
		userID, err := s.svc.ValidateAccess(token)
		if err != nil {
			next.ServeHTTP(w, r) // token inválido ou expirado: segue anônimo
			return
		}
		user, err := s.q.GetUserByID(r.Context(), userID)
		if err != nil {
			next.ServeHTTP(w, r) // conta excluída ou banco fora: segue anônimo
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUser, user)))
	})
}

// logRequests registra a requisição e, de passagem, conta as respostas para o
// vigia.
//
// **A contagem entra aqui, e não num middleware novo, porque o `statusRecorder`
// já existe**: ele é o único lugar do backend que vê o status de toda resposta,
// inclusive as que o Huma escreve sem passar por handler nosso. Um middleware
// separado seria um segundo envelope em volta de todo pedido para ler o que
// este já lê.
//
// `countStatus` pode ser nil — sem vigia, nenhum custo.
func logRequests(log *slog.Logger, countStatus func(status int)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			if countStatus != nil {
				countStatus(rec.status)
			}
			log.Info(
				"req",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// Unwrap entrega o ResponseWriter de baixo para quem precisa de mais do que a
// interface `http.ResponseWriter` oferece.
//
// Embutir a interface promove só os três métodos dela, então este envelope não é
// `http.Flusher` nem `http.Hijacker`. É por esta cadeia que o ResponseController
// acha os dois: sem ela, SSE entrega um evento e morre, e WebSocket nem abre.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func recoverPanic(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					sentry.CurrentHub().Recover(rec)
					log.Error("panic in the request", "panic", rec, "path", r.URL.Path)
					writeError(w, r, http.StatusInternalServerError, "internal_error",
						"something went wrong, please try again")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
