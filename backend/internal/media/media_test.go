package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var secret = []byte("segredo-de-teste")

func TestSignAndVerifyKey(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	now := time.Now()

	signed := s.Sign("tests/2026/07/abc.jpg", owner, now.Add(KeyTTL))
	key, err := s.Verify(signed, owner, now)
	if err != nil {
		t.Fatalf("chave recém-assinada deveria conferir: %v", err)
	}
	if key != "tests/2026/07/abc.jpg" {
		t.Errorf("chave devolvida = %q, esperado tests/2026/07/abc.jpg", key)
	}

	// A chave assinada não pode ser o caminho cru: se fosse, o cliente
	// conseguiria montar uma na mão.
	if strings.Contains(signed, "tests/2026/07/abc.jpg") {
		t.Error("a chave assinada não deveria expor o caminho em texto claro")
	}
}

// O caso que justifica a assinatura existir: a chave da Alice na mão da
// Mallory. Sem isto, ela publicaria a foto da Alice como se fosse dela.
func TestKeyFromAnotherAccountIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	alice, mallory := uuid.New(), uuid.New()

	aliceKey := s.Sign("tests/2026/07/abc.jpg", alice, time.Now().Add(KeyTTL))

	if _, err := s.Verify(aliceKey, mallory, time.Now()); !errors.Is(err, ErrKeyForeign) {
		t.Errorf("chave de outra conta deveria dar ErrKeyForeign, deu %v", err)
	}
	// E continua valendo para a dona.
	if _, err := s.Verify(aliceKey, alice, time.Now()); err != nil {
		t.Errorf("a dona da chave deveria conseguir usá-la: %v", err)
	}
}

func TestTamperedKeyIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	signed := s.Sign("tests/2026/07/abc.jpg", owner, time.Now().Add(KeyTTL))
	parts := strings.Split(signed, ".")

	cases := map[string]string{
		"assinatura trocada": parts[0] + "." + parts[1] + "." + encodeSegment("nao-e-um-mac"),
		"caminho trocado":    encodeSegment("tests/2026/07/outra.jpg") + "." + parts[1] + "." + parts[2],
		"validade esticada":  parts[0] + "." + encodeSegment("99999999999") + "." + parts[2],
		"partes de menos":    parts[0] + "." + parts[1],
		"partes demais":      signed + ".extra",
		"base64 inválido":    "!!!.###.$$$",
		"string vazia":       "",
		"segredo de outro app": Signer{Secret: []byte("outro-segredo")}.
			Sign("tests/2026/07/abc.jpg", owner, time.Now().Add(KeyTTL)),
	}
	for name, forged := range cases {
		if _, err := s.Verify(forged, owner, time.Now()); err == nil {
			t.Errorf("%s: deveria ser recusada, mas passou", name)
		}
	}
}

func TestExpiredKeyIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	issuedAt := time.Now().Add(-2 * KeyTTL)

	signed := s.Sign("tests/2026/07/abc.jpg", owner, issuedAt.Add(KeyTTL))
	if _, err := s.Verify(signed, owner, time.Now()); !errors.Is(err, ErrKeyExpired) {
		t.Errorf("chave vencida deveria dar ErrKeyExpired, deu %v", err)
	}
	// Dentro da validade, passa.
	if _, err := s.Verify(signed, owner, issuedAt); err != nil {
		t.Errorf("dentro da validade deveria passar: %v", err)
	}
}

func TestNewKey(t *testing.T) {
	at := time.Date(2026, time.July, 21, 15, 0, 0, 0, time.UTC)
	format := regexp.MustCompile(
		`^tests/2026/07/[0-9a-f-]{36}\.(jpg|png|webp|mp4)$`,
	)

	for contentType, ext := range extensions {
		key, err := newKey(PrefixTests, contentType, at)
		if err != nil {
			t.Fatalf("%s: %v", contentType, err)
		}
		if !format.MatchString(key) {
			t.Errorf("%s gerou chave fora do formato: %q", contentType, key)
		}
		if !strings.HasSuffix(key, "."+ext) {
			t.Errorf("%s deveria gerar extensão .%s, gerou %q", contentType, ext, key)
		}
	}

	// Duas chamadas nunca colidem: a chave precisa ser não adivinhável.
	a, _ := newKey(PrefixTests, "image/jpeg", at)
	b, _ := newKey(PrefixTests, "image/jpeg", at)
	if a == b {
		t.Error("duas chaves seguidas não deveriam ser iguais")
	}

	// Formato fora da lista continua recusado — o mapa é a lista fechada.
	if _, err := newKey(PrefixTests, "video/quicktime", at); err == nil {
		t.Error("video/quicktime não deveria ser aceito (só MP4)")
	}
}

