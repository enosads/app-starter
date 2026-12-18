package media

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Testes de integração contra um bucket R2 de verdade. São o "teste de ponta a
// ponta subindo um arquivo real antes de encostar na UI" que o roteiro pede —
// o presign é a parte mais arriscada, e assinatura errada não falha na
// compilação, falha como 403 opaco.
//
// Pulam sozinhos sem credencial, para o CI seguir verde — e é justamente por
// isso que existe um atalho: um teste que pula em silêncio é um teste que
// ninguém roda. Preencha backend/.env (modelo em backend/.env.example) e:
//
//	make r2-test
//
// Ele avisa qual variável falta em vez de pular calado.

func r2OrSkip(t *testing.T) *R2Storage {
	t.Helper()
	bucket := os.Getenv("R2_BUCKET")
	if bucket == "" {
		t.Skip("R2 não configurado (defina R2_BUCKET e as credenciais para rodar)")
	}
	storage, err := NewR2(
		os.Getenv("R2_ACCOUNT_ID"),
		os.Getenv("R2_ACCESS_KEY_ID"),
		os.Getenv("R2_SECRET_ACCESS_KEY"),
		bucket,
		os.Getenv("R2_PUBLIC_BASE_URL"),
		[]byte("segredo-de-teste"),
	)
	if err != nil {
		t.Fatalf("montando o driver do R2: %v", err)
	}
	return storage
}

// endToEnd faz o percurso inteiro de um arquivo: presign, PUT com a
// assinatura, GET na URL pública e comparação byte a byte. Devolve o Upload
// para quem chamou conferir o que é específico do tipo.
func endToEnd(t *testing.T, storage *R2Storage, contentType string, content []byte) Upload {
	t.Helper()
	ctx := context.Background()
	owner := uuid.New()

	up, err := storage.Presign(ctx, Request{
		Prefix:      PrefixTests,
		ContentType: contentType,
		Size:        int64(len(content)),
		UserID:      owner,
	})
	if err != nil {
		t.Fatalf("presign falhou: %v", err)
	}
	t.Logf("chave assinada: %s", up.Key)
	t.Logf("upload_url:     %s", up.UploadURL)
	t.Logf("public_url:     %s", up.PublicURL)

	// O PUT precisa mandar exatamente o Content-Type e o Content-Length que
	// entraram na assinatura. É este acordo que faz o limite de tamanho valer,
	// e é o primeiro lugar onde um cliente escrito errado vai dar 403.
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, up.UploadURL,
		bytes.NewReader(content))
	if err != nil {
		t.Fatalf("montando o PUT: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = int64(len(content))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("subindo para o R2: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload respondeu %d: %s", resp.StatusCode, body)
	}

	// A CDN pode levar um instante para enxergar o objeto novo.
	var downloaded []byte
	for attempt := range 5 {
		time.Sleep(time.Duration(attempt) * time.Second)
		get, err := http.Get(up.PublicURL)
		if err != nil {
			continue
		}
		downloaded, _ = io.ReadAll(get.Body)
		_ = get.Body.Close()
		if get.StatusCode == http.StatusOK {
			break
		}
		downloaded = nil
	}
	if !bytes.Equal(downloaded, content) {
		t.Fatalf("os bytes baixados de %s diferem dos enviados (%d vs %d bytes)",
			up.PublicURL, len(downloaded), len(content))
	}

	// E a chave devolvida tem que continuar valendo só para quem a pediu.
	if _, err := storage.VerifyKey(up.Key, uuid.New()); err == nil {
		t.Error("a chave do R2 deveria ser recusada para outra conta")
	}
	if _, err := storage.VerifyKey(up.Key, owner); err != nil {
		t.Errorf("a chave do R2 deveria valer para quem a pediu: %v", err)
	}
	return up
}

func TestR2EndToEnd(t *testing.T) {
	storage := r2OrSkip(t)
	endToEnd(t, storage, "image/jpeg", bytes.Repeat([]byte("abc"), 400)) // ~1 KB
}

// O passo de risco: o vídeo atravessa o mesmo pipeline da foto,
// mas em outra ordem de grandeza. O que este teste pega e o da foto não pegaria:
//
//   - a extensão .mp4 sai da chave (KindFor deriva o kind dela, então uma chave
//     com extensão errada faria o app desenhar vídeo como foto);
//   - um corpo de vários MB atravessa em mais de um pedaço, com o
//     Content-Length assinado batendo do começo ao fim;
//   - a janela do PUT é a longa, e não os 15 minutos da foto — as duas filas de
//     upload dos apps são agendadas pelo sistema e podem demorar a começar.
//
// O R2 não abre o arquivo, então nada aqui valida codec: o que se prova é o
// acordo de assinatura, que é onde o pipeline de fato quebra.
func TestR2VideoEndToEnd(t *testing.T) {
	storage := r2OrSkip(t)

	const size = 5 << 20 // 5 MB: grande o bastante para não caber num pedaço só
	content := make([]byte, 0, size)
	// Cabeçalho ftyp de um MP4, só para o objeto no bucket ser reconhecível ao
	// olho de quem for inspecionar; o resto é enchimento determinístico.
	content = append(content, []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")...)
	for len(content) < size {
		content = append(content, byte(len(content)%251))
	}

	up := endToEnd(t, storage, "video/mp4", content)

	if !strings.HasSuffix(up.PublicURL, ".mp4") {
		t.Errorf("a chave do vídeo deveria terminar em .mp4: %s", up.PublicURL)
	}
	if remaining := time.Until(up.ExpiresAt); remaining <= uploadTTL {
		t.Errorf("a janela do PUT de vídeo deveria ser a longa (%v), veio %v",
			videoUploadTTL, remaining.Round(time.Minute))
	}
}
