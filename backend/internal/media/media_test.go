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

var secret = []byte("test-secret")

func TestSignAndVerifyKey(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	now := time.Now()

	signed := s.Sign("tests/2026/07/abc.jpg", owner, now.Add(KeyTTL))
	key, err := s.Verify(signed, owner, now)
	if err != nil {
		t.Fatalf("a freshly signed key should verify: %v", err)
	}
	if key != "tests/2026/07/abc.jpg" {
		t.Errorf("returned key = %q, want tests/2026/07/abc.jpg", key)
	}

	// A chave assinada não pode ser o caminho cru: se fosse, o cliente
	// conseguiria montar uma na mão.
	if strings.Contains(signed, "tests/2026/07/abc.jpg") {
		t.Error("the signed key should not expose the path in clear text")
	}
}

// O caso que justifica a assinatura existir: a chave da Alice na mão da
// Mallory. Sem isto, ela publicaria a foto da Alice como se fosse dela.
func TestKeyFromAnotherAccountIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	alice, mallory := uuid.New(), uuid.New()

	aliceKey := s.Sign("tests/2026/07/abc.jpg", alice, time.Now().Add(KeyTTL))

	if _, err := s.Verify(aliceKey, mallory, time.Now()); !errors.Is(err, ErrKeyForeign) {
		t.Errorf("a key from another account should return ErrKeyForeign, got %v", err)
	}
	// E continua valendo para a dona.
	if _, err := s.Verify(aliceKey, alice, time.Now()); err != nil {
		t.Errorf("the key's owner should be able to use it: %v", err)
	}
}

func TestTamperedKeyIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	signed := s.Sign("tests/2026/07/abc.jpg", owner, time.Now().Add(KeyTTL))
	parts := strings.Split(signed, ".")

	cases := map[string]string{
		"swapped signature":    parts[0] + "." + parts[1] + "." + encodeSegment("not-a-mac"),
		"swapped path":         encodeSegment("tests/2026/07/other.jpg") + "." + parts[1] + "." + parts[2],
		"stretched expiration": parts[0] + "." + encodeSegment("99999999999") + "." + parts[2],
		"too few parts":        parts[0] + "." + parts[1],
		"too many parts":       signed + ".extra",
		"invalid base64":       "!!!.###.$$$",
		"empty string":         "",
		"another app's secret": Signer{Secret: []byte("another-secret")}.
			Sign("tests/2026/07/abc.jpg", owner, time.Now().Add(KeyTTL)),
	}
	for name, forged := range cases {
		if _, err := s.Verify(forged, owner, time.Now()); err == nil {
			t.Errorf("%s: should be rejected, but it was accepted", name)
		}
	}
}

func TestExpiredKeyIsRejected(t *testing.T) {
	s := Signer{Secret: secret}
	owner := uuid.New()
	issuedAt := time.Now().Add(-2 * KeyTTL)

	signed := s.Sign("tests/2026/07/abc.jpg", owner, issuedAt.Add(KeyTTL))
	if _, err := s.Verify(signed, owner, time.Now()); !errors.Is(err, ErrKeyExpired) {
		t.Errorf("an expired key should return ErrKeyExpired, got %v", err)
	}
	// Dentro da validade, passa.
	if _, err := s.Verify(signed, owner, issuedAt); err != nil {
		t.Errorf("within its lifetime it should be accepted: %v", err)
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
			t.Errorf("%s generated a malformed key: %q", contentType, key)
		}
		if !strings.HasSuffix(key, "."+ext) {
			t.Errorf("%s should generate extension .%s, got %q", contentType, ext, key)
		}
	}

	// Duas chamadas nunca colidem: a chave precisa ser não adivinhável.
	a, _ := newKey(PrefixTests, "image/jpeg", at)
	b, _ := newKey(PrefixTests, "image/jpeg", at)
	if a == b {
		t.Error("two keys in a row should not be equal")
	}

	// Formato fora da lista continua recusado — o mapa é a lista fechada.
	if _, err := newKey(PrefixTests, "video/quicktime", at); err == nil {
		t.Error("video/quicktime should not be accepted (MP4 only)")
	}
}

