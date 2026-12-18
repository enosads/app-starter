package api

// A página do caderno de testes (ADR 03), em
// `/app/testes`. HTML gerado aqui, **sem uma linha de JavaScript**, com a CSP
// do web_base.go: o tutorial recolhível é `<details>`, e cada marca é um
// formulário de verdade.
//
// A entrada é pela conta do app: o app pede um código de uso único
// (`POST /v1/test-notebook/sign-in-code`) e abre `/app/testes/entrar?codigo=…`;
// aqui o código vira um cookie assinado, `HttpOnly`, `Path=/app/testes`, que
// dura um dia. A permissão **Testes** é conferida a cada pedido, então tirá-la
// tira o caderno na hora, mesmo com o cookie no navegador.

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
	notebookPath       = "/app/testes"
	notebookCookie     = "test_notebook"
	notebookSessionTTL = 24 * time.Hour
)

// testNotebookWebRoutes registra as páginas. Recebe o limite de leitura das
// páginas públicas: a entrada troca código, e código se adivinha por força.
func (s *Server) testNotebookWebRoutes(r chi.Router, read func(http.Handler) http.Handler) {
	r.With(read).Get(notebookPath+"/entrar", s.notebookSignIn)
	r.With(read).Get(notebookPath+"/sair", s.notebookSignOut)
	r.With(read).Get(notebookPath, s.notebookHome)
	r.With(read).Get(notebookPath+"/rodadas/{id}", s.notebookRunPage)
	r.With(read).Get(notebookPath+"/rodadas/{id}/relatorio", s.notebookRunReport)
	r.With(read).Post(notebookPath+"/rodadas", s.notebookCreateRun)
	r.With(read).Post(notebookPath+"/rodadas/{id}/marcar", s.notebookMark)
	r.With(read).Post(notebookPath+"/rodadas/{id}/fechar", s.notebookCloseRun)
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
		// Lax, e não Strict: quem abre o link do caderno pelo WhatsApp chega
		// por navegação de outro site e precisa levar o cookie. O POST de outro
		// site, que é o que o Lax não manda, ainda passa pelo `sameOrigin`.
		SameSite: http.SameSiteLaxMode,
	})
}

// notebookActor devolve quem está no caderno, já com a permissão conferida.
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
	if err != nil {
		s.notebookOutside(w)
		return nil, authz.Actor{}, false
	}
	ctx := context.WithValue(r.Context(), ctxUser, u)
	actor, err := s.authz.ActorFor(ctx, u)
	if err != nil || !actor.CanTest() {
		s.notebookPage(w, http.StatusForbidden, "notebook-message", notebookMessage{
			Title: "Sem a permissão Testes", Message: "Esta conta não tem a permissão Testes.",
			Detail: "Peça a quem administra o app para concedê-la.",
		})
		return nil, authz.Actor{}, false
	}
	return ctx, actor, true
}

func (s *Server) notebookOutside(w http.ResponseWriter) {
	s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
		Title: "Entre pelo app", Message: "O caderno de testes abre pelo app.",
		Detail: "No app, vá em Perfil → Caderno de testes. O link que ele abre vale por 60 segundos e uma vez só.",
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
	code := r.URL.Query().Get("codigo")
	sum := sha256.Sum256([]byte(code))
	userID, err := s.q.ConsumeTestSignInCode(r.Context(), sum[:])
	if code == "" || err != nil {
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			s.log.Error("código do caderno não trocou", "erro", err)
		}
		s.notebookPage(w, http.StatusUnauthorized, "notebook-message", notebookMessage{
			Title: "Link vencido", Message: "Este link já foi usado ou passou do prazo.",
			Detail: "Abra o caderno de novo pelo app: Perfil → Caderno de testes.",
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
		Title: "Você saiu", Message: "Você saiu do caderno de testes neste navegador.",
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
	// ganhar buraco calado, e quem não pode fazer marca "não consegui testar".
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
		"passed": "Aprovado", "failed": "Erro", "blocked": "Bloqueado",
		"case_issue": "Caso a revisar",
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
		return "a permissão " + roleLabel(role)
	}
	switch n {
	case "physical-device":
		return "um aparelho de verdade (não o simulador)"
	case "two-devices":
		return "dois aparelhos"
	case "second-account":
		return "uma segunda conta"
	case "push":
		return "as notificações ligadas"
	case "production":
		return "o app de produção"
	case "homolog":
		return "o ambiente de homologação"
	case "next-day":
		return "voltar no dia seguinte"
	case "set-up-first":
		return "preparar os dados antes (veja os passos)"
	}
	return n
}

func roleLabel(role string) string {
	switch role {
	case "admin":
		return "Administrar"
	case "publish":
		return "Publicar"
	case "tests":
		return "Testes"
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
		Title: "Caderno de testes", Name: userIn(ctx).Name, Runs: []testRunJSON{},
		Error: r.URL.Query().Get("erro"), Default: "Passada de " + monthName(time.Now()),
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
		"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho",
		"agosto", "setembro", "outubro", "novembro", "dezembro",
	}
	return fmt.Sprintf("%s de %d", months[t.Month()-1], t.Year())
}

func (s *Server) notebookCreateRun(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origem recusada", http.StatusForbidden)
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
		s.redirectSeeOther(w, r, notebookPath+"?erro="+url.QueryEscape(errorDetail(err)))
		return
	}
	s.redirectSeeOther(w, r, notebookPath+"/rodadas/"+run.Body.ID)
}

