package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

type registerDeviceInput struct {
	Body struct {
		Token    string `json:"token" doc:"The device token: from APNs in hexadecimal, or from FCM"`
		Platform string `json:"platform" enum:"ios,android"`
	}
}

// registerDevice liga o aparelho à conta (ADR 14). O app chama a cada abertura, porque o sistema
// troca o token sem avisar.
func (s *Server) registerDevice(ctx context.Context, in *registerDeviceInput) (*struct{}, error) {
	token := strings.TrimSpace(in.Body.Token)
	if token == "" || len(token) > 4096 {
		return nil, validationError("invalid device token")
	}
	if err := s.q.SaveDevice(ctx, sqlc.SaveDeviceParams{
		UserID: userIn(ctx).ID, Token: token, Platform: in.Body.Platform,
	}); err != nil {
		return nil, businessError(s.log, err)
	}
	return nil, nil
}

func (s *Server) pushRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID:   "register-device",
		Method:        http.MethodPut,
		Path:          "/v1/me/device",
		Summary:       "Register the device for notifications",
		Description:   "Idempotent. A device belongs to the last account that registered it; signing out removes it.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.registerDevice)
}
