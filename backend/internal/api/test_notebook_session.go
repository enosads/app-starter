package api

// Quem entra no test notebook: o código que o app cunhou vira um cookie assinado. O
// desenho, e por que a permissão é relida a cada página, está em test_notebook_web.go.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/authz"
)

// notebookKey deriva a chave do cookie do segredo do JWT, com rótulo próprio:
// o mesmo segredo assina outras coisas, e um valor assinado para uma não pode
// valer na outra.
func (s *Server) notebookKey() []byte {
	m := hmac.New(sha256.New, s.sessionSecret)
	m.Write([]byte("test-notebook-session"))
	return m.Sum(nil)
}

// notebookCookieValue é `base64(user_id ‖ expira) . base64(hmac)`.
func (s *Server) notebookCookieValue(userID uuid.UUID, expires time.Time) string {
	payload := make([]byte, 24)
	copy(payload, userID[:])
	binary.BigEndian.PutUint64(payload[16:], uint64(expires.Unix()))
	m := hmac.New(sha256.New, s.notebookKey())
	m.Write(payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(m.Sum(nil))
}

func (s *Server) notebookCookieUser(value string, now time.Time) (uuid.UUID, bool) {
	p, sig, ok := strings.Cut(value, ".")
	if !ok {
		return uuid.Nil, false
	}
	enc := base64.RawURLEncoding
	payload, err1 := enc.DecodeString(p)
	got, err2 := enc.DecodeString(sig)
	if err1 != nil || err2 != nil || len(payload) != 24 {
		return uuid.Nil, false
	}
	m := hmac.New(sha256.New, s.notebookKey())
	m.Write(payload)
	if !hmac.Equal(got, m.Sum(nil)) {
		return uuid.Nil, false
	}
	if now.Unix() >= int64(binary.BigEndian.Uint64(payload[16:])) {
		return uuid.Nil, false
	}
	id, _ := uuid.FromBytes(payload[:16])
	return id, true
}

func (s *Server) setNotebookCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: notebookCookie, Value: value, Path: notebookPath, MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(s.publicBaseURL, "https://"),
		// Lax, e não Strict: quem abre o link do notebook pelo WhatsApp chega
		// por navegação de outro site e precisa levar o cookie. O POST de outro
		// site, que é o que o Lax não manda, ainda passa pelo `sameOrigin`.
		SameSite: http.SameSiteLaxMode,
	})
}

// notebookActor devolve quem está no notebook, já com a permissão conferida.
// `ok` falso quer dizer que a página de "entre pelo app" já foi escrita.
func (s *Server) notebookActor(w http.ResponseWriter, r *http.Request) (context.Context, authz.Actor, bool) {
	c, err := r.Cookie(notebookCookie)
	if err != nil {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	userID, ok := s.notebookCookieUser(c.Value, time.Now())
	if !ok {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	u, err := s.q.GetUserByID(r.Context(), userID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	if err != nil {
		s.notebookFailure(w, err)
		return nil, authz.Actor{}, false
	}
	ctx := context.WithValue(r.Context(), ctxUser, u)
	actor, err := s.authz.ActorFor(ctx, u)
	if err != nil {
		s.notebookFailure(w, err)
		return nil, authz.Actor{}, false
	}
	if !actor.CanTest() {
		s.notebookPage(w, http.StatusForbidden, "notebook-message", notebookMessage{
			Title: "Missing the Tests permission", Message: "This account does not have the Tests permission.",
			Detail: "Ask an app admin to grant it.",
		})
		return nil, authz.Actor{}, false
	}
	return ctx, actor, true
}

func (s *Server) notebookOutside(w http.ResponseWriter) {
	s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
		Title: "Enter from the app", Message: "The test notebook opens from the app.",
		Detail: "In the app, go to Profile → Test notebook. The link it opens is valid for 60 seconds and only once.",
	})
}

// sameOrigin recusa o POST que vem de outro site. O cookie Lax já não iria
// junto num formulário de fora; isto é o segundo cinto.
//
// Pelo `Sec-Fetch-Site`, e não pelo `Origin`: as páginas saem com
// `Referrer-Policy: no-referrer`, e com ela o navegador manda `Origin: null`
// até no formulário da própria página — conferir o `Origin` recusava tudo.
// Navegador antigo sem o cabeçalho passa, e fica só com o cookie Lax.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

func (s *Server) notebookSignIn(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	sum := sha256.Sum256([]byte(code))
	userID, err := s.q.ConsumeTestSignInCode(r.Context(), sum[:])
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.notebookFailure(w, err)
		return
	}
	if code == "" || err != nil {
		s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
			Title: "Expired link", Message: "This link was already used or has expired.",
			Detail: "Open the notebook again from the app: Profile → Test notebook.",
		})
		return
	}
	s.setNotebookCookie(w, s.notebookCookieValue(userID, time.Now().Add(notebookSessionTTL)),
		int(notebookSessionTTL.Seconds()))
	s.redirectSeeOther(w, r, notebookPath)
}

func (s *Server) notebookSignOut(w http.ResponseWriter, r *http.Request) {
	s.setNotebookCookie(w, "", -1)
	s.notebookPage(w, http.StatusOK, "notebook-message", notebookMessage{
		Title: "You left", Message: "You left the test notebook in this browser.",
	})
}

// --- os dados das páginas ---
