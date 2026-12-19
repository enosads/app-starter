package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
)

// Entrar com Google e Apple (ADR 15). O app pega o token de identidade com o provedor e o manda
// para cá; quem confere assinatura, emissor, destinatário e validade é este arquivo.

var (
	ErrProviderOff          = errors.New("signing in with this provider is not available")
	ErrProviderUnreachable  = errors.New("signing in with this provider is unavailable right now")
	ErrSocialTokenInvalid   = errors.New("your sign-in could not be verified, try again")
	ErrProviderEmailMissing = errors.New("the provider did not confirm your email: create an account with a password")
)

// SocialIdentity é o que o provedor garante sobre a pessoa.
type SocialIdentity struct {
	Provider sqlc.AuthProvider
	Subject  string
	Email    string // vazio quando o provedor não garante que é dela
	Name     string
}

// SocialVerifier confere o token de identidade.
type SocialVerifier interface {
	Verify(ctx context.Context, provider sqlc.AuthProvider, idToken string) (SocialIdentity, error)
}

// devTokenPrefix marca o token de mentira, aceito só em desenvolvimento: "dev:" e o base64url de
// {"sub","email","name"}. É o que deixa o smoke entrar sem credencial.
const devTokenPrefix = "dev:"

// OIDCVerifier confere contra as chaves que o provedor publica.
type OIDCVerifier struct {
	devMode   bool
	issuers   map[sqlc.AuthProvider]string
	audiences map[sqlc.AuthProvider][]string

	mu        sync.Mutex
	providers map[sqlc.AuthProvider]*oidc.Provider
}

// NewOIDCVerifier recebe os client IDs aceitos. Vazio é provedor desligado.
func NewOIDCVerifier(google, apple []string, devMode bool) *OIDCVerifier {
	filled := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	}
	return &OIDCVerifier{
		devMode: devMode,
		issuers: map[sqlc.AuthProvider]string{
			sqlc.AuthProviderGoogle: "https://accounts.google.com",
			sqlc.AuthProviderApple:  "https://appleid.apple.com",
		},
		audiences: map[sqlc.AuthProvider][]string{
			sqlc.AuthProviderGoogle: filled(google), sqlc.AuthProviderApple: filled(apple),
		},
		providers: map[sqlc.AuthProvider]*oidc.Provider{},
	}
}

func (v *OIDCVerifier) Verify(ctx context.Context, provider sqlc.AuthProvider, idToken string) (SocialIdentity, error) {
	if payload, ok := strings.CutPrefix(idToken, devTokenPrefix); ok && v.devMode {
		return devIdentity(provider, payload)
	}
	audiences := v.audiences[provider]
	if len(audiences) == 0 {
		return SocialIdentity{}, ErrProviderOff
	}
	keys, err := v.provider(ctx, provider)
	if err != nil {
		return SocialIdentity{}, fmt.Errorf("%w: %w", ErrProviderUnreachable, err)
	}
	// O destinatário se confere à mão: cada plataforma tem o seu client ID no mesmo provedor. Sem
	// isto, o token que a pessoa deu a outro app entraria na conta dela aqui.
	token, err := keys.Verifier(&oidc.Config{SkipClientIDCheck: true}).Verify(ctx, idToken)
	if err != nil || !slices.ContainsFunc(token.Audience, func(id string) bool { return slices.Contains(audiences, id) }) {
		return SocialIdentity{}, ErrSocialTokenInvalid
	}
	var claims struct {
		Email string `json:"email"`
		Name  string `json:"name"`
		// O Google manda booleano; a Apple, às vezes o texto "true".
		EmailVerified any `json:"email_verified"`
	}
	if err := token.Claims(&claims); err != nil {
		return SocialIdentity{}, ErrSocialTokenInvalid
	}
	if claims.EmailVerified != true && claims.EmailVerified != "true" {
		claims.Email = ""
	}
	return identity(provider, token.Subject, claims.Email, claims.Name), nil
}

