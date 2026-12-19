package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/enosads/app-starter/backend/internal/media"
)

// Envio de arquivo: a API assina a URL, o app sobe direto para o bucket e
// devolve só a chave. Os bytes nunca passam por aqui.

type presignFile struct {
	ContentType string `json:"content_type" example:"image/jpeg"`
	Size        int64  `json:"size" doc:"In bytes. It is embedded in the signature: uploading another size fails"`
}

type presignInput struct {
	Body struct {
		// A finalidade decide a permissão exigida e o prefixo da chave. Separar
		// os prefixos é o que impede mandar a chave de uma finalidade em outra.
		Purpose string        `json:"purpose" enum:"tests,avatar"`
		Files   []presignFile `json:"files"`
	}
}

type presignOutput struct {
	Body struct {
		Uploads []media.Upload `json:"uploads"`
	}
}

func (s *Server) presignMedia(ctx context.Context, in *presignInput) (*presignOutput, error) {
	if !s.mediaEnabled {
		return nil, errorf(http.StatusServiceUnavailable, "media_unavailable",
			"photo upload is unavailable at the moment")
	}
	// Finalidade nova é um `case` a mais: prefixo, permissão e quantidade próprios.
	var prefix string
	switch in.Body.Purpose {
	case "tests":
		if _, err := s.requireTests(ctx); err != nil {
			return nil, err
		}
		if len(in.Body.Files) == 0 || len(in.Body.Files) > maxTestPhotos {
			return nil, validationError("send one to three files")
		}
		prefix = media.PrefixTests
	case "avatar":
		if len(in.Body.Files) != 1 {
			return nil, validationError("send one file")
		}
		prefix = media.PrefixAvatars
	default:
		return nil, validationError("unknown purpose")
	}
	out := &presignOutput{}
	for _, f := range in.Body.Files {
		if _, ok := media.ExtensionFor(f.ContentType); !ok || media.IsVideo(f.ContentType) {
			return nil, validationError("format not accepted: use JPEG, PNG or WebP")
		}
		if f.Size <= 0 || f.Size > media.MaxBytesFor(f.ContentType) {
			return nil, validationError("each photo can be up to 10 MB")
		}
		up, err := s.media.Presign(ctx, media.Request{
			Prefix: prefix, ContentType: f.ContentType, Size: f.Size, UserID: userIn(ctx).ID,
		})
		if err != nil {
			return nil, businessError(s.log, err)
		}
		out.Body.Uploads = append(out.Body.Uploads, up)
	}
	return out, nil
}

// mediaRoutes registra as rotas: mídia.
func (s *Server) mediaRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "presign-media",
		Method:      http.MethodPost,
		Path:        "/v1/media/presign",
		Summary:     "Sign the file upload",
		Description: "Returns the signed URL of each file. The app PUTs straight to the bucket and sends back only the `key`.",
		Tags:        []string{tagMedia},
		Security:    requiresAuth,
		Middlewares: huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.presignMedia)
}
