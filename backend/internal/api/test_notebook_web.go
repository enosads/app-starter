package api

// A página do test notebook (ADR 03), em
// `/app/tests`. HTML gerado aqui, **sem uma linha de JavaScript**, com a CSP
// do web_base.go: o tutorial recolhível é `<details>`, e cada marca é um
// formulário de verdade.
//
// A entrada é pela conta do app: o app pede um código de uso único
// (`POST /v1/test-notebook/sign-in-code`) e abre `/app/tests/enter?code=…`;
// aqui o código vira um cookie assinado, `HttpOnly`, `Path=/app/tests`, que
// dura um dia. A permissão **Tests** é conferida a cada pedido, então tirá-la
// tira o notebook na hora, mesmo com o cookie no navegador.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/media"
	"github.com/enosads/app-starter/backend/testnotebook"
)

const (
	notebookPath       = "/app/tests"
	notebookCookie     = "test_notebook"
	notebookSessionTTL = 24 * time.Hour
)

// testNotebookWebRoutes registra as páginas. Recebe o limite de leitura das
// páginas públicas: a entrada troca código, e código se adivinha por força.
func (s *Server) testNotebookWebRoutes(r chi.Router, read func(http.Handler) http.Handler) {
	r.With(read).Get(notebookPath+"/enter", s.notebookSignIn)
	r.With(read).Get(notebookPath+"/leave", s.notebookSignOut)
	r.With(read).Get(notebookPath, s.notebookHome)
	r.With(read).Get(notebookPath+"/runs/{id}", s.notebookRunPage)
	r.With(read).Get(notebookPath+"/runs/{id}/report", s.notebookRunReport)
	r.With(read).Post(notebookPath+"/runs", s.notebookCreateRun)
	r.With(read).Post(notebookPath+"/runs/{id}/mark", s.notebookMark)
	r.With(read).Post(notebookPath+"/runs/{id}/close", s.notebookCloseRun)
}

// --- a sessão do site ---

type notebookMessage struct {
	Title, Message, Detail string
}

type notebookHomeData struct {
	Title   string
	Name    string
	Runs    []testRunJSON
	Error   string
	Default string
}

type platformLink struct {
	Code, Label, URL string
	Current          bool
}

type featureLink struct {
	Code, Title, URL string
	Current          bool
	Cells            []panelCell
}

// panelCell é uma célula do painel aba × plataforma: dos casos da aba que se
// testam nesta plataforma, quantos têm uma marca valendo, e como.
type panelCell struct {
	Applies                        bool
	Total, Passed, Failed, Blocked int
	Retest, CaseIssues             int
}

type markView struct {
	Tester, Status, StatusLabel, Comment string
	Mine                                 bool
	Retest                               string
	Photos                               []string
}

// previousView é o veredito de uma rodada anterior, mostrado ao lado do caso
// para quem testa saber de onde está partindo.
type previousView struct {
	Tester, Status, StatusLabel, Comment, RunName string
}

type caseView struct {
	ID, Title, Expected string
	Steps               []string
	Needs               []string
	// Missing são as permissões que o caso pede e a conta não tem, já com o
	// rótulo da tela. O caso continua na lista: o painel de cobertura não pode
	// ganhar buraco calado, e quem não pode fazer marca "I could not test it".
	Missing       []string
	Technical     bool
	Marks         []markView
	Previous      []previousView
	MyStatus      string
	MyStatusLabel string
	MyComment     string
	// Saved é o caso que acabou de receber a marca: o cartão mostra o aviso de
	// "marca salva" e a página rola até ele.
	Saved  bool
	Error  string
	Action string
	// Os campos ocultos que toda marca leva, repetidos em cada formulário.
	Platform, Feature string
	Retest            bool
}

type notebookRunData struct {
	Title         string
	Run           testRunJSON
	Closed        bool
	Platforms     []platformLink
	Platform      string
	PlatformLabel string
	Features      []featureLink
	Feature       string
	FeatureTitle  string
	OnlyRetest    bool
	ToggleRetest  string
	Cases         []caseView
	// O progresso desta aba nesta plataforma: quantos casos você já marcou.
	MarkedByMe, CaseCount int
	ReportURL             string
	PanelPlatforms        []string
}

var (
	platformLabels = map[string]string{"ios": "iPhone", "android": "Android", "web": "Web"}
	statusLabels   = map[string]string{
		"passed": "Passed", "failed": "Failed", "blocked": "Blocked",
		"case_issue": "Case to review",
	}
)

