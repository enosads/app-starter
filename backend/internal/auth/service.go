package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/mail"
)

var (
	ErrEmailInUse         = errors.New("já existe uma conta com este e-mail")
	ErrInvalidCredentials = errors.New("e-mail ou senha incorretos")
	ErrInvalidToken       = errors.New("sessão inválida ou expirada")
	ErrInvalidCode        = errors.New("código inválido ou expirado")
	ErrWrongPassword      = errors.New("senha incorreta")
)

// ValidationError carrega uma mensagem legível para o usuário final.
type ValidationError struct{ Msg string }

func (e ValidationError) Error() string { return e.Msg }

const maxResetAttempts = 5

type Service struct {
	q          sqlc.Querier
	mailer     mail.Mailer
	log        *slog.Logger
	jwtSecret  []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	resetTTL   time.Duration
}

func NewService(q sqlc.Querier, mailer mail.Mailer,
	log *slog.Logger, jwtSecret []byte, accessTTL, refreshTTL, resetTTL time.Duration,
) *Service {
	return &Service{
		q: q, mailer: mailer, log: log,
		jwtSecret: jwtSecret, accessTTL: accessTTL, refreshTTL: refreshTTL, resetTTL: resetTTL,
	}
}

type Session struct {
	User            sqlc.User
	AccessToken     string
	AccessExpiresAt time.Time
	RefreshToken    string
}

type RegisterInput struct {
	Name     string
	Email    string
	Password string
}

var emailRegex = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func (s *Service) Register(ctx context.Context, in RegisterInput) (Session, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	switch {
	case len([]rune(in.Name)) < 3:
		return Session{}, ValidationError{"informe seu nome completo"}
	case !emailRegex.MatchString(in.Email):
		return Session{}, ValidationError{"e-mail inválido"}
	case len(in.Password) < 8:
		return Session{}, ValidationError{"a senha precisa ter pelo menos 8 caracteres"}
	}

	hash, err := HashPassword(in.Password)
	if err != nil {
		return Session{}, err
	}
	user, err := s.q.CreateUser(ctx, sqlc.CreateUserParams{
		Name:         in.Name,
		Email:        in.Email,
		PasswordHash: &hash,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Session{}, ErrEmailInUse
		}
		return Session{}, fmt.Errorf("criando usuário: %w", err)
	}
	s.log.Info("novo cadastro", "user_id", user.ID)
	return s.issueSession(ctx, user)
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	user, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Verificação dummy: mesmo custo de tempo de um login real,
			// para não revelar quais e-mails existem.
			VerifyPassword(password, DummyHash)
			return Session{}, ErrInvalidCredentials
		}
		return Session{}, fmt.Errorf("buscando usuário: %w", err)
	}
	// Conta só-social não tem senha: login por senha sempre falha (com custo dummy).
	if user.PasswordHash == nil {
		VerifyPassword(password, DummyHash)
		return Session{}, ErrInvalidCredentials
	}
	if !VerifyPassword(password, *user.PasswordHash) {
		return Session{}, ErrInvalidCredentials
	}
	return s.issueSession(ctx, user)
}

func (s *Service) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	record, err := s.q.GetRefreshTokenByHash(ctx, HashRefreshToken(refreshToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, ErrInvalidToken
		}
		return Session{}, fmt.Errorf("buscando refresh token: %w", err)
	}
	if record.RevokedAt != nil {
		// Token já rotacionado sendo reapresentado = possível roubo.
		// Revoga todas as sessões do usuário por segurança.
		s.log.Warn("reuso de refresh token detectado", "user_id", record.UserID)
		if err := s.q.RevokeUserRefreshTokens(ctx, record.UserID); err != nil {
			return Session{}, fmt.Errorf("revogando sessões: %w", err)
		}
		return Session{}, ErrInvalidToken
	}
	if time.Now().After(record.ExpiresAt) {
		return Session{}, ErrInvalidToken
	}
	user, err := s.q.GetUserByID(ctx, record.UserID)
	if err != nil {
		return Session{}, ErrInvalidToken
	}
	session, err := s.issueSession(ctx, user)
	if err != nil {
		return Session{}, err
	}
	newRecord, err := s.q.GetRefreshTokenByHash(ctx, HashRefreshToken(session.RefreshToken))
	if err != nil {
		return Session{}, fmt.Errorf("localizando novo token: %w", err)
	}
	if err := s.q.RotateRefreshToken(ctx, sqlc.RotateRefreshTokenParams{
		ID: record.ID, ReplacedBy: &newRecord.ID,
	}); err != nil {
		return Session{}, fmt.Errorf("rotacionando token: %w", err)
	}
	return session, nil
}

