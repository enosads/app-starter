package media

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

// R2Storage é o driver de produção. O R2 fala o protocolo do S3, então quem
// assina é o próprio SDK da AWS — assinar SigV4 à mão seriam umas 80 linhas
// cujo erro não aparece na compilação, e sim como um 403 opaco do bucket.
type R2Storage struct {
	Signer
	client     *s3.Client
	presign    *s3.PresignClient
	bucket     string
	publicBase string
}

// NewR2 monta o driver. O endpoint do R2 é por conta, a região é sempre "auto"
// e o path style é obrigatório: o R2 não faz bucket por subdomínio.
func NewR2(accountID, accessKeyID, secretAccessKey, bucket, publicBaseURL string, signingKey []byte) (*R2Storage, error) {
	if accountID == "" || accessKeyID == "" || secretAccessKey == "" || bucket == "" {
		return nil, fmt.Errorf("incomplete R2 credentials")
	}
	if publicBaseURL == "" {
		return nil, fmt.Errorf("R2_PUBLIC_BASE_URL is required: it is the CDN domain that serves the photos")
	}
	client := s3.NewFromConfig(aws.Config{
		Region: "auto",
		Credentials: credentials.NewStaticCredentialsProvider(
			accessKeyID, secretAccessKey, "",
		),
	}, func(o *s3.Options) {
		o.BaseEndpoint = aws.String("https://" + accountID + ".r2.cloudflarestorage.com")
		o.UsePathStyle = true
	})
	return &R2Storage{
		Signer:     Signer{Secret: signingKey},
		client:     client,
		presign:    s3.NewPresignClient(client),
		bucket:     bucket,
		publicBase: strings.TrimSuffix(publicBaseURL, "/"),
	}, nil
}

func (r *R2Storage) Presign(ctx context.Context, req Request) (Upload, error) {
	now := time.Now()
	key, err := newKey(req.Prefix, req.ContentType, now)
	if err != nil {
		return Upload{}, err
	}

	// ContentType e ContentLength entram na assinatura, então o cliente é
	// obrigado a mandar exatamente os dois que declarou. É isso que impede
	// declarar 1 MB e subir 1 GB — sem eles, o limite seria só uma
	// sugestão validada no lado errado.
	ttl := uploadTTLFor(req.ContentType)
	signed, err := r.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(r.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(req.ContentType),
		ContentLength: aws.Int64(req.Size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return Upload{}, fmt.Errorf("signing the R2 upload: %w", err)
	}

	return Upload{
		Key:       r.Sign(key, req.UserID, now.Add(KeyTTL)),
		UploadURL: signed.URL,
		PublicURL: r.PublicURL(key),
		ExpiresAt: now.Add(ttl),
	}, nil
}

func (r *R2Storage) VerifyKey(signed string, userID uuid.UUID) (string, error) {
	return r.Verify(signed, userID, time.Now())
}

func (r *R2Storage) PublicURL(key string) string {
	return r.publicBase + "/" + key
}

func (r *R2Storage) KeyFromURL(publicURL string) (string, bool) {
	return keyFromBase(r.publicBase+"/", publicURL)
}

// Delete apaga o objeto no bucket. O `DeleteObject` do S3 é idempotente — apagar o que não existe
// devolve 204 —, e é por isso que "já não estava lá" não vira erro aqui.
func (r *R2Storage) Delete(ctx context.Context, key string) error {
	if !safeKey(key) {
		return ErrKeyInvalid
	}
	_, err := r.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(r.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("deleting %q from R2: %w", key, err)
	}
	return nil
}

// keyFromBase é a volta do PublicURL, e mora aqui porque os dois drivers a
// fazem do mesmo jeito: tirar o prefixo, recusar o que não o tem.
//
// Recusar importa. Uma `photo_url` apontando para fora do nosso bucket (o
// avatar que o Google devolve no login social, por exemplo) não é nossa para
// apagar, e tratá-la como chave montaria um DeleteObject com um caminho
// arbitrário vindo do banco.
func keyFromBase(base, publicURL string) (string, bool) {
	if base == "/" || !strings.HasPrefix(publicURL, base) {
		return "", false
	}
	key := strings.TrimPrefix(publicURL, base)
	if !safeKey(key) {
		return "", false
	}
	return key, true
}
