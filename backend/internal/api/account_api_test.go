package api_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/enosads/app-starter/backend/internal/media"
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

func (a testAPI) renew(want int, refreshToken string) session {
	a.t.Helper()
	r := a.want(want, "POST", "/v1/auth/refresh", obj{"refresh_token": refreshToken}, "")
	if want != http.StatusOK {
		return session{}
	}
	return decode[session](a.t, r)
}

func (a testAPI) signIn(name, password string) session {
	a.t.Helper()
	return decode[session](a.t, a.want(http.StatusOK, "POST", "/v1/auth/login",
		obj{"email": name + "@example.com", "password": password}, ""))
}

// Token trocado que reaparece **depois** de o substituto ser usado é indício de roubo.
func TestReusedRefreshTokenEndsEverySession(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	second := a.renew(http.StatusOK, s.RefreshToken)
	if second.RefreshToken == "" || second.RefreshToken == s.RefreshToken {
		t.Fatal("renewing did not replace the refresh token")
	}
	third := a.renew(http.StatusOK, second.RefreshToken)
	a.renew(http.StatusUnauthorized, s.RefreshToken)
	a.renew(http.StatusUnauthorized, third.RefreshToken)
}

// A resposta se perdeu: o app só tem o token antigo, e tentar de novo não pode deslogar ninguém.
func TestLostRefreshAnswerKeepsTheSession(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	other := a.signIn("ana", testPassword)
	lost := a.renew(http.StatusOK, s.RefreshToken)
	a.renew(http.StatusOK, s.RefreshToken)
	a.renew(http.StatusOK, s.RefreshToken)
	a.renew(http.StatusOK, other.RefreshToken)
	// O que se perdeu não volta a valer: se aparecer, alguém o copiou.
	a.renew(http.StatusUnauthorized, lost.RefreshToken)
	a.renew(http.StatusUnauthorized, s.RefreshToken)
}

func TestSimultaneousRefreshesLeaveOneToken(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() { a.call("POST", "/v1/auth/refresh", obj{"refresh_token": s.RefreshToken}, "") })
	}
	all.Wait()
	var live int
	if err := a.pool.QueryRow(context.Background(),
		"select count(*) from refresh_tokens where revoked_at is null").Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Errorf("%d live tokens, want 1", live)
	}
}

// O aparelho que ficou com a sessão antiga não pode derrubar quem entrou com a senha nova.
func TestOldDeviceDoesNotEndTheNewSession(t *testing.T) {
	a := newAPI(t)
	old := a.signUp("ana")
	a.want(http.StatusNoContent, "PUT", "/v1/me/password",
		obj{"current_password": testPassword, "new_password": "another-password"}, old.AccessToken)
	fresh := a.signIn("ana", "another-password")
	a.renew(http.StatusUnauthorized, old.RefreshToken)
	a.renew(http.StatusOK, fresh.RefreshToken)
}

