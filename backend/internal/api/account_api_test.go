package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSignUpRefusesBadData(t *testing.T) {
	a := newAPI(t)
	a.signUp("ana")
	a.want(http.StatusConflict, "POST", "/v1/auth/register",
		obj{"name": "Other", "email": "ANA@example.com", "password": testPassword}, "")
	a.want(http.StatusUnprocessableEntity, "POST", "/v1/auth/register",
		obj{"name": "Short", "email": "short@example.com", "password": "123"}, "")
}

func TestMeNeedsASession(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	me := decode[struct{ Email string }](t, a.want(http.StatusOK, "GET", "/v1/me", nil, s.AccessToken))
	if me.Email != "ana@example.com" {
		t.Errorf("email = %q", me.Email)
	}
	a.want(http.StatusUnauthorized, "GET", "/v1/me", nil, "")
	a.want(http.StatusUnauthorized, "POST", "/v1/auth/login", obj{"email": "ana@example.com", "password": "wrong"}, "")
}

// Refresh token reapresentado é indício de roubo, e derruba também o que o substituiu.
func TestReusedRefreshTokenEndsEverySession(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	renewed := decode[session](t, a.want(http.StatusOK, "POST", "/v1/auth/refresh", obj{"refresh_token": s.RefreshToken}, ""))
	if renewed.RefreshToken == "" || renewed.RefreshToken == s.RefreshToken {
		t.Fatal("renewing did not replace the refresh token")
	}
	a.want(http.StatusUnauthorized, "POST", "/v1/auth/refresh", obj{"refresh_token": s.RefreshToken}, "")
	a.want(http.StatusUnauthorized, "POST", "/v1/auth/refresh", obj{"refresh_token": renewed.RefreshToken}, "")
}

func TestForgotPasswordDoesNotRevealWhoHasAnAccount(t *testing.T) {
	a := newAPI(t)
	a.signUp("ana")
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/forgot", obj{"email": "ana@example.com"}, "")
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/forgot", obj{"email": "nobody@example.com"}, "")
}

func TestDeletingTheAccountNeedsThePassword(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	a.want(http.StatusForbidden, "DELETE", "/v1/me", obj{"password": "wrong"}, s.AccessToken)
	a.want(http.StatusNoContent, "DELETE", "/v1/me", obj{"password": testPassword}, s.AccessToken)
	a.want(http.StatusUnauthorized, "GET", "/v1/me", nil, s.AccessToken)
}

func TestFeatureFlagsNeedAdmin(t *testing.T) {
	a := newAPI(t)
	publisher, admin := a.signUp("publisher", "publish"), a.signUp("admin", "admin")
	on := obj{"enabled": true}
	a.want(http.StatusForbidden, "PUT", "/v1/features/note_share", on, publisher.AccessToken)
	a.want(http.StatusUnprocessableEntity, "PUT", "/v1/features/does_not_exist", on, admin.AccessToken)
	a.want(http.StatusOK, "PUT", "/v1/features/note_share", on, admin.AccessToken)
	app := decode[struct{ Features map[string]bool }](t, a.want(http.StatusOK, "GET", "/v1/app", nil, ""))
	if !app.Features["note_share"] {
		t.Error("the app does not see the flag without an account")
	}
}

// O app velho ignora o que não conhece: o campo só existe quando há versão recusada.
func TestMinimumVersionIsOnlySentWhenSet(t *testing.T) {
	a := newAPI(t)
	if r := a.want(http.StatusOK, "GET", "/v1/app", nil, ""); strings.Contains(string(r.body), "min_version") {
		t.Errorf("no version is refused, and the app received one: %s", r.body)
	}
}
