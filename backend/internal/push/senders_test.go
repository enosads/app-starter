package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// provider responde no lugar da Apple ou do Google, e guarda o que recebeu.
type provider struct {
	status int
	answer string
	calls  []*http.Request
	bodies []string
}

func (p *provider) serve(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.calls, p.bodies = append(p.calls, r), append(p.bodies, string(body))
		w.WriteHeader(p.status)
		_, _ = io.WriteString(w, p.answer)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func testAPNs(t *testing.T, prod, sand *provider) *apns {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	p8 := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	sender, err := NewAPNs(APNsConfig{KeyP8: p8, KeyID: "KEY", TeamID: "TEAM", Topic: "org.test.app"})
	if err != nil {
		t.Fatal(err)
	}
	a := sender.(*apns)
	a.hosts = map[string]string{production: prod.serve(t), sandbox: sand.serve(t)}
	return a
}

var sample = Message{Title: "Title", Body: "Body", Screen: "notes"}

func TestAPNsFindsTheEnvironmentOfTheDevice(t *testing.T) {
	prod := &provider{status: http.StatusBadRequest, answer: `{"reason":"BadDeviceToken"}`}
	sand := &provider{status: http.StatusOK}
	a := testAPNs(t, prod, sand)

	env, err := a.Send(context.Background(), Device{Token: "abc"}, sample)
	if err != nil || env != sandbox {
		t.Fatalf("env = %q, err = %v", env, err)
	}
	if _, err := a.Send(context.Background(), Device{Token: "abc", APNsEnv: sandbox}, sample); err != nil {
		t.Fatal(err)
	}
	if len(prod.calls) != 1 || len(sand.calls) != 2 {
		t.Errorf("production got %d calls and sandbox %d: the known environment goes first", len(prod.calls), len(sand.calls))
	}

	call := sand.calls[0]
	if call.URL.Path != "/3/device/abc" || call.Header.Get("apns-topic") != "org.test.app" {
		t.Errorf("path %s, topic %s", call.URL.Path, call.Header.Get("apns-topic"))
	}
	if call.Header.Get("authorization") != sand.calls[1].Header.Get("authorization") {
		t.Error("the provider token was generated again: Apple refuses that")
	}
	var body struct {
		APS struct {
			Alert struct{ Title, Body string }
		}
		Screen string
	}
	if err := json.Unmarshal([]byte(sand.bodies[0]), &body); err != nil {
		t.Fatal(err)
	}
	if body.APS.Alert.Title != "Title" || body.Screen != "notes" {
		t.Errorf("body = %s", sand.bodies[0])
	}
}

func TestAPNsTellsAGoneDeviceFromAFailure(t *testing.T) {
	bad := func() *provider { return &provider{status: 400, answer: `{"reason":"BadDeviceToken"}`} }
	for name, c := range map[string]struct {
		prod *provider
		gone bool
	}{
		"refused in both environments": {bad(), true},
		"uninstalled":                  {&provider{status: 410, answer: `{"reason":"Unregistered"}`}, true},
		"Apple is down":                {&provider{status: 503, answer: `{"reason":"ServiceUnavailable"}`}, false},
	} {
		_, err := testAPNs(t, c.prod, bad()).Send(context.Background(), Device{Token: "abc"}, sample)
		if err == nil || errors.Is(err, ErrUnregistered) != c.gone {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFCMTellsAGoneDeviceFromAFailure(t *testing.T) {
	answer := func(code string) string { return `{"error":{"details":[{"errorCode":"` + code + `"}]}}` }
	for name, c := range map[string]struct {
		p        *provider
		ok, gone bool
	}{
		"delivered":   {&provider{status: 200, answer: "{}"}, true, false},
		"uninstalled": {&provider{status: 404, answer: answer("UNREGISTERED")}, false, true},
		// Mensagem malformada é defeito nosso, e não pode apagar aparelho.
		"malformed message": {&provider{status: 400, answer: answer("INVALID_ARGUMENT")}, false, false},
		"wrong project":     {&provider{status: 404, answer: "{}"}, false, false},
	} {
		f := &fcm{endpoint: c.p.serve(t), client: newClient()}
		_, err := f.Send(context.Background(), Device{Token: "abc"}, sample)
		if (err == nil) != c.ok || errors.Is(err, ErrUnregistered) != c.gone {
			t.Errorf("%s: %v", name, err)
		}
		if !strings.Contains(c.p.bodies[0], `"data":{"screen":"notes"}`) {
			t.Errorf("%s: body = %s", name, c.p.bodies[0])
		}
	}
}

func TestLongTextIsShortened(t *testing.T) {
	if got := []rune(shorten(strings.Repeat("€", 500))); len(got) != maxBody || got[maxBody-1] != '…' {
		t.Errorf("%d characters, ending in %q", len(got), got[len(got)-1])
	}
}