func TestHasPrefix(t *testing.T) {
	// Impede mandar a chave de um avatar como foto de post, e vice-versa.
	if !HasPrefix("tests/2026/07/abc.jpg", PrefixTests) {
		t.Error("chave de post deveria casar com o prefixo de posts")
	}
	if HasPrefix("avatars/2026/07/abc.jpg", PrefixTests) {
		t.Error("chave de avatar NÃO deveria casar com o prefixo de posts")
	}
	// Prefixo tem que casar no separador, não por substring.
	if HasPrefix("postsfalsos/abc.jpg", PrefixTests) {
		t.Error("prefixo deveria casar só até a barra")
	}
}

func TestDevStoragePresignFillsEverything(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	owner := uuid.New()

	up, err := d.Presign(context.Background(), Request{
		Prefix:      PrefixTests,
		ContentType: "image/jpeg",
		Size:        1024,
		UserID:      owner,
	})
	if err != nil {
		t.Fatalf("presign falhou: %v", err)
	}
	if up.Key == "" || up.UploadURL == "" || up.PublicURL == "" || up.ExpiresAt.IsZero() {
		t.Fatalf("presign deveria preencher os quatro campos, devolveu %+v", up)
	}
	if !strings.HasPrefix(up.UploadURL, "http://localhost:8080/v1/dev/media/tests/") {
		t.Errorf("upload_url fora do esperado: %q", up.UploadURL)
	}
	// A chave devolvida tem que ser utilizável por quem pediu.
	key, err := d.VerifyKey(up.Key, owner)
	if err != nil {
		t.Fatalf("a chave do presign deveria conferir: %v", err)
	}
	if !strings.HasSuffix(up.PublicURL, key) {
		t.Errorf("public_url %q deveria terminar na chave %q", up.PublicURL, key)
	}
}

// O contrato que faz o smoke valer alguma coisa: o que sobe, desce igual.
func TestDevStorageRoundTripsBytes(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	d.Dir = t.TempDir()
	content := []byte("nao e uma foto de verdade, mas sao bytes")

	if err := d.Save("tests/2026/07/abc.jpg", "image/jpeg",
		bytes.NewReader(content), MaxImageBytes); err != nil {
		t.Fatalf("save falhou: %v", err)
	}

	f, contentType, err := d.Open("tests/2026/07/abc.jpg")
	if err != nil {
		t.Fatalf("open falhou: %v", err)
	}
	defer func() { _ = f.Close() }()
	read, _ := io.ReadAll(f)
	if !bytes.Equal(read, content) {
		t.Errorf("bytes lidos diferem dos gravados: %q", read)
	}
	if contentType != "image/jpeg" {
		t.Errorf("content type = %q, esperado image/jpeg", contentType)
	}

	if _, _, err := d.Open("tests/2026/07/nao-existe.jpg"); !errors.Is(err, ErrNotFound) {
		t.Errorf("arquivo ausente deveria dar ErrNotFound, deu %v", err)
	}
}

func TestDevStorageRejectsOversizedFile(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	d.Dir = t.TempDir()

	err := d.Save("tests/2026/07/abc.jpg", "image/jpeg",
		bytes.NewReader(bytes.Repeat([]byte("x"), 100)), 10)
	if err == nil {
		t.Fatal("arquivo acima do limite deveria ser recusado")
	}
	// E não pode deixar o arquivo truncado para trás.
	if _, _, err := d.Open("tests/2026/07/abc.jpg"); !errors.Is(err, ErrNotFound) {
		t.Error("upload recusado não deveria deixar arquivo no disco")
	}
}

func TestDevStorageBlocksPathTraversal(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	d.Dir = t.TempDir()

	unsafeKeys := []string{
		"../../../etc/passwd",
		"tests/../../../etc/passwd",
		"/etc/passwd",
		"",
	}
	for _, key := range unsafeKeys {
		if err := d.Save(key, "image/jpeg", strings.NewReader("x"), 100); err == nil {
			t.Errorf("Save deveria recusar a chave %q", key)
		}
		if _, _, err := d.Open(key); err == nil {
			t.Errorf("Open deveria recusar a chave %q", key)
		}
	}
}

func TestDevStorageVerifiesUploadSignature(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	key := "tests/2026/07/abc.jpg"
	exp := time.Now().Add(uploadTTL)
	expUnix := formatUnix(exp)
	sig := d.uploadSignature(key, exp)

	if err := d.VerifyUpload(key, expUnix, sig); err != nil {
		t.Fatalf("assinatura válida deveria passar: %v", err)
	}
	if err := d.VerifyUpload(key, expUnix, "assinatura-forjada"); err == nil {
		t.Error("assinatura forjada deveria ser recusada")
	}
	if err := d.VerifyUpload("tests/2026/07/outra.jpg", expUnix, sig); err == nil {
		t.Error("assinatura de outra chave deveria ser recusada")
	}

	expired := time.Now().Add(-time.Hour)
	if err := d.VerifyUpload(key, formatUnix(expired),
		d.uploadSignature(key, expired)); !errors.Is(err, ErrKeyExpired) {
		t.Error("upload vencido deveria dar ErrKeyExpired")
	}
}
