package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/enosads/app-starter/backend/internal/i18n"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/auth"
)

// businessError traduz os erros do serviço para HTTP. Erros não mapeados viram
// 500 genérico (o detalhe fica só no log).
func businessError(log *slog.Logger, err error) error {
	var val auth.ValidationError
	switch {
	case errors.As(err, &val):
		return errorf(http.StatusUnprocessableEntity, "validation", val.Msg)
	case errors.Is(err, auth.ErrEmailInUse):
		return errorf(http.StatusConflict, "email_in_use", err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		return errorf(http.StatusUnauthorized, "invalid_credentials", err.Error())
	case errors.Is(err, auth.ErrInvalidToken):
		return errorf(http.StatusUnauthorized, "invalid_session", err.Error())
	case errors.Is(err, auth.ErrInvalidCode):
		return errorf(http.StatusBadRequest, "invalid_code", err.Error())
	case errors.Is(err, auth.ErrProviderOff):
		return errorf(http.StatusServiceUnavailable, "provider_off", err.Error())
	case errors.Is(err, auth.ErrProviderUnreachable):
		log.Error("the sign-in provider did not answer", "err", err)
		return errorf(http.StatusServiceUnavailable, "provider_unreachable", auth.ErrProviderUnreachable.Error())
	case errors.Is(err, auth.ErrSocialTokenInvalid):
		return errorf(http.StatusUnauthorized, "social_token_invalid", err.Error())
	case errors.Is(err, auth.ErrProviderEmailMissing):
		return errorf(http.StatusUnprocessableEntity, "provider_email_missing", err.Error())
	case errors.Is(err, auth.ErrEmailNotSent):
		return errorf(http.StatusBadGateway, "email_not_sent", err.Error())
	case errors.Is(err, auth.ErrWrongPassword):
		return errorf(http.StatusForbidden, "wrong_password", err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		// As queries de leitura já filtram por visibilidade, então "não existe"
		// e "não pode ver" chegam aqui iguais — e devem sair iguais, para não
		// vazar a existência do recurso.
		return errorf(http.StatusNotFound, "not_found", "not found")
	default:
		log.Error("internal error", "err", err)
		return errorf(http.StatusInternalServerError, "internal_error", "something went wrong, please try again")
	}
}

// writeError escreve um Problem Details fora do fluxo do Huma. É usado pelos
// middlewares (autenticação e rate limit), que rodam no nível do chi e por isso
// não podem simplesmente devolver um erro.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	lang := i18n.Default.Language(r.Header.Get("Accept-Language"))
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(huma.ErrorModel{
		Type:   problemType(code),
		Title:  i18n.Default.Translate(lang, problemTitle(status)),
		Status: status,
		Detail: i18n.Default.Translate(lang, message),
	})
}
