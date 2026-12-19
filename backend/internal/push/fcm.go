package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// O Firebase recebe um POST com um token OAuth da conta de serviço. O SDK oficial traria a
// biblioteca inteira por causa disso.

type fcm struct {
	endpoint string
	client   *http.Client
}

// NewFCM recebe o JSON da conta de serviço, inteiro, como sai do console do Firebase.
func NewFCM(ctx context.Context, serviceAccountJSON string) (Sender, error) {
	// Com o tipo declarado: a forma genérica aceita credencial que manda buscar o token numa
	// URL escrita dentro do próprio JSON.
	creds, err := google.CredentialsFromJSONWithType(ctx, []byte(serviceAccountJSON),
		google.ServiceAccount, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil {
		return nil, fmt.Errorf("invalid FCM_SERVICE_ACCOUNT_JSON: %w", err)
	}
	if creds.ProjectID == "" {
		return nil, errors.New("FCM_SERVICE_ACCOUNT_JSON has no project_id")
	}
	client := newClient()
	client.Transport = &oauth2.Transport{Source: creds.TokenSource}
	return &fcm{
		endpoint: "https://fcm.googleapis.com/v1/projects/" + creds.ProjectID + "/messages:send",
		client:   client,
	}, nil
}

func (f *fcm) Send(ctx context.Context, to Device, msg Message) (string, error) {
	raw, err := json.Marshal(map[string]any{"message": map[string]any{
		"token":        to.Token,
		"notification": map[string]string{"title": msg.Title, "body": msg.Body},
		// Só texto: outro tipo em `data` é recusado.
		"data": map[string]string{"screen": msg.Screen},
	}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	res, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusOK {
		return "", nil
	}
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var problem struct {
		Error struct {
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(answer, &problem)
	for _, d := range problem.Error.Details {
		// INVALID_ARGUMENT fica de fora: é também o que o FCM diz de uma mensagem malformada, e
		// um defeito nosso apagaria todos os aparelhos.
		if d.ErrorCode == "UNREGISTERED" {
			return "", ErrUnregistered
		}
	}
	return "", providerError("FCM", res.StatusCode, answer)
}