// missingPermissions devolve o rótulo das permissões que o caso pede e o
// testador não tem. `admin` é superset (ADR 04): quem administra não recebe
// destaque nenhum.
func missingPermissions(actor authz.Actor, needs []string) []string {
	if actor.HasAnyRole(sqlc.RoleAdmin) {
		return nil
	}
	var out []string
	for _, n := range needs {
		role, ok := strings.CutPrefix(n, "permission:")
		if ok && !actor.HasAnyRole(sqlc.Role(role)) {
			out = append(out, roleLabel(role))
		}
	}
	return out
}

// needLabel traduz o que o caso precisa para a frase que o testador entende.
func needLabel(n string) string {
	if role, ok := strings.CutPrefix(n, "permission:"); ok {
		return "the permission " + roleLabel(role)
	}
	switch n {
	case "physical-device":
		return "a real device (not the simulator)"
	case "two-devices":
		return "two devices"
	case "second-account":
		return "a second account"
	case "push":
		return "notifications turned on"
	case "production":
		return "the production app"
	case "homolog":
		return "the staging environment"
	case "next-day":
		return "coming back the next day"
	case "set-up-first":
		return "preparing the data first (see the steps)"
	}
	return n
}

func roleLabel(role string) string {
	switch role {
	case "admin":
		return "Admin"
	case "publish":
		return "Publish"
	case "tests":
		return "Tests"
	}
	return role
}

// --- as páginas ---

func (s *Server) notebookHome(w http.ResponseWriter, r *http.Request) {
	ctx, _, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	rows, err := s.q.ListTestRuns(ctx)
	if err != nil {
		s.notebookFailure(w, err)
		return
	}
	data := notebookHomeData{
		Title: "Test notebook", Name: userIn(ctx).Name, Runs: []testRunJSON{},
		Error: r.URL.Query().Get("error"), Default: monthName(time.Now()) + " pass",
	}
	for _, row := range rows {
		j := testRunRowJSON(sqlc.TestRun{
			ID: row.ID, Name: row.Name, IosBuild: row.IosBuild,
			AndroidBuild: row.AndroidBuild, OpenedAt: row.OpenedAt, ClosedAt: row.ClosedAt,
		})
		j.Passed, j.Failed, j.Blocked, j.CaseIssues = row.Passed, row.Failed, row.Blocked, row.CaseIssues
		data.Runs = append(data.Runs, j)
	}
	s.notebookPage(w, http.StatusOK, "notebook-home", data)
}

func monthName(t time.Time) string {
	months := []string{
		"January", "February", "March", "April", "May", "June", "July",
		"August", "September", "October", "November", "December",
	}
	return fmt.Sprintf("%s %d", months[t.Month()-1], t.Year())
}

func (s *Server) notebookCreateRun(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origin refused", http.StatusForbidden)
		return
	}
	ctx, _, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	in := &createTestRunInput{}
	in.Body.Name = r.FormValue("name")
	in.Body.IosBuild = r.FormValue("ios_build")
	in.Body.AndroidBuild = r.FormValue("android_build")
	run, err := s.createTestRun(ctx, in)
	if err != nil {
		s.redirectSeeOther(w, r, notebookPath+"?error="+url.QueryEscape(errorDetail(err)))
		return
	}
	s.redirectSeeOther(w, r, notebookPath+"/runs/"+run.Body.ID)
}

func (s *Server) notebookCloseRun(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origin refused", http.StatusForbidden)
		return
	}
	ctx, _, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if _, err := s.closeTestRun(ctx, &testRunIDInput{ID: id}); err != nil && !isStatus(err, http.StatusConflict) {
		s.notebookFailure(w, err)
		return
	}
	s.redirectSeeOther(w, r, notebookPath+"/runs/"+id)
}

