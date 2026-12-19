package api

// As três páginas que as lojas pedem por endereço: a política de privacidade, os termos e como
// excluir a conta (ADR 13). São públicas e iguais para todo mundo.

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// O nome que a pessoa lê nas páginas.
const appName = "Starter"

// A data dos textos. Mudou uma frase em `legal/`, mude aqui.
const legalUpdated = "December 18, 2026"

//go:embed legal/*.html
var legalFS embed.FS

var legalPages = map[string]string{
	"/privacy":        "Privacy policy",
	"/terms":          "Terms of use",
	"/delete-account": "Delete your account",
}

var legalTemplates = template.Must(template.Must(template.New("layout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — {{.App}}</title><style>{{.Style}}</style></head>
<body><header><p class="brand">{{.App}}</p></header>
<main><h1>{{.Title}}</h1>{{.Body}}</main>
<footer><a href="/privacy">Privacy policy</a> · <a href="/terms">Terms of use</a></footer></body></html>
`)).ParseFS(legalFS, "legal/*.html"))

// LegalInfo é quem responde pelo app. Vazio, as páginas não existem: política de privacidade sem
// responsável não serve a ninguém, e publicada com um nome de mentira é pior que nenhuma.
type LegalInfo struct {
	Operator, Contact string
}

func (l LegalInfo) complete() bool { return l.Operator != "" && l.Contact != "" }

func (s *Server) legalRoutes(r chi.Router, read func(http.Handler) http.Handler) {
	for path, title := range legalPages {
		r.With(read).Get(path, s.legalPage(path, title))
	}
}

func (s *Server) legalPage(path, title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.legal.complete() {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{
			"App": appName, "Operator": s.legal.Operator, "Contact": s.legal.Contact,
			"Updated": legalUpdated, "Title": title, "Style": template.CSS(publicPageStyle),
		}
		var body, page bytes.Buffer
		if err := legalTemplates.ExecuteTemplate(&body, path[1:]+".html", data); err != nil {
			s.log.Error("could not render the page", "path", path, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		data["Body"] = template.HTML(body.String()) //nolint:gosec // saiu do html/template logo acima
		if err := legalTemplates.ExecuteTemplate(&page, "layout", data); err != nil {
			s.log.Error("could not render the page", "path", path, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		setPublicPageHeaders(w, publicPageCSP)
		_, _ = w.Write(page.Bytes())
	}
}
