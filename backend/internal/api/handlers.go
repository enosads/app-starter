package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/enosads/app-starter/backend/internal/auth"
	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/health"
	"github.com/enosads/app-starter/backend/internal/mail"
	"github.com/enosads/app-starter/backend/internal/media"
	"github.com/enosads/app-starter/backend/internal/push"
)

// Deps são as dependências do servidor. É um struct, e não uma lista de
// parâmetros: sete argumentos posicionais viram troca silenciosa de um pelo outro.
type Deps struct {
	Auth    *auth.Service
	Queries sqlc.Querier
	// Pool é usado só onde precisa de transação (ver inTx). Pode ser nil em
	// teste que não escreva.
	Pool  *pgxpool.Pool
	Log   *slog.Logger
	Media media.Storage
	// RelaxLimits desliga o rate limit por IP (dev/testes locais).
	RelaxLimits bool
	// ClientIPHeader é o cabeçalho em que o proxy escreve o IP de quem chama.
	// Vazio = o endereço da conexão. Ver `clientIP`.
	ClientIPHeader string
	// DevRoutes expõe as rotas de conveniência de desenvolvimento.
	DevRoutes bool
	// MediaEnabled é falso quando não há armazenamento utilizável: o presign
	// responde 503 e o resto da API segue funcionando.
	MediaEnabled bool
	// EmailCodesEnabled diz se dá para **entregar** um código: o de redefinir a senha e o de
	// confirmar o e-mail.
	// Em dev é sempre verdadeiro (o `mail.LogMailer` escreve o código no
	// terminal); em produção exige mailer de verdade — ver `forgotPassword`.
	EmailCodesEnabled bool
	// Legal é quem responde pelo app nas páginas de privacidade e termos (ADR 13).
	Legal LegalInfo
	// Push nulo é o app sem notificação (ADR 14).
	Push *push.Service
	// SignIn diz aos apps que botões de entrar mostrar (ADR 15).
	SignIn SignInOptions
	Mailer mail.Mailer
	// MailEnabled diz se existe mailer que entrega na caixa de alguém.
	MailEnabled bool
	// PublicBaseURL é a raiz pública do servidor, para os links que saem dele.
	PublicBaseURL string
	// SessionSecret assina o cookie do test notebook.
	SessionSecret []byte
	// IOSRelease e AndroidRelease são a versão mínima de cada app. Nil = nenhuma recusada.
	IOSRelease     *AppRelease
	AndroidRelease *AppRelease
	// Health é o vigia do processo, e é quem responde o `/readyz`. Nil em
	// teste: a rota então responde "ok" sem inventar medição (ver `readyz.go`).
	Health *health.Monitor
}

type Server struct {
	svc               *auth.Service
	q                 sqlc.Querier
	pool              *pgxpool.Pool
	log               *slog.Logger
	media             media.Storage
	relaxLimits       bool
	clientIPHeader    string
	devRoutes         bool
	mediaEnabled      bool
	emailCodesEnabled bool
	mailer            mail.Mailer
	mailEnabled       bool
	publicBaseURL     string
	sessionSecret     []byte
	authz             *authz.Loader
	health            *health.Monitor
	legal             LegalInfo
	push              *push.Service
	signIn            SignInOptions
	iosRelease        *AppRelease
	androidRelease    *AppRelease
}

func NewServer(d Deps) *Server {
	return &Server{
		svc:               d.Auth,
		q:                 d.Queries,
		pool:              d.Pool,
		log:               d.Log,
		media:             d.Media,
		relaxLimits:       d.RelaxLimits,
		clientIPHeader:    d.ClientIPHeader,
		devRoutes:         d.DevRoutes,
		mediaEnabled:      d.MediaEnabled,
		emailCodesEnabled: d.EmailCodesEnabled,
		mailer:            d.Mailer,
		// A conjunção aqui é o que poupa cada handler de conferir as duas coisas.
		mailEnabled:   d.MailEnabled && d.Mailer != nil,
		publicBaseURL: strings.TrimSuffix(d.PublicBaseURL, "/"),
		sessionSecret: d.SessionSecret,
		authz:         authz.NewLoader(d.Queries),
		health:        d.Health,
		legal:         d.Legal,
		push:          d.Push,
		signIn:        d.SignIn,
		iosRelease:    d.IOSRelease, androidRelease: d.AndroidRelease,
	}
}