func (s *Server) notebookCloseRun(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origem recusada", http.StatusForbidden)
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
	s.redirectSeeOther(w, r, notebookPath+"/rodadas/"+id)
}

func (s *Server) notebookMark(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "origem recusada", http.StatusForbidden)
		return
	}
	// Até três fotos de 10 MB, com folga para o resto do formulário.
	r.Body = http.MaxBytesReader(w, r.Body, maxTestPhotos*media.MaxImageBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		http.Error(w, "formulário grande demais: até três fotos de 10 MB", http.StatusRequestEntityTooLarge)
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
	back := url.Values{"aba": {r.FormValue("feature")}, "plataforma": {in.Body.Platform}}
	if r.FormValue("retest") == "1" {
		back.Set("filtro", "retestar")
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
		back.Set("erro", errorDetail(err))
		back.Set("caso", in.Body.CaseID)
	} else {
		back.Set("salvo", in.Body.CaseID)
	}
	s.redirectSeeOther(w, r, notebookPath+"/rodadas/"+id+"?"+back.Encode()+"#"+in.Body.CaseID)
}

// uploadTestPhotos sobe os prints pelo mesmo `Storage` do resto do app: pede o
// presign e faz o PUT daqui. O tipo vem dos bytes, não do nome do arquivo.
func (s *Server) uploadTestPhotos(ctx context.Context, userID uuid.UUID, files []*multipart.FileHeader) ([]string, error) {
	if !s.mediaEnabled {
		return nil, errorf(http.StatusUnprocessableEntity, "media_unavailable", "o envio de fotos está indisponível agora; marque sem a foto")
	}
	if len(files) > maxTestPhotos {
		return nil, errorf(http.StatusUnprocessableEntity, "too_many_photos", "até três fotos por marca")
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
			return nil, errorf(http.StatusUnprocessableEntity, "photo_too_big", "cada foto vai até 10 MB")
		}
		kind := http.DetectContentType(data)
		if _, ok := media.ExtensionFor(kind); !ok || !strings.HasPrefix(kind, "image/") {
			return nil, errorf(http.StatusUnprocessableEntity, "invalid_photo", "a foto precisa ser JPEG, PNG ou parecida")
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
			return nil, fmt.Errorf("upload da foto respondeu %d", res.StatusCode)
		}
		urls = append(urls, up.PublicURL)
	}
	return urls, nil
}

// notebookCSP é a CSP das páginas públicas mais as imagens do armazenamento:
// o print do erro é a única coisa que o caderno busca de fora.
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
	return "não deu para salvar"
}

func isStatus(err error, status int) bool {
	var m *huma.ErrorModel
	return errors.As(err, &m) && m.Status == status
}

