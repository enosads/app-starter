package api_test

import (
	"net/http"
	"testing"
)

type account struct {
	EmailVerified bool `json:"email_verified"`
}

func (a testAPI) verified(token string) bool {
	a.t.Helper()
	return decode[account](a.t, a.want(http.StatusOK, "GET", "/v1/me", nil, token)).EmailVerified
}

func TestEmailIsConfirmedWithTheCode(t *testing.T) {
	a := newAPI(t)
	s, other := a.signUp("ana"), a.signUp("bia")
	if a.verified(s.AccessToken) {
		t.Fatal("a new account was born confirmed")
	}
	a.want(http.StatusUnauthorized, "POST", "/v1/me/email/code", nil, "")
	a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": "000000"}, s.AccessToken)

	a.want(http.StatusNoContent, "POST", "/v1/me/email/code", nil, s.AccessToken)
	first := a.mail.code(t)
	a.want(http.StatusNoContent, "POST", "/v1/me/email/code", nil, s.AccessToken)
	second := a.mail.code(t)
	if first != second { // uma vez em um milhão os dois saem iguais
		a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": first}, s.AccessToken)
	}
	a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": second}, other.AccessToken)
	done := decode[account](t, a.want(http.StatusOK, "POST", "/v1/me/email/confirm", obj{"code": second}, s.AccessToken))
	if !done.EmailVerified || !a.verified(s.AccessToken) || a.verified(other.AccessToken) {
		t.Error("only the account that typed the code should be confirmed")
	}
	a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": second}, s.AccessToken)

	sent := len(a.mail.bodies)
	a.want(http.StatusNoContent, "POST", "/v1/me/email/code", nil, s.AccessToken)
	if len(a.mail.bodies) != sent {
		t.Error("a confirmed account got another code")
	}
}

func TestEmailCodeCannotBeGuessed(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	a.want(http.StatusNoContent, "POST", "/v1/me/email/code", nil, s.AccessToken)
	code := a.mail.code(t)
	for range 5 {
		a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": "wrong"}, s.AccessToken)
	}
	a.want(http.StatusBadRequest, "POST", "/v1/me/email/confirm", obj{"code": code}, s.AccessToken)
}

// Quem pediu está logado e esperando: aqui a falha do envio aparece.
func TestEmailThatDoesNotLeaveIsAnError(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	a.mail.broken = true
	a.want(http.StatusBadGateway, "POST", "/v1/me/email/code", nil, s.AccessToken)
}

// O código de redefinir a senha chegou ao e-mail: prova a mesma coisa.
func TestResettingThePasswordConfirmsTheEmail(t *testing.T) {
	a := newAPI(t)
	a.signUp("ana")
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/forgot", obj{"email": "ana@example.com"}, "")
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/reset",
		obj{"email": "ana@example.com", "code": a.mail.code(t), "new_password": "another-password"}, "")
	if !a.verified(a.signIn("ana", "another-password").AccessToken) {
		t.Error("the reset did not confirm the email")
	}
}