func (s *Service) Logout(ctx context.Context, userID uuid.UUID, refreshToken string) error {
	record, err := s.q.GetRefreshTokenByHash(ctx, HashRefreshToken(refreshToken))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // já não existe; logout é idempotente
		}
		return fmt.Errorf("buscando refresh token: %w", err)
	}
	if record.UserID != userID {
		return nil
	}
	return s.q.RevokeRefreshToken(ctx, record.ID)
}

func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	user, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // resposta idêntica exista ou não a conta
		}
		return fmt.Errorf("buscando usuário: %w", err)
	}
	if err := s.q.InvalidateUserPasswordResets(ctx, user.ID); err != nil {
		return fmt.Errorf("invalidando resets anteriores: %w", err)
	}
	code, hash, err := GenerateResetCode()
	if err != nil {
		return err
	}
	if _, err := s.q.CreatePasswordReset(ctx, sqlc.CreatePasswordResetParams{
		UserID:    user.ID,
		CodeHash:  hash,
		ExpiresAt: time.Now().Add(s.resetTTL),
	}); err != nil {
		return fmt.Errorf("criando reset: %w", err)
	}
	body := fmt.Sprintf(
		"Olá, %s!\n\nSeu código para redefinir a senha no app é: %s\n\n"+
			"Ele vale por %d minutos. Se você não pediu isso, ignore este e-mail.",
		user.Name, code, int(s.resetTTL.Minutes()),
	)
	if err := s.mailer.Send(ctx, user.Email, "Redefinição de senha", body); err != nil {
		// O erro do envio **não sobe**: subindo, ele vira 500 na rota, e 500 para
		// quem tem conta contra 204 para quem não tem diz, de fora e sem login,
		// quem está cadastrado. Fica no log, em nível de erro, que é
		// por onde o alarme (internal/health) enxerga.
		//
		// O custo é a pessoa não saber, na hora, que o e-mail não saiu — e é o
		// custo certo, porque a alternativa entrega a lista de contas a quem
		// perguntar.
		s.log.Error("falha ao enviar e-mail de redefinição", "user_id", user.ID, "err", err)
	}
	return nil
}

func (s *Service) ResetPassword(ctx context.Context, email, code, newPassword string) error {
	if len(newPassword) < 8 {
		return ValidationError{"a senha precisa ter pelo menos 8 caracteres"}
	}
	email = strings.ToLower(strings.TrimSpace(email))
	user, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		return ErrInvalidCode
	}
	reset, err := s.q.GetActivePasswordReset(ctx, user.ID)
	if err != nil {
		return ErrInvalidCode
	}
	attempts, err := s.q.IncrementResetAttempts(ctx, reset.ID)
	if err != nil {
		return fmt.Errorf("registrando tentativa: %w", err)
	}
	if attempts > maxResetAttempts {
		_ = s.q.InvalidateUserPasswordResets(ctx, user.ID)
		return ErrInvalidCode
	}
	if subtle.ConstantTimeCompare(reset.CodeHash, HashResetCode(code)) != 1 {
		return ErrInvalidCode
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.q.MarkPasswordResetUsed(ctx, reset.ID); err != nil {
		return fmt.Errorf("marcando reset como usado: %w", err)
	}
	if err := s.q.UpdatePassword(ctx, sqlc.UpdatePasswordParams{ID: user.ID, PasswordHash: &hash}); err != nil {
		return fmt.Errorf("atualizando senha: %w", err)
	}
	// Troca de senha derruba todas as sessões existentes.
	if err := s.q.RevokeUserRefreshTokens(ctx, user.ID); err != nil {
		return fmt.Errorf("revogando sessões: %w", err)
	}
	s.log.Info("senha redefinida", "user_id", user.ID)
	return nil
}

