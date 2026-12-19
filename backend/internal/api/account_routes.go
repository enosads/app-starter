package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// authRoutes registra as rotas: autenticação.
func (s *Server) authRoutes(api huma.API, limits routeLimits) {
	huma.Register(api, huma.Operation{
		OperationID:   "register",
		Method:        http.MethodPost,
		Path:          "/v1/auth/register",
		Summary:       "Create account",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(limits.register)},
	}, s.register)

	huma.Register(api, huma.Operation{
		OperationID: "login",
		Method:      http.MethodPost,
		Path:        "/v1/auth/login",
		Summary:     "Sign in with email and password",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.login)},
	}, s.login)

	huma.Register(api, huma.Operation{
		OperationID: "social-sign-in",
		Method:      http.MethodPost,
		Path:        "/v1/auth/social",
		Summary:     "Sign in with Google or Apple",
		Description: "Creates the account on the first time, and links to the one that already has the email the provider confirmed. A provider this server has not set up returns 503.",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.login)},
	}, s.social)

	huma.Register(api, huma.Operation{
		OperationID: "refresh-session",
		Method:      http.MethodPost,
		Path:        "/v1/auth/refresh",
		Summary:     "Renew the session",
		Description: "The refresh token is rotated on every use. Reusing an already rotated token revokes all sessions (theft detection).",
		Tags:        []string{tagAuth},
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.login)},
	}, s.refresh)

	huma.Register(api, huma.Operation{
		OperationID:   "forgot-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/forgot",
		Summary:       "Request a recovery code",
		Description:   "Returns 204 even for an email that does not exist, so it does not reveal who has an account.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(limits.password)},
	}, s.forgotPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "reset-password",
		Method:        http.MethodPost,
		Path:          "/v1/auth/password/reset",
		Summary:       "Change the password with the code",
		Description:   "A wrong or expired code returns 400.",
		Tags:          []string{tagAuth},
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(limits.password)},
	}, s.resetPassword)

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/v1/auth/logout",
		Summary:       "Sign out",
		Description:   "Revokes the given refresh token.",
		Tags:          []string{tagAuth},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.logout)
}

// profileRoutes registra as rotas: perfil.
func (s *Server) profileRoutes(api huma.API, limits routeLimits) {
	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/v1/me",
		Summary:     "Data of the authenticated account",
		Description: "Includes the **permissions**. The app uses `roles` to decide to hide management actions — the real permission is always checked here.",
		Tags:        []string{tagProfile},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.me)

	huma.Register(api, huma.Operation{
		OperationID: "update-me",
		Method:      http.MethodPatch,
		Path:        "/v1/me",
		Summary:     "Change the name or the photo",
		Description: "Only what is sent changes. The photo goes up first, with `POST /v1/media/presign` and the purpose `avatar`.",
		Tags:        []string{tagProfile},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.updateMe)

	huma.Register(api, huma.Operation{
		OperationID:   "send-email-code",
		Method:        http.MethodPost,
		Path:          "/v1/me/email/code",
		Summary:       "Send the code that confirms the email",
		Description:   "A new code replaces the previous one. Does nothing when the email is already confirmed.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(limits.password), asHumaMiddleware(s.authenticated)},
	}, s.sendEmailCode)

	huma.Register(api, huma.Operation{
		OperationID: "confirm-email",
		Method:      http.MethodPost,
		Path:        "/v1/me/email/confirm",
		Summary:     "Confirm the email with the code",
		Description: "A wrong or expired code returns 400. After five wrong attempts, ask for a new one.",
		Tags:        []string{tagProfile},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.password), asHumaMiddleware(s.authenticated)},
	}, s.confirmEmail)

	huma.Register(api, huma.Operation{
		OperationID:   "change-password",
		Method:        http.MethodPut,
		Path:          "/v1/me/password",
		Summary:       "Change the password",
		Description:   "Ends every session, including the one that asked.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.changePassword)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-me",
		Method:        http.MethodDelete,
		Path:          "/v1/me",
		Summary:       "Delete the account",
		Description:   "Anonymizes the account and ends its sessions. Requires the password when the account has one.",
		Tags:          []string{tagProfile},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.deleteMe)
}
