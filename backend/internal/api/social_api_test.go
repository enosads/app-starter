package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"
)

type socialUser struct {
	AccessToken string `json:"access_token"`
	User        struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		HasPassword   bool   `json:"has_password"`
	} `json:"user"`
}

func identityToken(t *testing.T, claims obj) string {
	t.Helper()
	raw, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return "dev:" + base64.RawURLEncoding.EncodeToString(raw)
}

func (a testAPI) socialSignIn(provider string, claims obj) socialUser {
	a.t.Helper()
	return decode[socialUser](a.t, a.want(http.StatusOK, "POST", "/v1/auth/social",
		obj{"provider": provider, "id_token": identityToken(a.t, claims)}, ""))
}

func TestSocialSignInCreatesTheAccountOnce(t *testing.T) {
	a := newAPI(t)
	first := a.socialSignIn("google", obj{"sub": "g1", "email": "Ana@Example.com", "name": "Ana Smith"})
	if u := first.User; u.Name != "Ana Smith" || u.Email != "ana@example.com" || !u.EmailVerified || u.HasPassword {
		t.Errorf("new account = %+v", u)
	}
	// A identidade é o `sub`: o e-mail pode mudar no provedor, e a Apple deixa de mandá-lo.
	if again := a.socialSignIn("google", obj{"sub": "g1"}); again.User.ID != first.User.ID {
		t.Error("the second time created another account")
	}
	if apple := a.socialSignIn("apple", obj{"sub": "a1", "email": "ana@example.com"}); apple.User.ID != first.User.ID {
		t.Error("the same confirmed email became two accounts")
	}
	// Sem senha, a sessão basta para excluir. Depois, a mesma identidade cria outra conta.
	a.want(http.StatusNoContent, "DELETE", "/v1/me", obj{}, first.AccessToken)
	if back := a.socialSignIn("google", obj{"sub": "g1", "email": "ana@example.com"}); back.User.ID == first.User.ID {
		t.Error("the deleted account came back")
	}
}

// Quem se cadastrou com o e-mail de outra pessoa perde a conta para a dona dele.
func TestTheOwnerOfTheEmailTakesTheAccountBack(t *testing.T) {
	a := newAPI(t)
	intruder := a.signUp("ana")
	owner := a.socialSignIn("google", obj{"sub": "g1", "email": "ana@example.com"})
	if owner.User.ID != intruder.User.ID || owner.User.HasPassword {
		t.Errorf("owner = %+v", owner.User)
	}
	login := obj{"email": "ana@example.com", "password": testPassword}
	a.want(http.StatusUnauthorized, "POST", "/v1/auth/login", login, "")
	a.want(http.StatusUnauthorized, "POST", "/v1/auth/refresh", obj{"refresh_token": intruder.RefreshToken}, "")
}

// Quem já tinha provado o e-mail fica com as duas portas.
func TestAConfirmedAccountKeepsThePassword(t *testing.T) {
	a := newAPI(t)
	ana := a.signUp("ana")
	a.want(http.StatusNoContent, "POST", "/v1/me/email/code", nil, ana.AccessToken)
	a.want(http.StatusOK, "POST", "/v1/me/email/confirm", obj{"code": a.mail.code(t)}, ana.AccessToken)
	if got := a.socialSignIn("apple", obj{"sub": "a1", "email": "ana@example.com"}); !got.User.HasPassword {
		t.Error("the password was dropped")
	}
	a.want(http.StatusOK, "POST", "/v1/auth/login", obj{"email": "ana@example.com", "password": testPassword}, "")
}

func TestSocialSignInRefusals(t *testing.T) {
	a := newAPI(t)
	for name, c := range map[string]struct {
		provider, token string
		status          int
	}{
		"a provider nobody set up": {"google", "not-a-dev-token", http.StatusServiceUnavailable},
		"an unknown provider":      {"other", identityToken(t, obj{"sub": "x"}), http.StatusUnprocessableEntity},
		"a token with no owner":    {"google", identityToken(t, obj{"email": "x@example.com"}), http.StatusUnauthorized},
		"no confirmed email":       {"google", identityToken(t, obj{"sub": "g9"}), http.StatusUnprocessableEntity},
	} {
		if r := a.call("POST", "/v1/auth/social", obj{"provider": c.provider, "id_token": c.token}, ""); r.status != c.status {
			t.Errorf("%s = %d, want %d\n%s", name, r.status, c.status, r.body)
		}
	}
}

// A Apple só diz o nome uma vez, e fora do token: é o app quem o manda.
func TestTheNameTheAppReceivedFromApple(t *testing.T) {
	a := newAPI(t)
	for sub, c := range map[string]struct{ sent, want string }{
		"a1": {"Maria Silva", "Maria Silva"}, "a2": {"", "a2"},
	} {
		got := decode[socialUser](t, a.want(http.StatusOK, "POST", "/v1/auth/social", obj{
			"provider": "apple", "name": c.sent, "id_token": identityToken(t, obj{"sub": sub, "email": sub + "@example.com"}),
		}, ""))
		if got.User.Name != c.want {
			t.Errorf("sent %q: the account is called %q, want %q", c.sent, got.User.Name, c.want)
		}
	}
}