// Uma gravação que falha desfaz as anteriores: a senha não muda com as sessões antigas de pé.
func TestPasswordChangeIsAllOrNothing(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	if _, err := a.pool.Exec(context.Background(),
		"alter table refresh_tokens add constraint no_revoking check (revoked_at is null)"); err != nil {
		t.Fatal(err)
	}
	a.want(http.StatusInternalServerError, "PUT", "/v1/me/password",
		obj{"current_password": testPassword, "new_password": "another-password"}, s.AccessToken)
	a.want(http.StatusInternalServerError, "DELETE", "/v1/me", obj{"password": testPassword}, s.AccessToken)
	a.signIn("ana", testPassword)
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

// Todo erro passa pela tradução: o da regra, o do Huma e o do middleware.
func TestErrorsAreTranslated(t *testing.T) {
	a := newAPI(t)
	for want, call := range map[string]func(lang string) reply{
		"FROM THE RULE": func(lang string) reply {
			return a.callIn(lang, "POST", "/v1/auth/login", obj{"email": "x@example.com", "password": "nope"}, "")
		},
		"FROM HUMA":           func(lang string) reply { return a.callIn(lang, "POST", "/v1/auth/login", obj{"extra": 1}, "") },
		"FROM THE MIDDLEWARE": func(lang string) reply { return a.callIn(lang, "GET", "/v1/me", nil, "broken") },
	} {
		if r := call("pt-BR"); !strings.Contains(string(r.body), want) {
			t.Errorf("%s was not translated: %s", want, r.body)
		}
		if r := call("en"); strings.Contains(string(r.body), want) {
			t.Errorf("%s was translated for someone who reads English", want)
		}
	}
}

func (a testAPI) uploadKey(purpose, token string) string {
	a.t.Helper()
	r := a.want(http.StatusOK, "POST", "/v1/media/presign",
		obj{"purpose": purpose, "files": []obj{{"content_type": "image/jpeg", "size": 1000}}}, token)
	return decode[struct {
		Uploads []struct {
			Key string `json:"key"`
		} `json:"uploads"`
	}](a.t, r).Uploads[0].Key
}

func TestEditProfile(t *testing.T) {
	a := newAPI(t)
	me, other := a.signUp("ana", "tests"), a.signUp("bia")
	type profile struct {
		Name     string `json:"name"`
		PhotoURL string `json:"photo_url"`
	}
	patch := func(body obj) profile {
		return decode[profile](t, a.want(http.StatusOK, "PATCH", "/v1/me", body, me.AccessToken))
	}

	if p := patch(obj{"name": "  New Name  "}); p.Name != "New Name" || p.PhotoURL != "" {
		t.Errorf("after the name: %+v", p)
	}
	key := a.uploadKey("avatar", me.AccessToken)
	first := patch(obj{"photo_key": key})
	if first.Name != "New Name" || !strings.Contains(first.PhotoURL, "/avatars/") {
		t.Errorf("after the photo: %+v", first)
	}
	// O que não foi mandado fica.
	if p := patch(obj{"name": "Other Name"}); p.PhotoURL != first.PhotoURL {
		t.Errorf("the photo was lost with the name: %+v", p)
	}
	if p := patch(obj{"photo_key": ""}); p.PhotoURL != "" {
		t.Errorf("the photo was not removed: %+v", p)
	}

	a.want(http.StatusUnprocessableEntity, "PATCH", "/v1/me", obj{"name": "ab"}, me.AccessToken)
	a.want(http.StatusUnauthorized, "PATCH", "/v1/me", obj{"name": "No One"}, "")
	// A chave é de quem subiu, e da finalidade para que subiu.
	a.want(http.StatusUnprocessableEntity, "PATCH", "/v1/me", obj{"photo_key": key}, other.AccessToken)
	a.want(http.StatusUnprocessableEntity, "PATCH", "/v1/me",
		obj{"photo_key": a.uploadKey("tests", me.AccessToken)}, me.AccessToken)
	a.want(http.StatusForbidden, "POST", "/v1/media/presign",
		obj{"purpose": "tests", "files": []obj{{"content_type": "image/jpeg", "size": 1000}}}, other.AccessToken)
}

// Trocar a foto, tirá-la ou excluir a conta apaga o arquivo: a política de privacidade promete.
func TestTheOldPhotoIsErased(t *testing.T) {
	a := newAPI(t)
	s := a.signUp("ana")
	storage := media.NewDev("http://media.test", nil)
	setPhoto := func() string {
		r := a.want(http.StatusOK, "PATCH", "/v1/me", obj{"photo_key": a.uploadKey("avatar", s.AccessToken)}, s.AccessToken)
		url := decode[struct {
			PhotoURL string `json:"photo_url"`
		}](t, r).PhotoURL
		key, ok := storage.KeyFromURL(url)
		if !ok {
			t.Fatalf("photo_url = %q", url)
		}
		if err := storage.Save(key, "image/jpeg", strings.NewReader("jpeg"), 100); err != nil {
			t.Fatal(err)
		}
		return key
	}
	gone := func(when, key string) {
		t.Helper()
		if f, _, err := storage.Open(key); err == nil {
			_ = f.Close()
			t.Errorf("the photo is still there after %s", when)
		}
	}
	first := setPhoto()
	second := setPhoto()
	gone("replacing it", first)
	a.want(http.StatusOK, "PATCH", "/v1/me", obj{"photo_key": ""}, s.AccessToken)
	gone("removing it", second)
	third := setPhoto()
	a.want(http.StatusNoContent, "DELETE", "/v1/me", obj{"password": testPassword}, s.AccessToken)
	gone("deleting the account", third)
}
