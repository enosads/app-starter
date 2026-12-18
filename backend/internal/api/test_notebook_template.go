package api

import "html/template"

// A folha e o HTML das páginas do test notebook. O Go delas está em test_notebook_web.go.

// notebookStyle acrescenta à folha das páginas públicas o que o notebook tem a
// mais: a página é mais larga (o painel é uma tabela), e há abas e selos.
const notebookStyle = `
header, main, footer { max-width: 46rem; }
/* A cor da marca em texto e em fundo. Trocou a marca? Confira o contraste do texto:
   4,5:1 nos dois temas. O amarelo do "bloqueado" é sinal, e não marca. */
:root { --brand-text: #1f5fbf; --brand-bg: rgba(31,95,191,.12); --warning: #b8860b; }
@media (prefers-color-scheme: dark) { :root { --brand-text: #8ab8ff; --brand-bg: rgba(138,184,255,.16); } }
a, header p { color: var(--brand-text); }
/* A plataforma é uma escolha só, e pesa mais que as abas: controle segmentado escuro. */
nav.platforms { display: flex; border: 1px solid var(--border); border-radius: 10px; overflow: hidden;
                  margin: .4rem 0 1rem; }
nav.platforms a { flex: 1; text-align: center; padding: .55rem .4rem; text-decoration: none;
                    color: var(--ink); font-weight: 600; }
nav.platforms a + a { border-left: 1px solid var(--border); }
nav.platforms a.current { background: var(--ink); color: var(--surface); }
/* As abas: discretas, e a atual só tingida. */
nav.tabs { display: flex; flex-wrap: wrap; gap: .3rem; margin: .5rem 0 1rem; }
nav.tabs a { padding: .25rem .6rem; border: 1px solid var(--border); border-radius: 999px;
             text-decoration: none; font-size: .82rem; color: var(--muted); }
nav.tabs a.current { background: var(--brand-bg); border-color: var(--brand-text);
                   color: var(--brand-text); font-weight: 700; }
table.board { border-collapse: collapse; width: 100%; font-size: .85rem; margin: .5rem 0 1rem; }
table.board th, table.board td { border-bottom: 1px solid var(--border); padding: .3rem .4rem; text-align: left; }
table.board td.n { text-align: center; white-space: nowrap; font-variant-numeric: tabular-nums; }
.case { border: 1px solid var(--border); border-radius: 12px; padding: .9rem 1rem; margin: 0 0 1rem; }
.case h3 { font-size: 1rem; margin: 0 0 .4rem; }
.badge { display: inline-block; font-size: .75rem; font-weight: 700; padding: .1rem .45rem;
        border-radius: 999px; border: 1px solid var(--border); margin-right: .3rem; }
.badge.passed { background: rgba(46,125,50,.15); border-color: #2e7d32; }
.badge.failed { background: rgba(170,51,51,.15); border-color: var(--error); }
.badge.blocked { background: rgba(184,134,11,.15); border-color: var(--warning); }
.badge.retest { border-style: dashed; }
.badge.case_issue { background: transparent; border-style: dotted; }
details { margin: .4rem 0 .6rem; }
summary { cursor: pointer; font-weight: 600; }
ol { margin: .4rem 0 .6rem; padding-left: 1.3rem; }
/* O cartão diz a minha marca de longe: a faixa à esquerda e o selo no canto. */
.head { display: flex; justify-content: space-between; align-items: flex-start; gap: .6rem; }
.head .badge { margin: .1rem 0 0; white-space: nowrap; }
.badge.pending { color: var(--muted); }
.case.st-passed { border-left: 6px solid #2e7d32; }
.case.st-failed { border-left: 6px solid var(--error); }
.case.st-blocked { border-left: 6px solid var(--warning); }
.case.st-case_issue { border-left: 6px dotted var(--muted); }
.case { scroll-margin-top: 1rem; }
.case.saved { box-shadow: 0 0 0 3px rgba(46,125,50,.35); }
.case.no-permission { border-style: dashed; }
.badge.no-permission { background: rgba(184,134,11,.15); border-color: var(--warning); margin-right: .4rem; }
.permission-note { font-size: .9rem; margin: 0 0 .5rem; }
.saved-note { background: rgba(46,125,50,.12); border: 1px solid #2e7d32; border-radius: 8px;
               padding: .55rem .75rem; margin: .4rem 0 .6rem; font-size: .92rem; }
.progress { display: flex; align-items: center; gap: .6rem; font-size: .9rem; color: var(--muted); }
.progress progress { flex: 0 0 7rem; accent-color: #2e7d32; }
/* As quatro respostas: duas grandes (funcionou, deu erro) e duas menores. Cada
   uma é o seu formulário, e as que pedem texto abrem antes de enviar. */
.actions { display: flex; flex-wrap: wrap; gap: .5rem; margin: .7rem 0 0; }
.actions form.direct { flex: 1 1 9rem; margin: 0; }
.actions details.action { flex: 1 1 9rem; margin: 0; }
/* Aberto um passo, os outros saem da frente: a tela fica só com o que se está
   respondendo, e tocar no título de novo cancela e devolve os botões. */
.actions details.action[open] { flex-basis: 100%; }
.actions:has(details.action[open]) > :not([open]) { display: none; }
.actions details.action[open] > summary::after { content: " · cancel"; font-weight: 400; color: var(--muted); }
.actions details.a-minor { flex-basis: 40%; }
.actions button, .actions summary { width: 100%; box-sizing: border-box; border-radius: 10px; padding: .7rem .8rem;
                                font-weight: 700; font-size: .95rem; text-align: center; }
.actions summary { list-style: none; border: 1.5px solid var(--border); background: var(--surface); }
.actions summary::-webkit-details-marker { display: none; }
.actions .a-failed > summary { border-color: var(--error); color: var(--error); }
.actions .a-minor > summary { font-weight: 500; font-size: .85rem; color: var(--muted); padding: .5rem .6rem; }
.actions details[open] > summary { background: var(--bg); }
.actions details form { padding: .7rem 0 0; }
.actions .b-passed { background: #2e7d32; color: #fff; }
/* Vermelho fixo: o --error do tema escuro é rosa claro, e o texto branco some nele. */
.actions .b-failed { background: #b3261e; color: #fff; }
.actions .b-neutral { background: var(--ink); color: var(--surface); }
details.remark > summary { font-size: .88rem; color: var(--brand-text); }
.mark-by { font-size: .85rem; margin: .2rem 0; }
.mark-by.previous { color: #666; font-style: italic; }
.photos { display: flex; gap: .4rem; flex-wrap: wrap; margin: .3rem 0; }
.photos img { width: 5.5rem; height: 5.5rem; object-fit: cover; border-radius: 8px; border: 1px solid var(--border); }
.row { display: flex; justify-content: space-between; gap: 1rem; flex-wrap: wrap; align-items: baseline; }
`

