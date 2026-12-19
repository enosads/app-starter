package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// A Apple recebe um POST HTTP/2 com um JWT ES256. Não precisa de SDK nenhum.

const (
	production = "production"
	sandbox    = "sandbox"
	// O JWT vale uma hora, e gerar outro a cada envio faz a Apple recusar.
	apnsTokenTTL = 50 * time.Minute
)

var errBadDeviceToken = errors.New("apns: BadDeviceToken")

type APNsConfig struct {
	// KeyP8 é o conteúdo do .p8, e não o caminho: em produção ele vem de um segredo.
	KeyP8, KeyID, TeamID string
	// Topic é o bundle id do app.
	Topic string
}

func (c APNsConfig) Configured() bool {
	return c.KeyP8 != "" && c.KeyID != "" && c.TeamID != "" && c.Topic != ""
}

type apns struct {
	cfg    APNsConfig
	key    *ecdsa.PrivateKey
	client *http.Client
	hosts  map[string]string

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewAPNs(cfg APNsConfig) (Sender, error) {
	block, _ := pem.Decode([]byte(cfg.KeyP8))
	if block == nil {
		return nil, errors.New("APNS_KEY_P8 is not a PEM (use the whole .p8, with the BEGIN and END lines)")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid APNS_KEY_P8: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNS_KEY_P8 is not an ECDSA key")
	}
	return &apns{cfg: cfg, key: key, client: newClient(), hosts: map[string]string{
		production: "https://api.push.apple.com",
		sandbox:    "https://api.sandbox.push.apple.com",
	}}, nil
}

// Send descobre sozinho em que ambiente o token vale. O app instalado pelo Xcode ganha token de
// `sandbox`, e o da loja, de `production`: com uma variável só, um dos dois falharia calado.
func (a *apns) Send(ctx context.Context, to Device, msg Message) (string, error) {
	var body struct {
		APS struct {
			Alert struct {
				Title string `json:"title"`
				Body  string `json:"body,omitempty"`
			} `json:"alert"`
			Sound string `json:"sound"`
		} `json:"aps"`
		Screen string `json:"screen"`
	}
	body.APS.Alert.Title, body.APS.Alert.Body = msg.Title, msg.Body
	body.APS.Sound, body.Screen = "default", msg.Screen
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	envs := []string{production, sandbox}
	if to.APNsEnv == sandbox {
		envs = []string{sandbox, production}
	}
	for _, env := range envs {
		if err = a.post(ctx, env, to.Token, raw); !errors.Is(err, errBadDeviceToken) {
			return env, err
		}
	}
	return "", ErrUnregistered // recusado nos dois: não vale em lugar nenhum
}

func (a *apns) post(ctx context.Context, env, token string, body []byte) error {
	bearer, err := a.providerToken()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.hosts[env]+"/3/device/"+token, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+bearer)
	req.Header.Set("apns-topic", a.cfg.Topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("content-type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusOK {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var problem struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &problem)
	switch problem.Reason {
	case "BadDeviceToken":
		return errBadDeviceToken
	case "Unregistered", "DeviceTokenNotForTopic":
		return ErrUnregistered
	case "ExpiredProviderToken":
		a.mu.Lock()
		a.token = ""
		a.mu.Unlock()
	}
	return providerError("APNs", res.StatusCode, raw)
}

func (a *apns) providerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.expires) {
		return a.token, nil
	}
	now := time.Now()
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": a.cfg.TeamID, "iat": now.Unix()})
	t.Header["kid"] = a.cfg.KeyID
	signed, err := t.SignedString(a.key)
	if err != nil {
		return "", fmt.Errorf("signing the APNs token: %w", err)
	}
	a.token, a.expires = signed, now.Add(apnsTokenTTL)
	return signed, nil
}
