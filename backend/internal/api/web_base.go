package api

// O que toda página HTML servida por aqui compartilha: a CSP, os cabeçalhos e a
// folha. Páginas deste servidor **não têm JavaScript** (ADR 03).

import "net/http"

// publicPageCSP desliga tudo com `default-src 'none'`, e o que volta é o mínimo:
// a folha embutida e o POST do próprio formulário. Não há `script-src` porque
// não há uma linha de JavaScript aqui.
const publicPageCSP = "default-src 'none'; style-src 'unsafe-inline'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// publicPageStyle é a folha embutida: uma requisição a menos, e nada de abrir
// `style-src` para `'self'`.
const publicPageStyle = `
:root { color-scheme: light dark; --ink: #1a1a1a; --bg: #fbfaf8; --surface: #fff;
        --border: #e4e0d9; --muted: #6b6660; --brand: #1f5fbf; --on-brand: #fff; --error: #a33; }
@media (prefers-color-scheme: dark) {
  :root { --ink: #ece9e4; --bg: #161513; --surface: #211f1c; --border: #35322d;
          --muted: #a09a92; --brand: #8ab8ff; --on-brand: #1a1a1a; --error: #e88; }
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--ink);
       font: 16px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
header, main, footer { max-width: 34rem; margin: 0 auto; padding: 0 1.25rem; }
header { padding-top: 1.5rem; }
.brand { font-weight: 700; letter-spacing: .04em; text-transform: uppercase;
         font-size: .78rem; color: var(--brand); margin: 0 0 1rem; }
main { background: var(--surface); border: 1px solid var(--border); border-radius: 14px;
       padding: 1.5rem 1.25rem; }
h1 { font-size: 1.4rem; line-height: 1.25; margin: 0 0 .5rem; }
h2 { font-size: 1.05rem; margin: 1.5rem 0 .5rem; }
p { margin: 0 0 .75rem; }
ul { margin: 0 0 .75rem; padding-left: 1.2rem; }
li { margin: 0 0 .3rem; }
.muted, .hint, .place { color: var(--muted); font-size: .9rem; }
.hint { display: block; }
.error { background: rgba(170,51,51,.12); border-left: 3px solid var(--error);
        padding: .6rem .75rem; border-radius: 4px; }
label { display: block; margin: 0 0 .9rem; font-size: .95rem; }
input[type=text], input[type=email], input[type=tel], input[type=number],
input[type=date], textarea, select {
  display: block; width: 100%; margin-top: .3rem; padding: .6rem .7rem;
  border: 1px solid var(--border); border-radius: 8px; background: var(--bg);
  color: var(--ink); font: inherit; }
textarea { min-height: 5rem; }
fieldset { border: 1px solid var(--border); border-radius: 10px; margin: 0 0 1rem;
           padding: .75rem .9rem; }
legend { font-weight: 600; font-size: .95rem; padding: 0 .3rem; }
button { width: 100%; padding: .85rem; border: 0; border-radius: 10px;
         background: var(--brand); color: var(--on-brand); font: inherit; font-weight: 700;
         cursor: pointer; }
.buttons { margin-top: 1.25rem; }
a { color: var(--brand); }
footer { padding: 1rem 1.25rem 2rem; font-size: .8rem; color: var(--muted); text-align: center; }
form.compact button { background: transparent; color: var(--error);
                     border: 1px solid var(--border); font-weight: 400; }
`

// setPublicPageHeaders é o cinto das páginas sem script: `no-store` porque a
// página carrega dado de quem entrou, `no-referrer` para a URL não vazar.
func setPublicPageHeaders(w http.ResponseWriter, csp string) {
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
}

// redirectSeeOther é o 303 depois de um POST, com os cabeçalhos que o
// `http.Redirect` não põe.
func (s *Server) redirectSeeOther(w http.ResponseWriter, r *http.Request, target string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusSeeOther)
}