func (s *Server) notebookMark(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origin refused", http.StatusForbidden)
		return
	}
	// Até três fotos de 10 MB, com folga para o resto do formulário.
	r.Body = http.MaxBytesReader(w, r.Body, maxTestPhotos*media.MaxImageBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		http.Error(w, "form too large: up to three 10 MB photos", http.StatusRequestEntityTooLarge)
		return
	}
	ctx, actor, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	in := &markTestResultInput{ID: id}
	in.Body.CaseID = r.FormValue("case")
	in.Body.Platform = r.FormValue("platform")
	in.Body.Status = r.FormValue("status")
	in.Body.Comment = r.FormValue("comment")
	back := url.Values{"tab": {r.FormValue("feature")}, "platform": {in.Body.Platform}}
	if r.FormValue("retest") == "1" {
		back.Set("filter", "retest")
	}
	// Foto nova substitui as da marca anterior; nenhuma foto mantém as que já
	// estavam (`nil`). O upload é aqui, no servidor, porque a página não tem
	// script para falar com o presign.
	var photos []string
	var err error
	if r.MultipartForm != nil && len(r.MultipartForm.File["photos"]) > 0 {
		photos, err = s.uploadTestPhotos(ctx, actor.UserID, r.MultipartForm.File["photos"])
	}
	if err == nil {
		_, err = s.recordTestMark(ctx, actor, in, photos)
	}
	if err != nil {
		if !isStatus(err, http.StatusUnprocessableEntity) && !isStatus(err, http.StatusConflict) {
			s.notebookFailure(w, err)
			return
		}
		back.Set("error", errorDetail(err))
		back.Set("case", in.Body.CaseID)
	} else {
		back.Set("saved", in.Body.CaseID)
	}
	s.redirectSeeOther(w, r, notebookPath+"/runs/"+id+"?"+back.Encode()+"#"+in.Body.CaseID)
}

// uploadTestPhotos sobe os prints pelo mesmo `Storage` do resto do app: pede o
// presign e faz o PUT daqui. O tipo vem dos bytes, não do nome do arquivo.
func (s *Server) uploadTestPhotos(ctx context.Context, userID uuid.UUID, files []*multipart.FileHeader) ([]string, error) {
	if !s.mediaEnabled {
		return nil, errorf(http.StatusUnprocessableEntity, "media_unavailable", "photo upload is unavailable right now; mark it without the photo")
	}
	if len(files) > maxTestPhotos {
		return nil, errorf(http.StatusUnprocessableEntity, "too_many_photos", "up to three photos per mark")
	}
	urls := []string{}
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, media.MaxImageBytes+1))
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > media.MaxImageBytes {
			return nil, errorf(http.StatusUnprocessableEntity, "photo_too_big", "each photo can be up to 10 MB")
		}
		kind := http.DetectContentType(data)
		if _, ok := media.ExtensionFor(kind); !ok || !strings.HasPrefix(kind, "image/") {
			return nil, errorf(http.StatusUnprocessableEntity, "invalid_photo", "the photo must be a JPEG, PNG or similar")
		}
		up, err := s.media.Presign(ctx, media.Request{
			Prefix: media.PrefixTests, ContentType: kind,
			Size: int64(len(data)), UserID: userID,
		})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, up.UploadURL, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", kind)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		_ = res.Body.Close()
		if res.StatusCode/100 != 2 {
			return nil, fmt.Errorf("photo upload returned %d", res.StatusCode)
		}
		urls = append(urls, up.PublicURL)
	}
	return urls, nil
}

// notebookCSP é a CSP das páginas públicas mais as imagens do armazenamento:
// o print do erro é a única coisa que o notebook busca de fora.
func (s *Server) notebookCSP() string {
	if s.media == nil {
		return publicPageCSP
	}
	u, err := url.Parse(s.media.PublicURL("x"))
	if err != nil || u.Host == "" {
		return publicPageCSP
	}
	return publicPageCSP + "; img-src " + u.Scheme + "://" + u.Host
}

func errorDetail(err error) string {
	var m *huma.ErrorModel
	if errors.As(err, &m) {
		return m.Detail
	}
	return "could not save"
}

func isStatus(err error, status int) bool {
	var m *huma.ErrorModel
	return errors.As(err, &m) && m.Status == status
}

// runState junta o que as duas leituras da rodada (a página e o relatório)
// precisam: a rodada, as marcas com o "to retest" já decidido, e o catálogo.
type runState struct {
	catalog testnotebook.Catalog
	run     *testRunDetailOutput
}

func (s *Server) loadRunState(ctx context.Context, id string) (runState, error) {
	c, err := s.catalog()
	if err != nil {
		return runState{}, err
	}
	detail, err := s.getTestRun(ctx, &testRunIDInput{ID: id})
	if err != nil {
		return runState{}, err
	}
	return runState{catalog: c, run: detail}, nil
}

