// Package media cuida do armazenamento de fotos e vídeos (Cloudflare R2,
// compatível com S3). A API nunca vê os bytes: ela assina uma URL, o app sobe o
// arquivo direto para o bucket e devolve só a chave
// (docs/02-architecture.md). Isso mantém o tráfego de upload fora da
// instância, que é o motivo de existir do desenho.
//
// Dois drivers implementam Storage: R2 em produção e Dev em desenvolvimento.
// O de dev não é um stub — guarda os bytes de verdade e os serve de volta, para
// que o smoke exercite presign, upload e download sem credencial nenhuma.
package media

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Limites de mídia.
const (
	MaxImageBytes = 10 << 20  // 10 MB por foto
	MaxVideoBytes = 150 << 20 // 150 MB por vídeo

	// Janela do PUT assinado. Curta de propósito: é só o tempo de subir o
	// arquivo, não o tempo de escrever o resto.
	uploadTTL = 15 * time.Minute

	// A janela do vídeo é muito maior, e não por causa do tamanho: os dois apps
	// sobem vídeo por uma fila que sobrevive ao app em segundo plano (URLSession
	// background no iOS, WorkManager no Android), e essas filas são agendadas
	// pelo sistema — ele pode segurar o envio esperando Wi-Fi ou bateria. Com 15
	// minutos, um upload que o sistema resolvesse adiar morreria com 403 do
	// bucket, e o app não teria como distinguir isso de credencial errada.
	videoUploadTTL = 6 * time.Hour

	// Validade da chave assinada, bem mais folgada que a do upload: entre subir
	// a foto e tocar em "publicar" o usuário pode demorar, desistir e voltar.
	KeyTTL = 24 * time.Hour
)

// uploadTTLFor devolve a janela do PUT assinado conforme o tipo.
func uploadTTLFor(contentType string) time.Duration {
	if IsVideo(contentType) {
		return videoUploadTTL
	}
	return uploadTTL
}

// extensions são os tipos aceitos e a extensão que cada um gera na chave. A
// extensão sai daqui, nunca do nome de arquivo do cliente — nome de arquivo é
// vetor de "../", unicode e comprimento.
//
// Só MP4 no vídeo: é o que AVAssetExportSession e o Media3 Transformer
// produzem nos dois apps, e o que toca sem transcodificação nos dois players.
var extensions = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
	"video/mp4":  "mp4",
}

// ExtensionFor devolve a extensão do tipo aceito, e false quando o tipo não é
// aceito. Quem valida e monta a mensagem é a camada de API.
func ExtensionFor(contentType string) (string, bool) {
	ext, ok := extensions[contentType]
	return ext, ok
}

// IsVideo diz se o tipo é de vídeo. Existe para o limite e a mensagem não
// dependerem de comparar strings soltas espalhadas pelos handlers.
func IsVideo(contentType string) bool {
	return strings.HasPrefix(contentType, "video/")
}

// MaxBytesFor devolve o limite de tamanho do tipo. Chamar isto em vez de
// MaxImageBytes cravado é o que impede um vídeo legítimo de ser cortado em
// 10 MB no meio do upload.
func MaxBytesFor(contentType string) int64 {
	switch {
	case IsVideo(contentType):
		return MaxVideoBytes
	default:
		return MaxImageBytes
	}
}

// Prefixos de chave, um por finalidade. Separá-los é o que impede um cliente de
// mandar a chave de uma finalidade em outra. Finalidade nova ganha o seu.
const (
	// O print do erro no test notebook (ADR 03). Prefixo próprio para o dia
	// de limpar: rodada velha não precisa de foto.
	PrefixTests = "tests"
	// A foto do perfil.
	PrefixAvatars = "avatars"
)

// Request é o pedido de uma URL assinada para um arquivo.
type Request struct {
	Prefix      string // um dos Prefix* acima
	ContentType string
	Size        int64
	UserID      uuid.UUID // dono da chave: só ele poderá usá-la
}

// Upload é o que o app recebe para subir um arquivo.
type Upload struct {
	// Key é opaca para o cliente: carrega a assinatura embutida e só volta para
	// a API.
	Key       string    `json:"key"`
	UploadURL string    `json:"upload_url"`
	PublicURL string    `json:"public_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Storage é a dependência de armazenamento do servidor, no mesmo formato do
// mail.Mailer: uma interface com driver real e driver de desenvolvimento.
type Storage interface {
	// Presign autoriza o envio de um arquivo e devolve as URLs.
	Presign(ctx context.Context, req Request) (Upload, error)
	// VerifyKey confere a chave assinada que o cliente devolve
	// e entrega a chave real. Erro quando a assinatura não bate, quando a chave
	// expirou ou quando foi emitida para outra conta.
	VerifyKey(signed string, userID uuid.UUID) (string, error)
	// PublicURL monta a URL final de uma chave já verificada.
	PublicURL(key string) string
	// KeyFromURL desfaz o PublicURL: devolve a chave e `false` quando a URL não
	// é deste armazenamento. Existe porque o banco guarda a **URL** (é o que o
	// app consome), e apagar precisa da chave.
	KeyFromURL(publicURL string) (string, bool)
	// Delete apaga o objeto. Chave que já não existe **não é erro** — quem
	// chama está tentando garantir a ausência, e ela já está garantida.
	Delete(ctx context.Context, key string) error
}

// newKey monta "tests/2026/07/<uuid>.jpg". A data no caminho ajuda o job de
// órfãos e a inspeção manual do bucket; o uuid torna a chave não adivinhável, que é o que sustenta servir mídia
// por URL pública-porém-não-adivinhável.
func newKey(prefix, contentType string, now time.Time) (string, error) {
	ext, ok := ExtensionFor(contentType)
	if !ok {
		return "", fmt.Errorf("file type not accepted: %q", contentType)
	}
	return fmt.Sprintf("%s/%d/%02d/%s.%s",
		prefix, now.Year(), int(now.Month()), uuid.NewString(), ext), nil
}