// runState junta o que as duas leituras da rodada (a página e o relatório)
// precisam: a rodada, as marcas com o "a retestar" já decidido, e o catálogo.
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
				Title: "Rodada não encontrada", Message: "Esta rodada não existe.",
			})
			return
		}
		s.notebookFailure(w, err)
		return
	}
	q := r.URL.Query()
	platform := q.Get("plataforma")
	if platformLabels[platform] == "" {
		platform = "ios"
	}
	feature := q.Get("aba")
	if !slices.ContainsFunc(st.catalog.Features, func(f testnotebook.Feature) bool { return f.Feature == feature }) {
		feature = st.catalog.Features[0].Feature
	}
	onlyRetest := q.Get("filtro") == "retestar"
	base := notebookPath + "/rodadas/" + id

	link := func(feature, platform string, retest bool) string {
		v := url.Values{"aba": {feature}, "plataforma": {platform}}
		if retest {
			v.Set("filtro", "retestar")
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
		s.log.Warn("caderno: veredito anterior", "err", err)
	}

	data := notebookRunData{
		Title: st.run.Body.Run.Name, Run: st.run.Body.Run, Closed: st.run.Body.Run.ClosedAt != nil,
		Platform: platform, PlatformLabel: platformLabels[platform], Feature: feature,
		OnlyRetest: onlyRetest, ToggleRetest: link(feature, platform, !onlyRetest),
		ReportURL: base + "/relatorio", PanelPlatforms: []string{"iPhone", "Android", "Web"},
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
				Technical: k.Audience == testnotebook.AudienceTechnical, Action: base + "/marcar",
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
					mv.Retest = "o caso mudou depois desta marca"
				case "touched":
					mv.Retest = "o app mudou aqui depois desta marca (" + strings.TrimSuffix(m.RetestBy, ".yaml") + ")"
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
			if q.Get("caso") == k.ID {
				cv.Error = q.Get("erro")
			}
			cv.Saved = q.Get("salvo") == k.ID && cv.Error == ""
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
	fmt.Fprintf(&b, "Aprovados %d · erros %d · bloqueados %d · casos a revisar %d\n",
		run.Passed, run.Failed, run.Blocked, run.CaseIssues)
	// "Casos a revisar" é o que se corrige no YAML de `backend/testnotebook/cases/`,
	// e não no app: vem por último, com o próprio título.
	for _, status := range []string{"failed", "blocked", "case_issue"} {
		heading := map[string]string{
			"failed": "Erros", "blocked": "Bloqueados",
			"case_issue": "Casos a revisar (o problema é o caso, não o app)",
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
				b.WriteString(" — a retestar")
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
	s.log.Error("página do caderno falhou", "erro", err)
	s.notebookPage(w, http.StatusInternalServerError, "notebook-message", notebookMessage{
		Title: "Algo deu errado", Message: "Não deu para abrir o caderno agora.", Detail: "Tente de novo em instantes.",
	})
}

func (s *Server) notebookPage(w http.ResponseWriter, status int, name string, data any) {
	var buf strings.Builder
	if err := notebookTemplates.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Error("não deu para desenhar o caderno", "pagina", name, "err", err)
		http.Error(w, "erro ao montar a página", http.StatusInternalServerError)
		return
	}
	setPublicPageHeaders(w, s.notebookCSP())
	w.WriteHeader(status)
	_, _ = w.Write([]byte(buf.String()))
}

// --- os gabaritos ---

// notebookStyle acrescenta à folha das páginas públicas o que o caderno tem a
// mais: a página é mais larga (o painel é uma tabela), e há abas e selos.
const notebookStyle = `
header, main, footer { max-width: 46rem; }
/* A cor da marca em texto e em fundo. Trocou a marca? Confira o contraste do texto:
   4,5:1 nos dois temas. O amarelo do "bloqueado" é sinal, e não marca. */
:root { --marca-texto: #1f5fbf; --marca-fundo: rgba(31,95,191,.12); --aviso: #b8860b; }
@media (prefers-color-scheme: dark) { :root { --marca-texto: #8ab8ff; --marca-fundo: rgba(138,184,255,.16); } }
a, header p { color: var(--marca-texto); }
/* A plataforma é uma escolha só, e pesa mais que as abas: controle segmentado escuro. */
nav.plataformas { display: flex; border: 1px solid var(--borda); border-radius: 10px; overflow: hidden;
                  margin: .4rem 0 1rem; }
nav.plataformas a { flex: 1; text-align: center; padding: .55rem .4rem; text-decoration: none;
                    color: var(--tinta); font-weight: 600; }
nav.plataformas a + a { border-left: 1px solid var(--borda); }
nav.plataformas a.atual { background: var(--tinta); color: var(--papel); }
/* As abas: discretas, e a atual só tingida. */
nav.abas { display: flex; flex-wrap: wrap; gap: .3rem; margin: .5rem 0 1rem; }
nav.abas a { padding: .25rem .6rem; border: 1px solid var(--borda); border-radius: 999px;
             text-decoration: none; font-size: .82rem; color: var(--fraco); }
nav.abas a.atual { background: var(--marca-fundo); border-color: var(--marca-texto);
                   color: var(--marca-texto); font-weight: 700; }
table.painel { border-collapse: collapse; width: 100%; font-size: .85rem; margin: .5rem 0 1rem; }
table.painel th, table.painel td { border-bottom: 1px solid var(--borda); padding: .3rem .4rem; text-align: left; }
table.painel td.n { text-align: center; white-space: nowrap; font-variant-numeric: tabular-nums; }
.caso { border: 1px solid var(--borda); border-radius: 12px; padding: .9rem 1rem; margin: 0 0 1rem; }
.caso h3 { font-size: 1rem; margin: 0 0 .4rem; }
.selo { display: inline-block; font-size: .75rem; font-weight: 700; padding: .1rem .45rem;
        border-radius: 999px; border: 1px solid var(--borda); margin-right: .3rem; }
.selo.passed { background: rgba(46,125,50,.15); border-color: #2e7d32; }
.selo.failed { background: rgba(170,51,51,.15); border-color: var(--erro); }
.selo.blocked { background: rgba(184,134,11,.15); border-color: var(--aviso); }
.selo.retestar { border-style: dashed; }
.selo.case_issue { background: transparent; border-style: dotted; }
details { margin: .4rem 0 .6rem; }
summary { cursor: pointer; font-weight: 600; }
ol { margin: .4rem 0 .6rem; padding-left: 1.3rem; }
/* O cartão diz a minha marca de longe: a faixa à esquerda e o selo no canto. */
.cabeca { display: flex; justify-content: space-between; align-items: flex-start; gap: .6rem; }
.cabeca .selo { margin: .1rem 0 0; white-space: nowrap; }
.selo.pendente { color: var(--fraco); }
.caso.st-passed { border-left: 6px solid #2e7d32; }
.caso.st-failed { border-left: 6px solid var(--erro); }
.caso.st-blocked { border-left: 6px solid var(--aviso); }
.caso.st-case_issue { border-left: 6px dotted var(--fraco); }
.caso { scroll-margin-top: 1rem; }
.caso.salvo { box-shadow: 0 0 0 3px rgba(46,125,50,.35); }
.caso.sem-permissao { border-style: dashed; }
.selo.sem-permissao { background: rgba(184,134,11,.15); border-color: var(--aviso); margin-right: .4rem; }
.aviso-permissao { font-size: .9rem; margin: 0 0 .5rem; }
.aviso-salvo { background: rgba(46,125,50,.12); border: 1px solid #2e7d32; border-radius: 8px;
               padding: .55rem .75rem; margin: .4rem 0 .6rem; font-size: .92rem; }
.progresso { display: flex; align-items: center; gap: .6rem; font-size: .9rem; color: var(--fraco); }
.progresso progress { flex: 0 0 7rem; accent-color: #2e7d32; }
/* As quatro respostas: duas grandes (funcionou, deu erro) e duas menores. Cada
   uma é o seu formulário, e as que pedem texto abrem antes de enviar. */
.acoes { display: flex; flex-wrap: wrap; gap: .5rem; margin: .7rem 0 0; }
.acoes form.direta { flex: 1 1 9rem; margin: 0; }
.acoes details.acao { flex: 1 1 9rem; margin: 0; }
/* Aberto um passo, os outros saem da frente: a tela fica só com o que se está
   respondendo, e tocar no título de novo cancela e devolve os botões. */
.acoes details.acao[open] { flex-basis: 100%; }
.acoes:has(details.acao[open]) > :not([open]) { display: none; }
.acoes details.acao[open] > summary::after { content: " · cancelar"; font-weight: 400; color: var(--fraco); }
.acoes details.a-menor { flex-basis: 40%; }
.acoes button, .acoes summary { width: 100%; box-sizing: border-box; border-radius: 10px; padding: .7rem .8rem;
                                font-weight: 700; font-size: .95rem; text-align: center; }
.acoes summary { list-style: none; border: 1.5px solid var(--borda); background: var(--papel); }
.acoes summary::-webkit-details-marker { display: none; }
.acoes .a-failed > summary { border-color: var(--erro); color: var(--erro); }
.acoes .a-menor > summary { font-weight: 500; font-size: .85rem; color: var(--fraco); padding: .5rem .6rem; }
.acoes details[open] > summary { background: var(--fundo); }
.acoes details form { padding: .7rem 0 0; }
.acoes .b-passed { background: #2e7d32; color: #fff; }
/* Vermelho fixo: o --erro do tema escuro é rosa claro, e o texto branco some nele. */
.acoes .b-failed { background: #b3261e; color: #fff; }
.acoes .b-neutro { background: var(--tinta); color: var(--papel); }
details.remarcar > summary { font-size: .88rem; color: var(--marca-texto); }
.marca-de { font-size: .85rem; margin: .2rem 0; }
.marca-de.anterior { color: #666; font-style: italic; }
.fotos { display: flex; gap: .4rem; flex-wrap: wrap; margin: .3rem 0; }
.fotos img { width: 5.5rem; height: 5.5rem; object-fit: cover; border-radius: 8px; border: 1px solid var(--borda); }
.linha { display: flex; justify-content: space-between; gap: 1rem; flex-wrap: wrap; align-items: baseline; }
`

const notebookTemplate = `
{{define "notebook-head"}}<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
<style>` + publicPageStyle + notebookStyle + `</style>
</head>
<body>
<header><p class="marca">Starter &middot; Caderno de testes</p></header>
<main>
{{end}}

{{define "notebook-foot"}}
</main>
<footer><p><a href="/app/testes">Rodadas</a> &middot; <a href="/app/testes/sair">Sair</a></p></footer>
</body>
</html>
{{end}}

{{define "notebook-message"}}{{template "notebook-head" .}}
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{if .Detail}}<p class="fraco">{{.Detail}}</p>{{end}}
{{template "notebook-foot" .}}{{end}}

{{define "notebook-home"}}{{template "notebook-head" .}}
<h1>Caderno de testes</h1>
<p class="fraco">Olá, {{.Name}}. Uma rodada é uma passada pelo app inteiro, com os builds que você está testando.</p>
{{if .Error}}<p class="erro">{{.Error}}</p>{{end}}
<h2>Rodadas</h2>
{{if not .Runs}}<p class="fraco">Nenhuma rodada ainda. Abra a primeira abaixo.</p>{{end}}
<ul>
{{range .Runs}}<li><a href="/app/testes/rodadas/{{.ID}}">{{.Name}}</a>
  {{if .ClosedAt}}<span class="selo">fechada</span>{{else}}<span class="selo passed">aberta</span>{{end}}
  <span class="fraco">{{.Passed}} aprovados &middot; {{.Failed}} erros &middot; {{.Blocked}} bloqueados{{if .CaseIssues}} &middot; {{.CaseIssues}} casos a revisar{{end}}</span></li>
{{end}}
</ul>
<h2>Abrir uma rodada</h2>
<form method="post" action="/app/testes/rodadas">
<label>Nome<input type="text" name="name" value="{{.Default}}" maxlength="120" required></label>
<label>Build do iPhone <span class="ajuda">No TestFlight, abaixo do nome do app. Ex.: 1.4 (42)</span>
  <input type="text" name="ios_build" maxlength="60"></label>
<label>Build do Android<input type="text" name="android_build" maxlength="60"></label>
<button type="submit">Abrir rodada</button>
</form>
{{template "notebook-foot" .}}{{end}}

{{define "mark-fields"}}<input type="hidden" name="case" value="{{.ID}}">
      <input type="hidden" name="platform" value="{{.Platform}}">
      <input type="hidden" name="feature" value="{{.Feature}}">{{if .Retest}}
      <input type="hidden" name="retest" value="1">{{end}}{{end}}

{{define "notebook-run"}}{{template "notebook-head" .}}
<div class="linha">
  <h1>{{.Run.Name}}</h1>
  {{if .Closed}}<span class="selo">fechada &mdash; só leitura</span>{{end}}
</div>
<p class="fraco">
  {{if .Run.IosBuild}}iPhone {{.Run.IosBuild}} &middot; {{end}}{{if .Run.AndroidBuild}}Android {{.Run.AndroidBuild}} &middot; {{end}}
  {{.Run.Passed}} aprovados &middot; {{.Run.Failed}} erros &middot; {{.Run.Blocked}} bloqueados
  {{if .Run.CaseIssues}}&middot; {{.Run.CaseIssues}} casos a revisar {{end}}&middot; <a href="{{.ReportURL}}">relatório</a>
</p>

<p><strong>Estou testando no:</strong></p>
<nav class="plataformas">{{range .Platforms}}<a href="{{.URL}}"{{if .Current}} class="atual"{{end}}>{{.Label}}</a>{{end}}</nav>

<details>
<summary>Painel: cada aba em cada plataforma</summary>
<table class="painel">
<tr><th>Aba</th>{{range $.PanelPlatforms}}<th>{{.}}</th>{{end}}</tr>
{{range .Features}}<tr><td><a href="{{.URL}}">{{.Title}}</a></td>
{{range .Cells}}<td class="n">{{if .Applies}}{{.Passed}}/{{.Total}}{{if .Failed}} &middot; <strong>{{.Failed}} erro</strong>{{end}}{{if .Blocked}} &middot; {{.Blocked}} bloq.{{end}}{{if .Retest}} &middot; {{.Retest}} a retestar{{end}}{{if .CaseIssues}} &middot; {{.CaseIssues}} a revisar{{end}}{{else}}&mdash;{{end}}</td>{{end}}
</tr>{{end}}
</table>
</details>

<nav class="abas">{{range .Features}}<a href="{{.URL}}"{{if .Current}} class="atual"{{end}}>{{.Title}}</a>{{end}}</nav>

<div class="linha">
  <h2>{{.FeatureTitle}} &middot; {{.PlatformLabel}}</h2>
  <a href="{{.ToggleRetest}}">{{if .OnlyRetest}}mostrar todos{{else}}só os a retestar{{end}}</a>
</div>
{{if not .Cases}}<p class="fraco">{{if .OnlyRetest}}Nada a retestar nesta aba.{{else}}Nenhum caso desta aba se testa nesta plataforma.{{end}}</p>{{end}}

{{if .CaseCount}}<p class="progresso"><progress value="{{.MarkedByMe}}" max="{{.CaseCount}}"></progress>
  <span>Você marcou <strong>{{.MarkedByMe}} de {{.CaseCount}}</strong> casos desta aba.</span></p>{{end}}

{{range .Cases}}
<section class="caso{{if .MyStatus}} st-{{.MyStatus}}{{end}}{{if .Saved}} salvo{{end}}{{if .Missing}} sem-permissao{{end}}" id="{{.ID}}">
  <div class="cabeca">
    <h3>{{.Title}}</h3>
    {{if .MyStatus}}<span class="selo {{.MyStatus}}">{{.MyStatusLabel}}</span>{{else}}<span class="selo pendente">a testar</span>{{end}}
  </div>
  {{if .Missing}}<p class="aviso-permissao"><span class="selo sem-permissao">sem permissão</span>Sua conta não tem a permissão {{range $i, $n := .Missing}}{{if $i}} nem {{end}}<strong>{{$n}}</strong>{{end}}. Peça a quem administra, use outra conta ou marque "não consegui testar".</p>{{end}}
  {{if .Saved}}<p class="aviso-salvo" role="status">&#10003; Marca salva: <strong>{{.MyStatusLabel}}</strong>. Pode seguir para o próximo caso.</p>{{end}}
  {{range .Previous}}<p class="marca-de anterior"><span class="selo {{.Status}}">{{.StatusLabel}}</span>sua marca antes, em &ldquo;{{.RunName}}&rdquo;{{if .Comment}}: {{.Comment}}{{end}}</p>
  {{end}}{{range .Marks}}<p class="marca-de"><span class="selo {{.Status}}">{{.StatusLabel}}</span>{{if .Mine}}você{{else}}{{.Tester}}{{end}}{{if .Comment}}: {{.Comment}}{{end}}{{if .Retest}} <span class="selo retestar">a retestar: {{.Retest}}</span>{{end}}</p>
  {{if .Photos}}<p class="fotos">{{range .Photos}}<a href="{{.}}" rel="noreferrer"><img src="{{.}}" alt="print do erro"></a>{{end}}</p>{{end}}{{end}}
  <details{{if not .MyStatus}} open{{end}}>
    <summary>Como testar</summary>
    {{if .Needs}}<p class="fraco">Você vai precisar de: {{range $i, $n := .Needs}}{{if $i}}, {{end}}{{$n}}{{end}}.</p>{{end}}
    {{if .Technical}}<p class="fraco">Este caso é técnico; se algum passo não fizer sentido, marque "não consegui testar" e conte o porquê.</p>{{end}}
    <ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol>
    <p><strong>O que deve acontecer:</strong> {{.Expected}}</p>
  </details>
  {{if not $.Closed}}
  {{/* Marcado, os botões se recolhem: o caso já tem resposta, e mudar é a exceção. */}}
  {{if .MyStatus}}<details class="remarcar"{{if .Error}} open{{end}}><summary>Mudar a minha marca</summary>{{end}}
  {{if .Error}}<p class="erro">{{.Error}}</p>{{end}}
  <div class="acoes">
    <form method="post" action="{{.Action}}" class="direta">{{template "mark-fields" .}}
      <input type="hidden" name="status" value="passed">
      <button type="submit" class="b-passed">&#10003; Funcionou</button>
    </form>
    {{/* O erro é em dois passos: abrir, contar o que aconteceu (e anexar o
         print) e só então enviar. É a confirmação, e é o que faz o print ir
         junto com o primeiro envio — que é o que vira PR no conserto automático. */}}
    <details class="acao a-failed"{{if and .Error (eq .MyStatus "")}} open{{end}}><summary>&#10007; Deu erro</summary>
      <form method="post" action="{{.Action}}" enctype="multipart/form-data">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="failed">
        <label>O que aconteceu? <span class="ajuda">Conte o que você viu e o que esperava.</span>
          <textarea name="comment" maxlength="2000" required>{{if eq .MyStatus "failed"}}{{.MyComment}}{{end}}</textarea></label>
        <label>Prints da tela <span class="ajuda">Opcional, até três. Anexe agora: o print vai junto com o erro.</span>
          <input type="file" name="photos" accept="image/*" multiple></label>
        <button type="submit" class="b-failed">Enviar o erro</button>
      </form>
    </details>
    <details class="acao a-menor"><summary>Não consegui testar</summary>
      <form method="post" action="{{.Action}}">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="blocked">
        <label>Por quê? <span class="ajuda">Opcional: faltou aparelho, conta, permissão…</span>
          <textarea name="comment" maxlength="2000">{{if eq .MyStatus "blocked"}}{{.MyComment}}{{end}}</textarea></label>
        <button type="submit" class="b-neutro">Marcar como bloqueado</button>
      </form>
    </details>
    <details class="acao a-menor"><summary>O caso está errado</summary>
      <form method="post" action="{{.Action}}">{{template "mark-fields" .}}
        <input type="hidden" name="status" value="case_issue">
        <label>O que está errado no caso? <span class="ajuda">O passo que não existe, o resultado que não bate com o app, ou por que não faz sentido.</span>
          <textarea name="comment" maxlength="2000" required>{{if eq .MyStatus "case_issue"}}{{.MyComment}}{{end}}</textarea></label>
        <button type="submit" class="b-neutro">Enviar para revisão</button>
      </form>
    </details>
  </div>
  {{if .MyStatus}}</details>{{end}}
  {{end}}
</section>
{{end}}

{{if not .Closed}}
<form method="post" action="/app/testes/rodadas/{{.Run.ID}}/fechar" class="enxuto botoes">
  <button type="submit">Fechar a rodada</button>
</form>
{{end}}
{{template "notebook-foot" .}}{{end}}
`

var notebookTemplates = template.Must(template.New("notebook").Parse(notebookTemplate))