func (s *Server) notebookRunPage(w http.ResponseWriter, r *http.Request) {
	ctx, actor, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	st, err := s.loadRunState(ctx, id)
	if err != nil {
		if isStatus(err, http.StatusNotFound) {
			s.notebookPage(w, http.StatusNotFound, "notebook-message", notebookMessage{
				Title: "Run not found", Message: "This run does not exist.",
			})
			return
		}
		s.notebookFailure(w, err)
		return
	}
	q := r.URL.Query()
	platform := q.Get("platform")
	if platformLabels[platform] == "" {
		platform = "ios"
	}
	feature := q.Get("tab")
	if !slices.ContainsFunc(st.catalog.Features, func(f testnotebook.Feature) bool { return f.Feature == feature }) {
		feature = st.catalog.Features[0].Feature
	}
	onlyRetest := q.Get("filter") == "retest"
	base := notebookPath + "/runs/" + id

	link := func(feature, platform string, retest bool) string {
		v := url.Values{"tab": {feature}, "platform": {platform}}
		if retest {
			v.Set("filter", "retest")
		}
		return base + "?" + v.Encode()
	}

	// As marcas por caso e plataforma.
	type key struct{ caseID, platform string }
	marks := map[key][]testResultJSON{}
	for _, m := range st.run.Body.Results {
		k := key{m.CaseID, m.Platform}
		marks[k] = append(marks[k], m)
	}
	me := actor.UserID.String()

	// O veredito de antes é só consulta: se falhar, a página abre sem ele.
	type prevKey struct{ caseID, platform string }
	previous := map[prevKey][]previousView{}
	runID, _ := uuid.Parse(id) // loadRunState já provou que o id é válido
	if prev, err := s.q.ListPreviousTestResults(ctx, sqlc.ListPreviousTestResultsParams{RunID: runID, TesterID: actor.UserID}); err == nil {
		for _, m := range prev {
			k := prevKey{m.CaseID, m.Platform}
			previous[k] = append(previous[k], previousView{
				Tester: m.TesterName, Status: m.Status,
				StatusLabel: statusLabels[m.Status], Comment: m.Comment, RunName: m.RunName,
			})
		}
	} else {
		s.log.Warn("notebook: previous verdict", "err", err)
	}

	data := notebookRunData{
		Title: st.run.Body.Run.Name, Run: st.run.Body.Run, Closed: st.run.Body.Run.ClosedAt != nil,
		Platform: platform, PlatformLabel: platformLabels[platform], Feature: feature,
		OnlyRetest: onlyRetest, ToggleRetest: link(feature, platform, !onlyRetest),
		ReportURL: base + "/report", PanelPlatforms: []string{"iPhone", "Android", "Web"},
	}
	for _, p := range []string{"ios", "android", "web"} {
		data.Platforms = append(data.Platforms, platformLink{
			Code: p, Label: platformLabels[p],
			URL: link(feature, p, onlyRetest), Current: p == platform,
		})
	}
	for _, f := range st.catalog.Features {
		fl := featureLink{
			Code: f.Feature, Title: f.Title, URL: link(f.Feature, platform, onlyRetest),
			Current: f.Feature == feature,
		}
		for _, p := range []string{"ios", "android", "web"} {
			cell := panelCell{}
			for _, k := range f.Cases {
				if !slices.Contains(k.Platforms, testnotebook.Platform(p)) {
					continue
				}
				cell.Applies = true
				cell.Total++
				// A célula conta pela pior marca que ainda vale: um erro de
				// qualquer testador é o que o coordenador precisa ver.
				worst := ""
				for _, m := range marks[key{k.ID, p}] {
					if m.Retest != "" {
						cell.Retest++
						continue
					}
					// O caso errado não diz nada do app: conta à parte, e não
					// entra na pior marca.
					if m.Status == "case_issue" {
						cell.CaseIssues++
						continue
					}
					if m.Status == "failed" || (m.Status == "blocked" && worst != "failed") || worst == "" {
						worst = m.Status
					}
				}
				switch worst {
				case "passed":
					cell.Passed++
				case "failed":
					cell.Failed++
				case "blocked":
					cell.Blocked++
				}
			}
			fl.Cells = append(fl.Cells, cell)
		}
		data.Features = append(data.Features, fl)
		if f.Feature != feature {
			continue
		}
		data.FeatureTitle = f.Title
		for _, k := range f.Cases {
			if !slices.Contains(k.Platforms, testnotebook.Platform(platform)) {
				continue
			}
			cv := caseView{
				ID: k.ID, Title: k.Title, Expected: k.Expected, Steps: k.Steps,
				Technical: k.Audience == testnotebook.AudienceTechnical, Action: base + "/mark",
				Platform: platform, Feature: feature, Retest: onlyRetest,
			}
			for _, n := range k.Needs {
				cv.Needs = append(cv.Needs, needLabel(n))
			}
			cv.Missing = missingPermissions(actor, k.Needs)
			cv.Previous = previous[prevKey{k.ID, platform}]
			retest := false
			for _, m := range marks[key{k.ID, platform}] {
				mv := markView{
					Tester: m.TesterName, Status: m.Status, StatusLabel: statusLabels[m.Status],
					Comment: m.Comment, Mine: m.TesterID == me, Photos: m.PhotoURLs,
				}
				switch m.Retest {
				case "changed":
					mv.Retest = "the case changed after this mark"
				case "touched":
					mv.Retest = "the app changed here after this mark (" + strings.TrimSuffix(m.RetestBy, ".yaml") + ")"
				}
				retest = retest || m.Retest != ""
				if mv.Mine {
					cv.MyStatus, cv.MyStatusLabel, cv.MyComment = m.Status, statusLabels[m.Status], m.Comment
				}
				cv.Marks = append(cv.Marks, mv)
			}
			if onlyRetest && !retest {
				continue
			}
			if q.Get("case") == k.ID {
				cv.Error = q.Get("error")
			}
			cv.Saved = q.Get("saved") == k.ID && cv.Error == ""
			data.CaseCount++
			if cv.MyStatus != "" {
				data.MarkedByMe++
			}
			data.Cases = append(data.Cases, cv)
		}
	}
	s.notebookPage(w, http.StatusOK, "notebook-run", data)
}

