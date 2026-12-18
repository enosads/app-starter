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
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"html/template"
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
	"github.com/jackc/pgx/v5"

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

// notebookKey deriva a chave do cookie do segredo do JWT, com rótulo próprio:
// o mesmo segredo assina outras coisas, e um valor assinado para uma não pode
// valer na outra.
func (s *Server) notebookKey() []byte {
	m := hmac.New(sha256.New, s.sessionSecret)
	m.Write([]byte("test-notebook-session"))
	return m.Sum(nil)
}

// notebookCookieValue é `base64(user_id ‖ expira) . base64(hmac)`.
func (s *Server) notebookCookieValue(userID uuid.UUID, expires time.Time) string {
	payload := make([]byte, 24)
	copy(payload, userID[:])
	binary.BigEndian.PutUint64(payload[16:], uint64(expires.Unix()))
	m := hmac.New(sha256.New, s.notebookKey())
	m.Write(payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(m.Sum(nil))
}

func (s *Server) notebookCookieUser(value string, now time.Time) (uuid.UUID, bool) {
	p, sig, ok := strings.Cut(value, ".")
	if !ok {
		return uuid.Nil, false
	}
	enc := base64.RawURLEncoding
	payload, err1 := enc.DecodeString(p)
	got, err2 := enc.DecodeString(sig)
	if err1 != nil || err2 != nil || len(payload) != 24 {
		return uuid.Nil, false
	}
	m := hmac.New(sha256.New, s.notebookKey())
	m.Write(payload)
	if !hmac.Equal(got, m.Sum(nil)) {
		return uuid.Nil, false
	}
	if now.Unix() >= int64(binary.BigEndian.Uint64(payload[16:])) {
		return uuid.Nil, false
	}
	id, _ := uuid.FromBytes(payload[:16])
	return id, true
}

func (s *Server) setNotebookCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: notebookCookie, Value: value, Path: notebookPath, MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(s.publicBaseURL, "https://"),
		// Lax, e não Strict: quem abre o link do notebook pelo WhatsApp chega
		// por navegação de outro site e precisa levar o cookie. O POST de outro
		// site, que é o que o Lax não manda, ainda passa pelo `sameOrigin`.
		SameSite: http.SameSiteLaxMode,
	})
}

// notebookActor devolve quem está no notebook, já com a permissão conferida.
// `ok` falso quer dizer que a página de "entre pelo app" já foi escrita.
func (s *Server) notebookActor(w http.ResponseWriter, r *http.Request) (context.Context, authz.Actor, bool) {
	c, err := r.Cookie(notebookCookie)
	if err != nil {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	userID, ok := s.notebookCookieUser(c.Value, time.Now())
	if !ok {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	u, err := s.q.GetUserByID(r.Context(), userID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	if err != nil {
		s.notebookFailure(w, err)
		return nil, authz.Actor{}, false
	}
	ctx := context.WithValue(r.Context(), ctxUser, u)
	actor, err := s.authz.ActorFor(ctx, u)
	if err != nil {
		s.notebookFailure(w, err)
		return nil, authz.Actor{}, false
	}
	if !actor.CanTest() {
		s.notebookPage(w, http.StatusForbidden, "notebook-message", notebookMessage{
			Title: "Missing the Tests permission", Message: "This account does not have the Tests permission.",
			Detail: "Ask an app admin to grant it.",
		})
		return nil, authz.Actor{}, false
	}
	return ctx, actor, true
}

func (s *Server) notebookOutside(w http.ResponseWriter) {
	s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
		Title: "Enter from the app", Message: "The test notebook opens from the app.",
		Detail: "In the app, go to Profile → Test notebook. The link it opens is valid for 60 seconds and only once.",
	})
}

// sameOrigin recusa o POST que vem de outro site. O cookie Lax já não iria
// junto num formulário de fora; isto é o segundo cinto.
//
// Pelo `Sec-Fetch-Site`, e não pelo `Origin`: as páginas saem com
// `Referrer-Policy: no-referrer`, e com ela o navegador manda `Origin: null`
// até no formulário da própria página — conferir o `Origin` recusava tudo.
// Navegador antigo sem o cabeçalho passa, e fica só com o cookie Lax.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

func (s *Server) notebookSignIn(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	sum := sha256.Sum256([]byte(code))
	userID, err := s.q.ConsumeTestSignInCode(r.Context(), sum[:])
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.notebookFailure(w, err)
		return
	}
	if code == "" || err != nil {
		s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
			Title: "Expired link", Message: "This link was already used or has expired.",
			Detail: "Open the notebook again from the app: Profile → Test notebook.",
		})
		return
	}
	s.setNotebookCookie(w, s.notebookCookieValue(userID, time.Now().Add(notebookSessionTTL)),
		int(notebookSessionTTL.Seconds()))
	s.redirectSeeOther(w, r, notebookPath)
}

func (s *Server) notebookSignOut(w http.ResponseWriter, r *http.Request) {
	s.setNotebookCookie(w, "", -1)
	s.notebookPage(w, http.StatusOK, "notebook-message", notebookMessage{
		Title: "You left", Message: "You left the test notebook in this browser.",
	})
}

// --- os dados das páginas ---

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