// ChangePassword troca a senha de quem já está logado.
//
// **Conta só-social define a primeira senha; não troca.** Quando
// `password_hash` é NULL não há senha atual a conferir, e exigir uma trancaria
// a pessoa para fora de um campo que ela nunca preencheu. É a mesma exceção que
// DeleteAccount escreve: a sessão autenticada já é a
// prova de identidade que a senha ausente não pode dar.
func (s *Service) ChangePassword(ctx context.Context, userID uuid.UUID, current, newPassword string) error {
	if len(newPassword) < 8 {
		return ValidationError{"a senha precisa ter pelo menos 8 caracteres"}
	}
	user, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("buscando usuário: %w", err)
	}
	if user.PasswordHash != nil && !VerifyPassword(current, *user.PasswordHash) {
		return ErrWrongPassword
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.q.UpdatePassword(ctx, sqlc.UpdatePasswordParams{ID: userID, PasswordHash: &hash}); err != nil {
		return fmt.Errorf("atualizando senha: %w", err)
	}
	// Troca de senha derruba todas as sessões existentes — a mesma regra do
	// reset, e pelo mesmo motivo: se a troca foi porque a senha vazou, deixar
	// de pé a sessão de quem a usou é não ter trocado nada.
	if err := s.q.RevokeUserRefreshTokens(ctx, userID); err != nil {
		return fmt.Errorf("revogando sessões: %w", err)
	}
	s.log.Info("senha trocada", "user_id", userID, "primeira", user.PasswordHash == nil)
	return nil
}

// DeleteAccount exige a senha quando a conta tem uma. O que a exclusão precisar
// alcançar **fora** do banco (cancelar cobrança, apagar arquivo) entra depois da
// conferência da senha e antes da primeira escrita: falhar ali tem de abortar.
func (s *Service) DeleteAccount(ctx context.Context, userID uuid.UUID, password string) error {
	user, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("buscando usuário: %w", err)
	}
	if user.PasswordHash != nil && !VerifyPassword(password, *user.PasswordHash) {
		return ErrWrongPassword
	}
	if err := s.q.DeleteUserRoles(ctx, userID); err != nil {
		return fmt.Errorf("removendo permissões: %w", err)
	}
	if err := s.q.AnonymizeUser(ctx, userID); err != nil {
		return fmt.Errorf("anonimizando usuário: %w", err)
	}
	if err := s.q.RevokeUserRefreshTokens(ctx, userID); err != nil {
		return fmt.Errorf("revogando sessões: %w", err)
	}
	s.log.Info("conta excluída (anonimizada)", "user_id", userID)
	return nil
}

func (s *Service) ValidateAccess(token string) (uuid.UUID, error) {
	return ValidateAccessToken(s.jwtSecret, token)
}

func (s *Service) issueSession(ctx context.Context, user sqlc.User) (Session, error) {
	access, expiresAt, err := GenerateAccessToken(s.jwtSecret, user.ID, s.accessTTL)
	if err != nil {
		return Session{}, err
	}
	refresh, hash, err := GenerateRefreshToken()
	if err != nil {
		return Session{}, err
	}
	if _, err := s.q.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: time.Now().Add(s.refreshTTL),
	}); err != nil {
		return Session{}, fmt.Errorf("guardando refresh token: %w", err)
	}
	return Session{
		User:            user,
		AccessToken:     access,
		AccessExpiresAt: expiresAt,
		RefreshToken:    refresh,
	}, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