// inTx roda fn numa transação. sqlc.New(tx) satisfaz Querier, então o handler
// continua falando com a mesma interface de sempre.
//
//nolint:unused // a fatia de exemplo grava numa tabela só; a primeira que gravar em duas usa isto
func (s *Server) inTx(ctx context.Context, fn func(q sqlc.Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no caminho feliz o commit já aconteceu
	if err := fn(sqlc.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// actorFrom monta o contexto de acesso da requisição: anônimo quando não há
// usuário, com as permissões carregadas quando há.
func (s *Server) actorFrom(ctx context.Context) (authz.Actor, error) {
	u, ok := optionalUserIn(ctx)
	if !ok {
		return authz.Anonymous, nil
	}
	return s.authz.ActorFor(ctx, u)
}

func validationError(message string) error {
	return errorf(http.StatusUnprocessableEntity, "validation", message)
}

// --- payloads ---

type userJSON struct {
	ID    uuid.UUID `json:"id" format:"uuid"`
	Name  string    `json:"name" example:"Maria Silva"`
	Email string    `json:"email" example:"maria@example.com"`
	// O app mostra o convite a confirmar enquanto for falso (ADR 12).
	EmailVerified bool      `json:"email_verified" doc:"Whether the person proved the email is theirs"`
	HasPassword   bool      `json:"has_password" doc:"False for someone who only signs in with Google or Apple"`
	PhotoURL      string    `json:"photo_url,omitempty" doc:"Missing for someone with no photo"`
	Roles         []string  `json:"roles" doc:"The user's permissions. Empty for someone who has none — this is how the app decides to hide management actions"`
	CreatedAt     time.Time `json:"created_at"`
}

type sessionJSON struct {
	AccessToken     string    `json:"access_token" doc:"Valid for 15 minutes; send it in Authorization: Bearer"`
	AccessExpiresAt time.Time `json:"access_expires_at"`
	RefreshToken    string    `json:"refresh_token" doc:"Valid for 30 days and rotated on every use"`
	User            userJSON  `json:"user"`
}

func (s *Server) userJSON(ctx context.Context, u sqlc.User) userJSON {
	return userJSON{
		ID: u.ID, Name: u.Name, Email: u.Email, EmailVerified: u.EmailVerifiedAt != nil,
		HasPassword: u.PasswordHash != nil,
		PhotoURL:    s.photoURL(u), Roles: s.userRoles(ctx, u), CreatedAt: u.CreatedAt,
	}
}

func (s *Server) photoURL(u sqlc.User) string {
	if u.PhotoKey == nil || s.media == nil {
		return ""
	}
	return s.media.PublicURL(*u.PhotoKey)
}

// userRoles lista as permissões do usuário. Vai junto no /v1/me e na sessão:
// sem isso o app pediria /v1/me logo depois de entrar só para saber se desenha
// o botão de publicar.
//
// Falha vira lista vazia: o app apenas esconde as ações de gestão, e o backend
// continua sendo o portão de verdade.
func (s *Server) userRoles(ctx context.Context, u sqlc.User) []string {
	rows, err := s.q.ListUserRoles(ctx, u.ID)
	if err != nil {
		s.log.Error("could not load the user's permissions", "err", err, "user_id", u.ID)
		return []string{}
	}
	roles := make([]string, 0, len(rows))
	for _, r := range rows {
		roles = append(roles, string(r))
	}
	return roles
}

func (s *Server) sessionJSON(ctx context.Context, sess auth.Session) sessionJSON {
	return sessionJSON{
		AccessToken:     sess.AccessToken,
		AccessExpiresAt: sess.AccessExpiresAt,
		RefreshToken:    sess.RefreshToken,
		User:            s.userJSON(ctx, sess.User),
	}
}

// --- operações públicas ---

type healthOutput struct {
	Body struct {
		Status string `json:"status" example:"ok"`
	}
}

// healthz é liveness, e **não pode tocar o banco** (ADR 02): reprovar nele faz o
// orquestrador matar a máquina. Quem prova o banco é o `/readyz`.
func (s *Server) healthz(_ context.Context, _ *struct{}) (*healthOutput, error) {
	out := &healthOutput{}
	out.Body.Status = "ok"
	return out, nil
}

type appOutput struct {
	Body struct {
		Features      map[string]bool `json:"features" doc:"The stored flags. A missing key means 'keep the app's factory value'"`
		IOS           *AppRelease     `json:"ios,omitempty" doc:"Missing when no iPhone version is refused"`
		Android       *AppRelease     `json:"android,omitempty" doc:"Missing when no Android version is refused"`
		PushPlatforms []string        `json:"push_platforms" doc:"Where this server can send notifications. The app only offers them when its platform is here"`
		SignIn        SignInOptions   `json:"sign_in" doc:"The ways to sign in besides the password"`
	}
}

// SignInOptions são os provedores ligados neste servidor. Os client IDs são públicos por natureza,
// e vêm daqui para o app não precisar de versão nova quando um deles mudar.
type SignInOptions struct {
	GoogleIOSClientID string `json:"google_ios_client_id,omitempty" doc:"Missing when Google is off on iPhone"`
	GoogleWebClientID string `json:"google_web_client_id,omitempty" doc:"The one Android uses. Missing when Google is off there"`
	Apple             bool   `json:"apple" doc:"Only the iPhone offers it"`
}

// AppRelease é o aviso de "atualize o app" de uma plataforma (ADR 10).
type AppRelease struct {
	MinVersion string `json:"min_version" doc:"Below this version the app shows only the update screen" example:"1.4.0"`
	StoreURL   string `json:"store_url,omitempty" doc:"Where to update. Missing, the screen has no button"`
}

// getApp é o que o app busca no boot, com ou sem conta.
func (s *Server) getApp(ctx context.Context, _ *struct{}) (*appOutput, error) {
	out := &appOutput{}
	out.Body.Features = s.currentFlags(ctx)
	out.Body.PushPlatforms = []string{}
	if s.push != nil {
		out.Body.PushPlatforms = s.push.Platforms()
	}
	out.Body.IOS, out.Body.Android = s.iosRelease, s.androidRelease
	out.Body.SignIn = s.signIn
	return out, nil
}

// --- autenticação ---

type sessionOutput struct {
	Body sessionJSON
}

// As restrições de valor (formato de e-mail, tamanho de senha) ficam
// documentadas mas não são declaradas como schema: quem valida é o service, que
// responde com a nossa frase e é o que o app mostra. Ao schema cabe a estrutura.
type registerInput struct {
	Body struct {
		Name     string `json:"name" doc:"Full name"`
		Email    string `json:"email"`
		Password string `json:"password" doc:"At least 8 characters"`
	}
}

func (s *Server) register(ctx context.Context, in *registerInput) (*sessionOutput, error) {
	sess, err := s.svc.Register(ctx, auth.RegisterInput{
		Name: in.Body.Name, Email: in.Body.Email, Password: in.Body.Password,
	})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &sessionOutput{Body: s.sessionJSON(ctx, sess)}, nil
}

type loginInput struct {
	Body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
}

func (s *Server) login(ctx context.Context, in *loginInput) (*sessionOutput, error) {
	sess, err := s.svc.Login(ctx, in.Body.Email, in.Body.Password)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &sessionOutput{Body: s.sessionJSON(ctx, sess)}, nil
}

type socialInput struct {
	Body struct {
		Provider string `json:"provider" enum:"google,apple"`
		IDToken  string `json:"id_token" doc:"The identity token the provider gave the app"`
		Name     string `json:"name,omitempty" doc:"Only for a new account. Apple tells the app the name once, outside the token"`
	}
}

func (s *Server) social(ctx context.Context, in *socialInput) (*sessionOutput, error) {
	sess, err := s.svc.LoginWithProvider(ctx, sqlc.AuthProvider(in.Body.Provider), in.Body.IDToken, in.Body.Name)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &sessionOutput{Body: s.sessionJSON(ctx, sess)}, nil
}

type refreshInput struct {
	Body struct {
		RefreshToken string `json:"refresh_token"`
	}
}

func (s *Server) refresh(ctx context.Context, in *refreshInput) (*sessionOutput, error) {
	sess, err := s.svc.Refresh(ctx, in.Body.RefreshToken)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &sessionOutput{Body: s.sessionJSON(ctx, sess)}, nil
}

type forgotPasswordInput struct {
	Body struct {
		Email string `json:"email"`
	}
}

func (s *Server) forgotPassword(ctx context.Context, in *forgotPasswordInput) (*struct{}, error) {
	// **O portão vem antes de tocar no banco**, e por dois motivos.
	//
	// Sem mailer de verdade o `mail.LogMailer` aceita a mensagem e escreve o
	// corpo no log — com o código de seis dígitos dentro. Em produção isso é uma
	// escada: quem lê o log redefine a senha de qualquer conta. E como este
	// handler responde 204 exista ou não a conta, a pessoa do outro lado espera
	// para sempre por um e-mail que ninguém mandou.
	//
	// 503 não vaza nada sobre a conta: ele é sobre a configuração do servidor, e
	// sai **antes** de qualquer consulta.
	if !s.emailCodesEnabled {
		return nil, errorf(http.StatusServiceUnavailable, "password_reset_unavailable",
			"password reset by email is unavailable at the moment")
	}
	if err := s.svc.ForgotPassword(ctx, in.Body.Email); err != nil {
		return nil, businessError(s.log, err)
	}
	// 204 sempre — não revela se o e-mail existe.
	return nil, nil
}

type resetPasswordInput struct {
	Body struct {
		Email       string `json:"email"`
		Code        string `json:"code" doc:"6-digit code sent by email"`
		NewPassword string `json:"new_password" doc:"At least 8 characters"`
	}
}

func (s *Server) resetPassword(ctx context.Context, in *resetPasswordInput) (*struct{}, error) {
	if err := s.svc.ResetPassword(ctx, in.Body.Email, in.Body.Code, in.Body.NewPassword); err != nil {
		return nil, businessError(s.log, err)
	}
	return nil, nil
}

type logoutInput struct {
	Body struct {
		RefreshToken string `json:"refresh_token"`
		DeviceToken  string `json:"device_token,omitempty" doc:"The device that stops receiving notifications"`
	}
}

func (s *Server) logout(ctx context.Context, in *logoutInput) (*struct{}, error) {
	if err := s.svc.Logout(ctx, userIn(ctx).ID, in.Body.RefreshToken); err != nil {
		return nil, businessError(s.log, err)
	}
	if in.Body.DeviceToken != "" {
		if err := s.q.DeleteUserDevice(ctx, sqlc.DeleteUserDeviceParams{
			Token: in.Body.DeviceToken, UserID: userIn(ctx).ID,
		}); err != nil {
			return nil, businessError(s.log, err)
		}
	}
	return nil, nil
}

// --- perfil ---

type userOutput struct {
	Body userJSON
}

func (s *Server) me(ctx context.Context, _ *struct{}) (*userOutput, error) {
	return &userOutput{Body: s.userJSON(ctx, userIn(ctx))}, nil
}

type updateMeInput struct {
	Body struct {
		Name     *string `json:"name,omitempty" doc:"3 to 100 characters. Missing, it stays as it is"`
		PhotoKey *string `json:"photo_key,omitempty" doc:"The key returned by the presign, with purpose avatar. Empty removes the photo; missing, it stays as it is"`
	}
}

func (s *Server) updateMe(ctx context.Context, in *updateMeInput) (*userOutput, error) {
	before := userIn(ctx)
	name, photo := before.Name, before.PhotoKey
	if in.Body.Name != nil {
		name = strings.TrimSpace(*in.Body.Name)
		if err := auth.CheckName(name); err != nil {
			return nil, businessError(s.log, err)
		}
	}
	if in.Body.PhotoKey != nil {
		photo = nil
		if *in.Body.PhotoKey != "" {
			key, err := s.media.VerifyKey(*in.Body.PhotoKey, before.ID)
			if err != nil || !media.HasPrefix(key, media.PrefixAvatars) {
				return nil, validationError("the photo could not be used: send it again")
			}
			photo = &key
		}
	}
	user, err := s.q.UpdateProfile(ctx, sqlc.UpdateProfileParams{ID: before.ID, Name: name, PhotoKey: photo})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if before.PhotoKey != nil && (photo == nil || *photo != *before.PhotoKey) {
		s.deletePhoto(ctx, before)
	}
	return &userOutput{Body: s.userJSON(ctx, user)}, nil
}

// deletePhoto apaga o arquivo que o banco já não aponta. Falhar não desfaz o que a pessoa pediu: o
// erro vai para o log, por onde o alarme enxerga.
func (s *Server) deletePhoto(ctx context.Context, u sqlc.User) {
	if u.PhotoKey == nil {
		return
	}
	if err := s.media.Delete(context.WithoutCancel(ctx), *u.PhotoKey); err != nil {
		s.log.Error("could not delete the profile photo", "user_id", u.ID, "err", err)
	}
}

// sendEmailCode manda o código que confirma o e-mail. Como na redefinição de senha, sem mailer
// de verdade o código iria para o log.
func (s *Server) sendEmailCode(ctx context.Context, _ *struct{}) (*struct{}, error) {
	if !s.emailCodesEnabled {
		return nil, errorf(http.StatusServiceUnavailable, "email_unavailable",
			"confirming the email is unavailable at the moment")
	}
	if err := s.svc.SendEmailCode(ctx, userIn(ctx)); err != nil {
		return nil, businessError(s.log, err)
	}
	return nil, nil
}

type confirmEmailInput struct {
	Body struct {
		Code string `json:"code" doc:"6-digit code sent by email"`
	}
}

func (s *Server) confirmEmail(ctx context.Context, in *confirmEmailInput) (*userOutput, error) {
	user, err := s.svc.ConfirmEmail(ctx, userIn(ctx).ID, in.Body.Code)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &userOutput{Body: s.userJSON(ctx, user)}, nil
}

type changePasswordInput struct {
	Body struct {
		CurrentPassword string `json:"current_password,omitempty" doc:"Not needed for an account that has no password yet"`
		NewPassword     string `json:"new_password" doc:"At least 8 characters"`
	}
}

// changePassword derruba todas as sessões, inclusive a de quem pediu: o app
// entra de novo com a senha nova.
func (s *Server) changePassword(ctx context.Context, in *changePasswordInput) (*struct{}, error) {
	if err := s.svc.ChangePassword(ctx, userIn(ctx).ID, in.Body.CurrentPassword, in.Body.NewPassword); err != nil {
		return nil, businessError(s.log, err)
	}
	return nil, nil
}

type deleteMeInput struct {
	Body struct {
		Password string `json:"password,omitempty" doc:"Required when the account has a password"`
	}
}

// deleteMe exclui a conta de quem pediu. As lojas exigem que dê para fazer isso
// **dentro do app**.
func (s *Server) deleteMe(ctx context.Context, in *deleteMeInput) (*struct{}, error) {
	if err := s.svc.DeleteAccount(ctx, userIn(ctx).ID, in.Body.Password); err != nil {
		return nil, businessError(s.log, err)
	}
	s.deletePhoto(ctx, userIn(ctx))
	return nil, nil
}
