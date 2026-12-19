package api

// As falhas dos apps (ADR 16). O app que caiu conta na próxima abertura; aqui elas são somadas, e só
// a que ninguém tinha visto toca o alarme.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

const (
	newCrashesPerDay = 50
	crashesShown     = 100
)

type crashInput struct {
	Body struct {
		Platform   string `json:"platform" enum:"ios,android"`
		AppVersion string `json:"app_version" maxLength:"60" example:"1.4.0 (87)"`
		System     string `json:"system" maxLength:"60" example:"iOS 26.1"`
		Title      string `json:"title" maxLength:"200" doc:"The kind of failure, such as SIGTRAP or IllegalStateException. Never the message: it can carry what the person typed"`
		Stack      string `json:"stack" maxLength:"20000" doc:"One frame per line, the innermost first"`
	}
}

func (s *Server) reportCrash(ctx context.Context, in *crashInput) (*struct{}, error) {
	// O Postgres recusa o byte nulo em texto.
	clean := func(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\x00", "")) }
	c := sqlc.SaveNewAppCrashParams{
		Platform: in.Body.Platform, AppVersion: clean(in.Body.AppVersion), System: clean(in.Body.System),
		Title: clean(in.Body.Title), Stack: clean(in.Body.Stack), DailyLimit: newCrashesPerDay,
	}
	if c.Title == "" || c.AppVersion == "" {
		return nil, validationError("the crash report is incomplete")
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{c.Platform, c.AppVersion, c.Title, c.Stack}, "\x00")))
	c.Fingerprint = sum[:]

	known, err := s.q.CountAgainAppCrash(ctx, sqlc.CountAgainAppCrashParams{Fingerprint: c.Fingerprint, System: c.System})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if known > 0 {
		return nil, nil
	}
	saved, err := s.q.SaveNewAppCrash(ctx, c)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if saved == 0 {
		s.log.Warn("crash report discarded: too many new ones today", "platform", c.Platform, "version", c.AppVersion)
		return nil, nil
	}
	// É o `Error` que avisa alguém (ADR 02), uma vez por falha.
	where, _, _ := strings.Cut(c.Stack, "\n")
	s.log.Error("the app crashed in a new way", "platform", c.Platform, "version", c.AppVersion, "title", c.Title, "where", where)
	return nil, nil
}

type crashJSON struct {
	ID          string    `json:"id"`
	Platform    string    `json:"platform"`
	AppVersion  string    `json:"app_version"`
	System      string    `json:"system" doc:"The system of the last report"`
	Title       string    `json:"title"`
	Stack       string    `json:"stack"`
	Times       int32     `json:"times"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

type listCrashesOutput struct {
	Body struct {
		Crashes []crashJSON `json:"crashes"`
	}
}

func (s *Server) listCrashes(ctx context.Context, _ *struct{}) (*listCrashesOutput, error) {
	if _, err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.ListAppCrashes(ctx, crashesShown)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	out := &listCrashesOutput{}
	out.Body.Crashes = make([]crashJSON, 0, len(rows))
	for _, c := range rows {
		out.Body.Crashes = append(out.Body.Crashes, crashJSON{
			ID: hex.EncodeToString(c.Fingerprint), Platform: c.Platform, AppVersion: c.AppVersion, System: c.System,
			Title: c.Title, Stack: c.Stack, Times: c.Times, FirstSeenAt: c.FirstSeenAt, LastSeenAt: c.LastSeenAt,
		})
	}
	return out, nil
}

// crashRoutes registra as rotas: falhas dos apps.
func (s *Server) crashRoutes(api huma.API, limits routeLimits) {
	huma.Register(api, huma.Operation{
		OperationID:   "report-crash",
		Method:        http.MethodPost,
		Path:          "/v1/crashes",
		Summary:       "Report that the app crashed",
		Description:   "Open, because the app can crash before anyone signs in. The report does not say whose it is.",
		Tags:          []string{tagApp},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(limits.crash)},
	}, s.reportCrash)

	huma.Register(api, huma.Operation{
		OperationID: "list-crashes",
		Method:      http.MethodGet,
		Path:        "/v1/admin/crashes",
		Summary:     "List the app crashes",
		Description: "Requires **Admin**. The latest 100, grouped. One that stops happening leaves the list after 90 days.",
		Tags:        []string{tagAdmin},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.listCrashes)
}