// provider guarda as chaves entre chamadas: a biblioteca as renova sozinha quando trocam.
func (v *OIDCVerifier) provider(ctx context.Context, provider sqlc.AuthProvider) (*oidc.Provider, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if p, ok := v.providers[provider]; ok {
		return p, nil
	}
	ctx = oidc.ClientContext(ctx, &http.Client{Timeout: 10 * time.Second})
	p, err := oidc.NewProvider(ctx, v.issuers[provider])
	if err != nil {
		return nil, err
	}
	v.providers[provider] = p
	return p, nil
}

func identity(provider sqlc.AuthProvider, subject, email, name string) SocialIdentity {
	return SocialIdentity{
		Provider: provider, Subject: subject,
		Email: strings.ToLower(strings.TrimSpace(email)), Name: strings.TrimSpace(name),
	}
}

func devIdentity(provider sqlc.AuthProvider, payload string) (SocialIdentity, error) {
	var claims struct{ Sub, Email, Name string }
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &claims) != nil || claims.Sub == "" {
		return SocialIdentity{}, ErrSocialTokenInvalid
	}
	return identity(provider, claims.Sub, claims.Email, claims.Name), nil
}

// LoginWithProvider entra, e cria a conta na primeira vez. O `name` é o que o app recebeu da
// Apple: ela só o diz na primeira autorização, e fora do token.
func (s *Service) LoginWithProvider(
	ctx context.Context, provider sqlc.AuthProvider, idToken, name string,
) (Session, error) {
	who, err := s.social.Verify(ctx, provider, idToken)
	if err != nil {
		return Session{}, err
	}
	known := sqlc.GetUserByIdentityParams{Provider: who.Provider, Subject: who.Subject}
	user, err := s.q.GetUserByIdentity(ctx, known)
	if err == nil {
		return s.issueSession(ctx, user)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Session{}, fmt.Errorf("looking up the identity: %w", err)
	}
	if who.Email == "" {
		return Session{}, ErrProviderEmailMissing
	}
	err = s.inTx(ctx, func(q sqlc.Querier) error {
		user, err = q.GetUserByEmail(ctx, who.Email)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			user, err = q.CreateUser(ctx, sqlc.CreateUserParams{Name: nameFor(who, name), Email: who.Email})
			if err != nil {
				return fmt.Errorf("creating the user: %w", err)
			}
		case err != nil:
			return fmt.Errorf("looking up user: %w", err)
		case user.EmailVerifiedAt == nil:
			// A conta pode ser de quem usou o e-mail de outra pessoa: o cadastro não confere. Quem
			// acabou de provar que é dono fica com ela, e a senha e as sessões antigas caem.
			if err := q.DropPassword(ctx, user.ID); err != nil {
				return fmt.Errorf("dropping the unproved password: %w", err)
			}
			if err := endSessions(ctx, q, user.ID); err != nil {
				return fmt.Errorf("revoking sessions: %w", err)
			}
		}
		if err := q.CreateAuthIdentity(ctx, sqlc.CreateAuthIdentityParams{
			Provider: who.Provider, Subject: who.Subject, UserID: user.ID,
		}); err != nil {
			return fmt.Errorf("linking the identity: %w", err)
		}
		if user, err = q.MarkEmailVerified(ctx, user.ID); err != nil {
			return fmt.Errorf("marking the email as confirmed: %w", err)
		}
		return nil
	})
	if isUniqueViolation(err) {
		// Dois toques ao mesmo tempo: o outro já criou a conta.
		user, err = s.q.GetUserByIdentity(ctx, known)
	}
	if err != nil {
		return Session{}, fmt.Errorf("signing in with the provider: %w", err)
	}
	s.log.Info("identity linked", "user_id", user.ID, "provider", who.Provider)
	return s.issueSession(ctx, user)
}

func nameFor(who SocialIdentity, fromApp string) string {
	local, _, _ := strings.Cut(who.Email, "@")
	for _, name := range []string{who.Name, strings.TrimSpace(fromApp)} {
		if CheckName(name) == nil {
			return name
		}
	}
	return local
}
