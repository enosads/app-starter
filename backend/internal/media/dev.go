package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DevStorage é o driver de desenvolvimento, e de propósito **não** é um stub:
// guarda os bytes num diretório temporário e os serve de volta pelas rotas
// /v1/dev/media/*, que só existem com ENV=dev.
//
// A diferença importa. Um stub devolvendo "https://example.invalid/..." só
// permitiria ao smoke afirmar que voltou uma string não vazia — e passaria com
// o pipeline inteiro quebrado. Guardando de verdade, a afirmação passa a ser
// "os bytes que subi são baixáveis na URL que ficou gravada em test_results.photo_urls",
// que é a que pega um presign errado.
//
// O conteúdo some quando o diretório temporário é limpo; nada aqui pretende
// sobreviver a um reboot.
type DevStorage struct {
	Signer
	// BaseURL é a raiz da própria API, ex.: http://localhost:8080.
	BaseURL string
	// Dir é onde os bytes ficam.
	Dir string
}

func NewDev(baseURL string, signingKey []byte) *DevStorage {
	return &DevStorage{
		Signer:  Signer{Secret: signingKey},
		BaseURL: strings.TrimSuffix(baseURL, "/"),
		Dir:     filepath.Join(os.TempDir(), "app-starter-media"),
	}
}

func (d *DevStorage) Presign(_ context.Context, req Request) (Upload, error) {
	now := time.Now()
	key, err := newKey(req.Prefix, req.ContentType, now)
	if err != nil {
		return Upload{}, err
	}
	exp := now.Add(uploadTTLFor(req.ContentType))

	// A URL de upload leva assinatura própria para que o PUT não fique aberto a
	// qualquer um que descubra a rota, mesmo em dev.
	q := url.Values{
		"exp": {formatUnix(exp)},
		"sig": {d.uploadSignature(key, exp)},
	}
	return Upload{
		Key:       d.Sign(key, req.UserID, now.Add(KeyTTL)),
		UploadURL: fmt.Sprintf("%s/v1/dev/media/%s?%s", d.BaseURL, key, q.Encode()),
		PublicURL: d.PublicURL(key),
		ExpiresAt: exp,
	}, nil
}

func (d *DevStorage) VerifyKey(signed string, userID uuid.UUID) (string, error) {
	return d.Verify(signed, userID, time.Now())
}

func (d *DevStorage) PublicURL(key string) string {
	return d.BaseURL + "/v1/dev/media/" + key
}

func (d *DevStorage) KeyFromURL(publicURL string) (string, bool) {
	return keyFromBase(d.BaseURL+"/v1/dev/media/", publicURL)
}

// Delete apaga os bytes de verdade, como o resto deste driver — é o que
// permite ao smoke afirmar que a foto sumiu com a conta em vez de afirmar que
// uma função foi chamada. Ausente não é erro, igual ao R2.
func (d *DevStorage) Delete(_ context.Context, key string) error {
	if !safeKey(key) {
		return ErrKeyInvalid
	}
	path := filepath.Join(d.Dir, filepath.FromSlash(key))
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(path + ".type"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// --- o lado servidor, usado pelas rotas /v1/dev/media/* ---

var ErrNotFound = errors.New("mídia não encontrada")

// VerifyUpload confere a assinatura do PUT antes de aceitar bytes.
func (d *DevStorage) VerifyUpload(key, exp, sig string) error {
	if !safeKey(key) {
		return ErrKeyInvalid
	}
	expUnix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil {
		return ErrKeyInvalid
	}
	if time.Now().After(time.Unix(expUnix, 0)) {
		return ErrKeyExpired
	}
	if sig != d.uploadSignature(key, time.Unix(expUnix, 0)) {
		return ErrKeyInvalid
	}
	return nil
}

// Save grava os bytes, recusando o que passar de max. O tipo vai num arquivo
// irmão para o GET conseguir devolver o Content-Type certo.
func (d *DevStorage) Save(key, contentType string, r io.Reader, max int64) error {
	if !safeKey(key) {
		return ErrKeyInvalid
	}
	path := filepath.Join(d.Dir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	// O defer cobre os caminhos de erro; quem **verifica** é o Close explícito
	// lá embaixo. Fechar duas vezes não faz mal — o segundo devolve erro, e é
	// esse que se descarta.
	defer func() { _ = f.Close() }()

	// LimitReader com max+1 para distinguir "no limite" de "passou dele".
	n, err := io.Copy(f, io.LimitReader(r, max+1))
	if err != nil {
		return err
	}
	if n > max {
		_ = os.Remove(path)
		return fmt.Errorf("arquivo maior que o limite de %d bytes", max)
	}
	// Num caminho de escrita há sistema de arquivos que só reporta a falha no
	// fechamento. Engolir aqui seria gravar pela metade e escrever o arquivo de
	// tipo ao lado, deixando uma mídia truncada com cara de íntegra.
	if err := f.Close(); err != nil {
		return err
	}
	return os.WriteFile(path+".type", []byte(contentType), 0o644)
}

// Open devolve os bytes e o tipo do arquivo guardado.
func (d *DevStorage) Open(key string) (io.ReadCloser, string, error) {
	if !safeKey(key) {
		return nil, "", ErrKeyInvalid
	}
	path := filepath.Join(d.Dir, filepath.FromSlash(key))
	f, err := os.Open(path)
	if err != nil {
		return nil, "", ErrNotFound
	}
	contentType := "application/octet-stream"
	if raw, err := os.ReadFile(path + ".type"); err == nil {
		contentType = string(raw)
	}
	return f, contentType, nil
}

func (d *DevStorage) uploadSignature(key string, exp time.Time) string {
	// Prefixo "upload" para esta assinatura não valer como chave de mídia nem
	// vice-versa, mesmo compartilhando o segredo.
	return encodeSegment(string(d.mac("upload|"+key, uuid.Nil, formatUnix(exp))))
}

func formatUnix(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

// safeKey barra travessia de diretório. A chave chega pelo caminho da URL, e
// mesmo com a assinatura cobrindo tudo esta checagem fica: é ela que garante
// que os bytes não escapem de d.Dir.
func safeKey(key string) bool {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") {
		return false
	}
	return filepath.IsLocal(filepath.FromSlash(key))
}
