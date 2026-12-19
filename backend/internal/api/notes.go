package api

// A fatia de exemplo: avisos. Pequena de propósito, mas com tudo o que uma fatia
// costuma ter — leitura pública paginada por cursor, escrita atrás de permissão,
// validação com mensagem própria e caso no test notebook.

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/danielgtaylor/huma/v2"
	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/push"
)

const notesPageSize = 20

type noteJSON struct {
	ID        uuid.UUID `json:"id" format:"uuid"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func noteToJSON(n sqlc.Note) noteJSON {
	return noteJSON{ID: n.ID, Title: n.Title, Body: n.Body, CreatedAt: n.CreatedAt}
}

type listNotesInput struct {
	Cursor string `query:"cursor" doc:"The next_cursor of the previous page. Opaque: do not build it by hand"`
}

type listNotesOutput struct {
	Body struct {
		Notes      []noteJSON `json:"notes"`
		NextCursor string     `json:"next_cursor,omitempty" doc:"Missing on the last page"`
	}
}

// listNotes é leitura do portão aberto: quem não tem conta também lê.
func (s *Server) listNotes(ctx context.Context, in *listNotesInput) (*listNotesOutput, error) {
	at, id, err := decodeCursorDesc(in.Cursor)
	if err != nil {
		return nil, errorf(http.StatusBadRequest, "invalid_cursor", "invalid cursor")
	}
	rows, err := s.q.ListNotes(ctx, sqlc.ListNotesParams{BeforeAt: at, BeforeID: id, PageLimit: notesPageSize + 1})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	out := &listNotesOutput{}
	if len(rows) > notesPageSize {
		rows = rows[:notesPageSize]
		last := rows[len(rows)-1]
		out.Body.NextCursor = encodeCursor(last.CreatedAt, last.ID)
	}
	out.Body.Notes = make([]noteJSON, 0, len(rows))
	for _, n := range rows {
		out.Body.Notes = append(out.Body.Notes, noteToJSON(n))
	}
	return out, nil
}

// requirePublish é o portão da escrita. A tela também esconde o botão, mas quem
// barra é aqui.
func (s *Server) requirePublish(ctx context.Context) (authz.Actor, error) {
	actor, err := s.actorFrom(ctx)
	if err != nil {
		return actor, businessError(s.log, err)
	}
	if !actor.CanPublish() {
		return actor, errorf(http.StatusForbidden, "forbidden", "you do not have permission to publish notes")
	}
	return actor, nil
}

type createNoteInput struct {
	Body struct {
		Title string `json:"title" doc:"1 to 120 characters"`
		Body  string `json:"body,omitempty" doc:"Up to 4000 characters"`
	}
}

type noteOutput struct {
	Body noteJSON
}

func (s *Server) createNote(ctx context.Context, in *createNoteInput) (*noteOutput, error) {
	actor, err := s.requirePublish(ctx)
	if err != nil {
		return nil, err
	}
	title, body := strings.TrimSpace(in.Body.Title), strings.TrimSpace(in.Body.Body)
	if title == "" || utf8.RuneCountInString(title) > 120 {
		return nil, validationError("the title must have 1 to 120 characters")
	}
	if utf8.RuneCountInString(body) > 4000 {
		return nil, validationError("the text can have up to 4000 characters")
	}
	author := actor.UserID
	n, err := s.q.CreateNote(ctx, sqlc.CreateNoteParams{AuthorID: &author, Title: title, Body: body})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if s.push != nil {
		s.push.QueueForEveryone(ctx, s.q, author, push.Message{Title: n.Title, Body: n.Body, Screen: "notes"})
	}
	return &noteOutput{Body: noteToJSON(n)}, nil
}

type noteIDInput struct {
	ID string `path:"id"`
}

func (s *Server) deleteNote(ctx context.Context, in *noteIDInput) (*struct{}, error) {
	if _, err := s.requirePublish(ctx); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, errorf(http.StatusNotFound, "not_found", "not found")
	}
	n, err := s.q.DeleteNote(ctx, id)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	if n == 0 {
		return nil, errorf(http.StatusNotFound, "not_found", "not found")
	}
	return nil, nil
}

// noteRoutes registra as rotas: avisos (a fatia de exemplo).
func (s *Server) noteRoutes(api huma.API, limits routeLimits) {
	huma.Register(api, huma.Operation{
		OperationID: "list-notes",
		Method:      http.MethodGet,
		Path:        "/v1/notes",
		Summary:     "List the notes",
		Description: "**Public, no sign-in.** Newest first, paginated by cursor.",
		Tags:        []string{tagNotes},
		Middlewares: huma.Middlewares{asHumaMiddleware(limits.publicRead), asHumaMiddleware(s.optionalAuth)},
	}, s.listNotes)

	huma.Register(api, huma.Operation{
		OperationID:   "create-note",
		Method:        http.MethodPost,
		Path:          "/v1/notes",
		Summary:       "Publish a note",
		Description:   "Requires **Publish**.",
		Tags:          []string{tagNotes},
		Security:      requiresAuth,
		DefaultStatus: http.StatusCreated,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.createNote)

	huma.Register(api, huma.Operation{
		OperationID:   "delete-note",
		Method:        http.MethodDelete,
		Path:          "/v1/notes/{id}",
		Summary:       "Delete a note",
		Description:   "Requires **Publish**.",
		Tags:          []string{tagNotes},
		Security:      requiresAuth,
		DefaultStatus: http.StatusNoContent,
		Middlewares:   huma.Middlewares{asHumaMiddleware(s.authenticated)},
	}, s.deleteNote)
}
