package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// ErrEmailNotSent sobe, ao contrário do que faz o ForgotPassword: aqui a pessoa já está
// logada, e dizer que o e-mail não saiu não revela nada a ninguém.
var ErrEmailNotSent = errors.New("could not send the email, try again in a moment")

// SendEmailCode manda o código que prova que o e-mail é da pessoa (ADR 12). Pedir de novo
// aposenta o anterior. Conta que já provou não recebe nada.
func (s *Service) SendEmailCode(ctx context.Context, user sqlc.User) error {
	if user.EmailVerifiedAt != nil {
		return nil
	}
	code, hash, err := GenerateResetCode()
	if err != nil {
		return err
	}
	if err := s.q.SaveEmailConfirmation(ctx, sqlc.SaveEmailConfirmationParams{
		UserID: user.ID, CodeHash: hash, ExpiresAt: time.Now().Add(s.resetTTL),
	}); err != nil {
		return fmt.Errorf("saving the confirmation code: %w", err)
	}
	body := fmt.Sprintf(
		"Hi, %s!\n\nYour code to confirm this email in the app is: %s\n\n"+
			"It is valid for %d minutes. If you did not ask for this, ignore this email.",
		user.Name, code, int(s.resetTTL.Minutes()),
	)
	if err := s.mailer.Send(ctx, user.Email, "Confirm your email", body); err != nil {
		s.log.Error("failed to send the confirmation email", "user_id", user.ID, "err", err)
		return ErrEmailNotSent
	}
	return nil
}

// ConfirmEmail confere o código. Errar cinco vezes pede um código novo.
func (s *Service) ConfirmEmail(ctx context.Context, userID uuid.UUID, code string) (sqlc.User, error) {
	want, err := s.q.TryEmailConfirmation(ctx, sqlc.TryEmailConfirmationParams{
		UserID: userID, MaxAttempts: maxResetAttempts,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.User{}, ErrInvalidCode
	}
	if err != nil {
		return sqlc.User{}, fmt.Errorf("checking the confirmation code: %w", err)
	}
	if subtle.ConstantTimeCompare(want, HashResetCode(code)) != 1 {
		return sqlc.User{}, ErrInvalidCode
	}
	var user sqlc.User
	err = s.inTx(ctx, func(q sqlc.Querier) error {
		if user, err = q.MarkEmailVerified(ctx, userID); err != nil {
			return fmt.Errorf("marking the email as confirmed: %w", err)
		}
		return q.DeleteEmailConfirmation(ctx, userID)
	})
	return user, err
}
