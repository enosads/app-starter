package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/enosads/app-starter/backend/internal/push"
)

// phones recebe no lugar da Apple e do Google. `answers` diz como responder a cada token.
type phones struct {
	mu      sync.Mutex
	got     []string
	last    push.Message
	answers map[string]error
}

func (p *phones) Send(_ context.Context, to push.Device, msg push.Message) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got, p.last = append(p.got, to.Token), msg
	return "", p.answers[to.Token]
}

func (p *phones) take() []string {
	got := p.got
	p.got = nil
	slices.Sort(got)
	return got
}

func (a testAPI) register(s session, token, platform string) {
	a.t.Helper()
	a.want(http.StatusNoContent, "PUT", "/v1/me/device", obj{"token": token, "platform": platform}, s.AccessToken)
}

// publish publica um aviso e entrega o que ele enfileirou.
func (a testAPI) publish(s session, title string) []string {
	a.t.Helper()
	a.want(http.StatusCreated, "POST", "/v1/notes", obj{"title": title, "body": "Text"}, s.AccessToken)
	a.deliver()
	return a.phones.take()
}

func (a testAPI) deliver() {
	a.t.Helper()
	if err := a.push.Run(context.Background()); err != nil {
		a.t.Fatal(err)
	}
}

func (a testAPI) count(query string) int {
	a.t.Helper()
	var n int
	if err := a.pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func TestPublishingNotifiesEveryoneButTheAuthor(t *testing.T) {
	a := newAPI(t)
	author, ana, bia := a.signUp("author", "publish"), a.signUp("ana"), a.signUp("bia")
	a.register(author, "author-phone", "ios")
	a.register(ana, "ana-phone", "ios")
	a.register(ana, "ana-phone", "ios") // a cada abertura o app repete
	a.register(ana, "ana-tablet", "android")
	a.register(bia, "bia-phone", "android")

	if got := a.publish(author, "Hello"); !slices.Equal(got, []string{"ana-phone", "ana-tablet", "bia-phone"}) {
		t.Errorf("notified %v", got)
	}
	if a.phones.last != (push.Message{Title: "Hello", Body: "Text", Screen: "notes"}) {
		t.Errorf("message = %+v", a.phones.last)
	}
	a.deliver()
	if got := a.phones.take(); len(got) != 0 {
		t.Errorf("delivered twice to %v", got)
	}

	// O mesmo aparelho, agora com outra conta: só a última recebe.
	a.register(bia, "ana-phone", "ios")
	a.want(http.StatusNoContent, "DELETE", "/v1/me", obj{"password": testPassword}, bia.AccessToken)
	if got := a.publish(author, "Again"); !slices.Equal(got, []string{"ana-tablet"}) {
		t.Errorf("after bia left, notified %v", got)
	}
}

// Sair, trocar a senha e redefini-la calam os aparelhos que perderam a sessão.
func TestSignedOutDevicesStopReceiving(t *testing.T) {
	a := newAPI(t)
	author, ana, bia := a.signUp("author", "publish"), a.signUp("ana"), a.signUp("bia")
	a.register(ana, "ana-phone", "ios")
	a.register(ana, "ana-tablet", "android")
	a.register(bia, "bia-phone", "ios")
	// Uma conta não cala o aparelho de outra.
	a.want(http.StatusNoContent, "POST", "/v1/auth/logout",
		obj{"refresh_token": bia.RefreshToken, "device_token": "ana-phone"}, bia.AccessToken)
	a.want(http.StatusNoContent, "POST", "/v1/auth/logout",
		obj{"refresh_token": ana.RefreshToken, "device_token": "ana-tablet"}, ana.AccessToken)
	if got := a.publish(author, "One"); !slices.Equal(got, []string{"ana-phone", "bia-phone"}) {
		t.Errorf("after signing out, notified %v", got)
	}
	a.want(http.StatusNoContent, "PUT", "/v1/me/password",
		obj{"current_password": testPassword, "new_password": "another-password"}, ana.AccessToken)
	if got := a.publish(author, "Two"); !slices.Equal(got, []string{"bia-phone"}) {
		t.Errorf("after the password change, notified %v", got)
	}
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/forgot", obj{"email": "bia@example.com"}, "")
	a.want(http.StatusNoContent, "POST", "/v1/auth/password/reset",
		obj{"email": "bia@example.com", "code": a.mail.code(t), "new_password": "another-password"}, "")
	if got := a.publish(author, "Three"); len(got) != 0 {
		t.Errorf("after the reset, notified %v", got)
	}
}

func TestFailedNotificationIsTriedAgainAndThenDropped(t *testing.T) {
	a := newAPI(t)
	author, ana := a.signUp("author", "publish"), a.signUp("ana")
	a.register(ana, "gone", "ios")
	a.register(ana, "flaky", "android")
	a.phones.answers = map[string]error{"gone": push.ErrUnregistered, "flaky": errors.New("provider is down")}

	a.publish(author, "Hello")
	if n := a.count("select count(*) from devices where token = 'gone'"); n != 0 {
		t.Error("the uninstalled device is still registered")
	}
	a.deliver()
	if got := a.phones.take(); len(got) != 0 {
		t.Errorf("tried %v again before the wait", got)
	}
	tries := 1
	for range 10 {
		if _, err := a.pool.Exec(context.Background(), "update push_queue set next_attempt_at = now()"); err != nil {
			t.Fatal(err)
		}
		a.deliver()
		tries += len(a.phones.take())
	}
	if tries != 6 {
		t.Errorf("%d tries, want 6", tries)
	}
	if n := a.count("select count(*) from push_queue"); n != 0 {
		t.Errorf("%d rows left in the queue", n)
	}
	if n := a.count("select count(*) from devices"); n != 1 {
		t.Error("a provider failure removed the device")
	}
}

// É por aqui que o app sabe se oferece a notificação.
func TestAppSaysWhichPlatformsHavePush(t *testing.T) {
	a := newAPI(t)
	app := decode[struct {
		PushPlatforms []string `json:"push_platforms"`
	}](t, a.want(http.StatusOK, "GET", "/v1/app", nil, ""))
	if !slices.Equal(app.PushPlatforms, []string{"android", "ios"}) {
		t.Errorf("push_platforms = %v", app.PushPlatforms)
	}
}
