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
:root { color-scheme: light dark; --tinta: #1a1a1a; --fundo: #fbfaf8; --papel: #fff;
        --borda: #e4e0d9; --fraco: #6b6660; --marca: #1f5fbf; --sobre-marca: #fff; --erro: #a33; }
@media (prefers-color-scheme: dark) {
  :root { --tinta: #ece9e4; --fundo: #161513; --papel: #211f1c; --borda: #35322d;
          --fraco: #a09a92; --marca: #8ab8ff; --sobre-marca: #1a1a1a; --erro: #e88; }
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--fundo); color: var(--tinta);
       font: 16px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
header, main, footer { max-width: 34rem; margin: 0 auto; padding: 0 1.25rem; }
header { padding-top: 1.5rem; }
.marca { font-weight: 700; letter-spacing: .04em; text-transform: uppercase;
         font-size: .78rem; color: var(--marca); margin: 0 0 1rem; }
main { background: var(--papel); border: 1px solid var(--borda); border-radius: 14px;
       padding: 1.5rem 1.25rem; }
h1 { font-size: 1.4rem; line-height: 1.25; margin: 0 0 .5rem; }
h2 { font-size: 1.05rem; margin: 1.5rem 0 .5rem; }
p { margin: 0 0 .75rem; }
ul { margin: 0 0 .75rem; padding-left: 1.2rem; }
li { margin: 0 0 .3rem; }
.fraco, .ajuda, .local { color: var(--fraco); font-size: .9rem; }
.ajuda { display: block; }
.erro { background: rgba(170,51,51,.12); border-left: 3px solid var(--erro);
        padding: .6rem .75rem; border-radius: 4px; }
label { display: block; margin: 0 0 .9rem; font-size: .95rem; }
input[type=text], input[type=email], input[type=tel], input[type=number],
input[type=date], textarea, select {
  display: block; width: 100%; margin-top: .3rem; padding: .6rem .7rem;
  border: 1px solid var(--borda); border-radius: 8px; background: var(--fundo);
  color: var(--tinta); font: inherit; }
textarea { min-height: 5rem; }
fieldset { border: 1px solid var(--borda); border-radius: 10px; margin: 0 0 1rem;
           padding: .75rem .9rem; }
legend { font-weight: 600; font-size: .95rem; padding: 0 .3rem; }
button { width: 100%; padding: .85rem; border: 0; border-radius: 10px;
         background: var(--marca); color: var(--sobre-marca); font: inherit; font-weight: 700;
         cursor: pointer; }
.botoes { margin-top: 1.25rem; }
a { color: var(--marca); }
footer { padding: 1rem 1.25rem 2rem; font-size: .8rem; color: var(--fraco); text-align: center; }
form.enxuto button { background: transparent; color: var(--erro);
                     border: 1px solid var(--borda); font-weight: 400; }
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
