package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/media"
)

// Rotas de conveniência para desenvolvimento e para o smoke. Só são registradas
// quando ENV=dev (ver Router): num host público, `promote` seria um backdoor.

type devPromoteInput struct {
	Body struct {
		Role string `json:"role,omitempty" enum:"admin,publish,tests"`
	}
}

// devPromote concede uma permissão à conta autenticada, para o smoke exercitar
// os caminhos de gestão sem acesso ao banco.
func (s *Server) devPromote(ctx context.Context, in *devPromoteInput) (*struct{}, error) {
	role, ok := parseRole(in.Body.Role)
	if !ok {
		return nil, validationError("permissão inválida")
	}
	if err := s.q.GrantUserRole(ctx, sqlc.GrantUserRoleParams{UserID: userIn(ctx).ID, Role: role}); err != nil {
		return nil, businessError(s.log, err)
	}
	return nil, nil
}

// parseRole lê uma permissão concedível. Os testes leem os `case` daqui por
// regex: permissão nova entra como um `case` por linha, e também no `enum` acima.
func parseRole(raw string) (sqlc.Role, bool) {
	switch role := sqlc.Role(raw); role {
	case sqlc.RoleAdmin:
		return role, true
	case sqlc.RolePublish:
		return role, true
	case sqlc.RoleTests:
		return role, true
	default:
		return "", false
	}
}

// --- armazenamento de mídia em desenvolvimento ---

// devMediaRoutes registra o PUT e o GET que fazem do driver de dev um
// armazenamento de verdade, e não um stub. Ficam fora do Huma de propósito: são
// bytes crus com chave de vários segmentos, e encanação de desenvolvimento não
// tem por que sujar o contrato em /docs.
func (s *Server) devMediaRoutes(r chi.Router) {
	store, ok := s.media.(*media.DevStorage)
	if !ok {
		return // com R2 configurado, o upload vai direto para o bucket
	}
	r.Put("/v1/dev/media/*", s.devMediaUpload(store))
	r.Get("/v1/dev/media/*", s.devMediaDownload(store))
}

func (s *Server) devMediaUpload(store *media.DevStorage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/v1/dev/media/")
		q := r.URL.Query()
		if err := store.VerifyUpload(key, q.Get("exp"), q.Get("sig")); err != nil {
			// Mesma resposta que o R2 daria a uma assinatura ruim.
			writeError(w, http.StatusForbidden, "invalid_signature",
				"assinatura de upload inválida ou expirada")
			return
		}
		contentType := r.Header.Get("Content-Type")
		if _, ok := media.ExtensionFor(contentType); !ok {
			writeError(w, http.StatusBadRequest, "invalid_content_type",
				"formato não aceito")
			return
		}
		// O limite é por tipo: com MaxImageBytes cravado aqui, todo vídeo seria
		// cortado em 10 MB — e o smoke acusaria "upload_failed" sem dizer por quê.
		if err := store.Save(key, contentType, r.Body, media.MaxBytesFor(contentType)); err != nil {
			writeError(w, http.StatusBadRequest, "upload_failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

func (s *Server) devMediaDownload(store *media.DevStorage) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/v1/dev/media/")
		f, contentType, err := store.Open(key)
		if err != nil {
			status, code := http.StatusNotFound, "not_found"
			if errors.Is(err, media.ErrKeyInvalid) {
				status, code = http.StatusBadRequest, "invalid_id"
			}
			writeError(w, status, code, "mídia não encontrada")
			return
		}
		defer func() { _ = f.Close() }()
		w.Header().Set("Content-Type", contentType)
		if _, err := io.Copy(w, f); err != nil {
			s.log.Error("falha servindo mídia de dev", "err", err, "key", key)
		}
	}
}