// notebookRunReport é a rodada em Markdown: os erros e os bloqueios, com o
// comentário e o id do caso. Serve para colar numa conversa — e o id leva ao
// YAML, e o YAML (`paths:`) ao código.
func (s *Server) notebookRunReport(w http.ResponseWriter, r *http.Request) {
	ctx, _, ok := s.notebookActor(w, r)
	if !ok {
		return
	}
	st, err := s.loadRunState(ctx, chi.URLParam(r, "id"))
	if err != nil {
		s.notebookFailure(w, err)
		return
	}
	run := st.run.Body.Run
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", run.Name)
	if run.IosBuild != "" || run.AndroidBuild != "" {
		fmt.Fprintf(&b, "Builds: iOS %s · Android %s\n\n", orDash(run.IosBuild), orDash(run.AndroidBuild))
	}
	fmt.Fprintf(&b, "Passed %d · failed %d · blocked %d · cases to review %d\n",
		run.Passed, run.Failed, run.Blocked, run.CaseIssues)
	// "Casos a revisar" é o que se corrige no YAML de `backend/testnotebook/cases/`,
	// e não no app: vem por último, com o próprio título.
	for _, status := range []string{"failed", "blocked", "case_issue"} {
		heading := map[string]string{
			"failed": "Failed", "blocked": "Blocked",
			"case_issue": "Cases to review (the problem is the case, not the app)",
		}[status]
		wrote := false
		for _, m := range st.run.Body.Results {
			if m.Status != status {
				continue
			}
			if !wrote {
				fmt.Fprintf(&b, "\n## %s\n", heading)
				wrote = true
			}
			title := m.CaseID
			if k, ok := st.catalog.Case(m.CaseID); ok {
				title = k.Title
			}
			fmt.Fprintf(&b, "\n- **%s** (`%s`, %s, %s)", title, m.CaseID, platformLabels[m.Platform], m.TesterName)
			if m.Retest != "" {
				b.WriteString(" — to retest")
			}
			if m.Comment != "" {
				fmt.Fprintf(&b, "\n  %s", strings.ReplaceAll(m.Comment, "\n", "\n  "))
			}
		}
	}
	b.WriteString("\n")
	setPublicPageHeaders(w, publicPageCSP)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func (s *Server) notebookFailure(w http.ResponseWriter, err error) {
	s.log.Error("the notebook page failed", "error", err)
	s.notebookPage(w, http.StatusInternalServerError, "notebook-message", notebookMessage{
		Title: "Something went wrong", Message: "Could not open the notebook right now.", Detail: "Try again in a moment.",
	})
}

func (s *Server) notebookPage(w http.ResponseWriter, status int, name string, data any) {
	var buf strings.Builder
	if err := notebookTemplates.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("could not render the notebook", "page", name, "err", err)
		http.Error(w, "error building the page", http.StatusInternalServerError)
		return
	}
	setPublicPageHeaders(w, s.notebookCSP())
	w.WriteHeader(status)
	_, _ = w.Write([]byte(buf.String()))
}

// --- os gabaritos ---