const notebookTemplate = `
{{define "notebook-head"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
<style>` + publicPageStyle + notebookStyle + `</style>
</head>
<body>
<header><p class="brand">Starter &middot; Test notebook</p></header>
<main>
{{end}}

{{define "notebook-foot"}}
</main>
<footer><p><a href="/app/tests">Runs</a> &middot; <a href="/app/tests/leave">Leave</a></p></footer>
</body>
</html>
{{end}}

{{define "notebook-message"}}{{template "notebook-head" .}}
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{if .Detail}}<p class="muted">{{.Detail}}</p>{{end}}
{{template "notebook-foot" .}}{{end}}

{{define "notebook-home"}}{{template "notebook-head" .}}
<h1>Test notebook</h1>
<p class="muted">Hi, {{.Name}}. A run is one pass through the whole app, with the builds you are testing.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<h2>Runs</h2>
{{if not .Runs}}<p class="muted">No runs yet. Open the first one below.</p>{{end}}
<ul>
{{range .Runs}}<li><a href="/app/tests/runs/{{.ID}}">{{.Name}}</a>
  {{if .ClosedAt}}<span class="badge">closed</span>{{else}}<span class="badge passed">open</span>{{end}}
  <span class="muted">{{.Passed}} passed &middot; {{.Failed}} failed &middot; {{.Blocked}} blocked{{if .CaseIssues}} &middot; {{.CaseIssues}} cases to review{{end}}</span></li>
{{end}}
</ul>
<h2>Open a run</h2>
<form method="post" action="/app/tests/runs">
<label>Name<input type="text" name="name" value="{{.Default}}" maxlength="120" required></label>
<label>iPhone build <span class="hint">In TestFlight, below the app name. E.g. 1.4 (42)</span>
  <input type="text" name="ios_build" maxlength="60"></label>
<label>Android build<input type="text" name="android_build" maxlength="60"></label>
<button type="submit">Open run</button>
</form>
{{template "notebook-foot" .}}{{end}}

{{define "mark-fields"}}<input type="hidden" name="case" value="{{.ID}}">
      <input type="hidden" name="platform" value="{{.Platform}}">
      <input type="hidden" name="feature" value="{{.Feature}}">{{if .Retest}}
      <input type="hidden" name="retest" value="1">{{end}}{{end}}

{{define "notebook-run"}}{{template "notebook-head" .}}
<div class="row">
  <h1>{{.Run.Name}}</h1>
  {{if .Closed}}<span class="badge">closed &mdash; read-only</span>{{end}}
</div>
<p class="muted">
  {{if .Run.IosBuild}}iPhone {{.Run.IosBuild}} &middot; {{end}}{{if .Run.AndroidBuild}}Android {{.Run.AndroidBuild}} &middot; {{end}}
  {{.Run.Passed}} passed &middot; {{.Run.Failed}} failed &middot; {{.Run.Blocked}} blocked
  {{if .Run.CaseIssues}}&middot; {{.Run.CaseIssues}} cases to review {{end}}&middot; <a href="{{.ReportURL}}">report</a>
</p>

<p><strong>I am testing on:</strong></p>
<nav class="platforms">{{range .Platforms}}<a href="{{.URL}}"{{if .Current}} class="current"{{end}}>{{.Label}}</a>{{end}}</nav>

<details>
<summary>Board: every tab on every platform</summary>
<table class="board">
<tr><th>Aba</th>{{range $.PanelPlatforms}}<th>{{.}}</th>{{end}}</tr>
{{range .Features}}<tr><td><a href="{{.URL}}">{{.Title}}</a></td>
{{range .Cells}}<td class="n">{{if .Applies}}{{.Passed}}/{{.Total}}{{if .Failed}} &middot; <strong>{{.Failed}} failed</strong>{{end}}{{if .Blocked}} &middot; {{.Blocked}} blocked{{end}}{{if .Retest}} &middot; {{.Retest}} to retest{{end}}{{if .CaseIssues}} &middot; {{.CaseIssues}} to review{{end}}{{else}}&mdash;{{end}}</td>{{end}}
</tr>{{end}}
</table>
</details>

<nav class="tabs">{{range .Features}}<a href="{{.URL}}"{{if .Current}} class="current"{{end}}>{{.Title}}</a>{{end}}</nav>

<div class="row">
  <h2>{{.FeatureTitle}} &middot; {{.PlatformLabel}}</h2>
  <a href="{{.ToggleRetest}}">{{if .OnlyRetest}}show all{{else}}only the ones to retest{{end}}</a>
</div>
{{if not .Cases}}<p class="muted">{{if .OnlyRetest}}Nothing to retest in this tab.{{else}}No case in this tab is tested on this platform.{{end}}</p>{{end}}

{{if .CaseCount}}<p class="progress"><progress value="{{.MarkedByMe}}" max="{{.CaseCount}}"></progress>
  <span>You marked <strong>{{.MarkedByMe}} of {{.CaseCount}}</strong> cases in this tab.</span></p>{{end}}

{{range .Cases}}
<section class="case{{if .MyStatus}} st-{{.MyStatus}}{{end}}{{if .Saved}} saved{{end}}{{if .Missing}} no-permission{{end}}" id="{{.ID}}">
  <div class="head">
    <h3>{{.Title}}</h3>
    {{if .MyStatus}}<span class="badge {{.MyStatus}}">{{.MyStatusLabel}}</span>{{else}}<span class="badge pending">to test</span>{{end}}
  </div>
  {{if .Missing}}<p class="permission-note"><span class="badge no-permission">no permission</span>Your account is missing the permission {{range $i, $n := .Missing}}{{if $i}} and {{end}}<strong>{{$n}}</strong>{{end}}. Ask an admin, use another account or mark it "I could not test it".</p>{{end}}
  {{if .Saved}}<p class="saved-note" role="status">&#10003; Mark saved: <strong>{{.MyStatusLabel}}</strong>. You can move on to the next case.</p>{{end}}
  {{range .Previous}}<p class="mark-by previous"><span class="badge {{.Status}}">{{.StatusLabel}}</span>your earlier mark, in &ldquo;{{.RunName}}&rdquo;{{if .Comment}}: {{.Comment}}{{end}}</p>
  {{end}}{{range .Marks}}<p class="mark-by"><span class="badge {{.Status}}">{{.StatusLabel}}</span>{{if .Mine}}you{{else}}{{.Tester}}{{end}}{{if .Comment}}: {{.Comment}}{{end}}{{if .Retest}} <span class="badge retest">to retest: {{.Retest}}</span>{{end}}</p>
  {{if .Photos}}<p class="photos">{{range .Photos}}<a href="{{.}}" rel="noreferrer"><img src="{{.}}" alt="failure screenshot"></a>{{end}}</p>{{end}}{{end}}
  <details{{if not .MyStatus}} open{{end}}>
    <summary>How to test</summary>
    {{if .Needs}}<p class="muted">You will need: {{range $i, $n := .Needs}}{{if $i}}, {{end}}{{$n}}{{end}}.</p>{{end}}
    {{if .Technical}}<p class="muted">This case is technical; if a step makes no sense to you, mark it "I could not test it" and say why.</p>{{end}}
    <ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol>
    <p><strong>What should happen:</strong> {{.Expected}}</p>
  </details>
  {{if not $.Closed}}
  {{/* Marcado, os botões se recolhem: o caso já tem resposta, e mudar é a exceção. */}}
  {{if .MyStatus}}<details class="remark"{{if .Error}} open{{end}}><summary>Change my mark</summary>{{end}}
  {{if .Error}}<p class="error">{{.Error}}</p>{{end}}
  <div class="actions">
    <form method="post" action="{{.Action}}" class="direct">{{template "mark-fields" .}}
      <input type="hidden" name="status" value="passed">
      <button type="submit" class="b-passed">&#10003; It worked</button>
    </form>
    {{/* O erro é em dois passos: abrir, contar o que aconteceu (e anexar o
         print) e só então enviar. É a confirmação, e é o que faz o print ir
         junto com o primeiro envio — que é o que vira PR no conserto automático. */}}
    <details class="action a-failed"{{if and .Error (eq .MyStatus "")}} open{{end}}><summary>&#10007; It failed</summary>
      <form method="post" action="{{.Action}}" enctype="multipart/form-data">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="failed">
        <label>What happened? <span class="hint">Say what you saw and what you expected.</span>
          <textarea name="comment" maxlength="2000" required>{{if eq .MyStatus "failed"}}{{.MyComment}}{{end}}</textarea></label>
        <label>Screenshots <span class="hint">Optional, up to three. Attach them now: they go along with the failure.</span>
          <input type="file" name="photos" accept="image/*" multiple></label>
        <button type="submit" class="b-failed">Send the failure</button>
      </form>
    </details>
    <details class="action a-minor"><summary>I could not test it</summary>
      <form method="post" action="{{.Action}}">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="blocked">
        <label>Why? <span class="hint">Optional: missing device, account, permission…</span>
          <textarea name="comment" maxlength="2000">{{if eq .MyStatus "blocked"}}{{.MyComment}}{{end}}</textarea></label>
        <button type="submit" class="b-neutral">Mark as blocked</button>
      </form>
    </details>
    <details class="action a-minor"><summary>The case is wrong</summary>
      <form method="post" action="{{.Action}}">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="case_issue">
        <label>What is wrong with the case? <span class="hint">A step that does not exist, a result that does not match the app, or why it makes no sense.</span>
          <textarea name="comment" maxlength="2000" required>{{if eq .MyStatus "case_issue"}}{{.MyComment}}{{end}}</textarea></label>
        <button type="submit" class="b-neutral">Send for review</button>
      </form>
    </details>
  </div>
  {{if .MyStatus}}</details>{{end}}
  {{end}}
</section>
{{end}}

{{if not .Closed}}
<form method="post" action="/app/tests/runs/{{.Run.ID}}/close" class="compact buttons">
  <button type="submit">Close the run</button>
</form>
{{end}}
{{template "notebook-foot" .}}{{end}}
`

var notebookTemplates = template.Must(template.New("notebook").Parse(notebookTemplate))