func TestHasPrefix(t *testing.T) {
	// Impede mandar a chave de um avatar como foto de post, e vice-versa.
	if !HasPrefix("tests/2026/07/abc.jpg", PrefixTests) {
		t.Error("a post key should match the posts prefix")
	}
	if HasPrefix("avatars/2026/07/abc.jpg", PrefixTests) {
		t.Error("an avatar key should NOT match the posts prefix")
	}
	// Prefixo tem que casar no separador, não por substring.
	if HasPrefix("postsfalsos/abc.jpg", PrefixTests) {
		t.Error("the prefix should match only up to the slash")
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
		t.Fatalf("presign failed: %v", err)
	}
	if up.Key == "" || up.UploadURL == "" || up.PublicURL == "" || up.ExpiresAt.IsZero() {
		t.Fatalf("presign should fill in all four fields, it returned %+v", up)
	}
	if !strings.HasPrefix(up.UploadURL, "http://localhost:8080/v1/dev/media/tests/") {
		t.Errorf("unexpected upload_url: %q", up.UploadURL)
	}
	// A chave devolvida tem que ser utilizável por quem pediu.
	key, err := d.VerifyKey(up.Key, owner)
	if err != nil {
		t.Fatalf("the presign key should verify: %v", err)
	}
	if !strings.HasSuffix(up.PublicURL, key) {
		t.Errorf("public_url %q should end in the key %q", up.PublicURL, key)
	}
}

// O contrato que faz o smoke valer alguma coisa: o que sobe, desce igual.
func TestDevStorageRoundTripsBytes(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	d.Dir = t.TempDir()
	content := []byte("not a real photo, but it is bytes")

	if err := d.Save("tests/2026/07/abc.jpg", "image/jpeg",
		bytes.NewReader(content), MaxImageBytes); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	f, contentType, err := d.Open("tests/2026/07/abc.jpg")
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer func() { _ = f.Close() }()
	read, _ := io.ReadAll(f)
	if !bytes.Equal(read, content) {
		t.Errorf("the bytes read differ from the stored ones: %q", read)
	}
	if contentType != "image/jpeg" {
		t.Errorf("content type = %q, want image/jpeg", contentType)
	}

	if _, _, err := d.Open("tests/2026/07/does-not-exist.jpg"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing file should return ErrNotFound, got %v", err)
	}
}

func TestDevStorageRejectsOversizedFile(t *testing.T) {
	d := NewDev("http://localhost:8080", secret)
	d.Dir = t.TempDir()

	err := d.Save("tests/2026/07/abc.jpg", "image/jpeg",
		bytes.NewReader(bytes.Repeat([]byte("x"), 100)), 10)
	if err == nil {
		t.Fatal("a file above the limit should be rejected")
	}
	// E não pode deixar o arquivo truncado para trás.
	if _, _, err := d.Open("tests/2026/07/abc.jpg"); !errors.Is(err, ErrNotFound) {
		t.Error("a rejected upload should not leave a file on disk")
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
			t.Errorf("Save should reject the key %q", key)
		}
		if _, _, err := d.Open(key); err == nil {
			t.Errorf("Open should reject the key %q", key)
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
		t.Fatalf("a valid signature should be accepted: %v", err)
	}
	if err := d.VerifyUpload(key, expUnix, "forged-signature"); err == nil {
		t.Error("a forged signature should be rejected")
	}
	if err := d.VerifyUpload("tests/2026/07/other.jpg", expUnix, sig); err == nil {
		t.Error("a signature for another key should be rejected")
	}

	expired := time.Now().Add(-time.Hour)
	if err := d.VerifyUpload(key, formatUnix(expired),
		d.uploadSignature(key, expired)); !errors.Is(err, ErrKeyExpired) {
		t.Error("an expired upload should return ErrKeyExpired")
	}
}
