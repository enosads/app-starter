package api

// O caderno de testes (ADR 03). Os casos são YAML embutido
// (backend/testnotebook); o banco guarda as rodadas, as marcas e a chegada das
// declarações de reteste. Tudo aqui exige a permissão **Testes**:
// nem a leitura do catálogo é pública, porque o caderno descreve o app por
// dentro, conta de teste e caminho de permissão incluídos.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/enosads/app-starter/backend/internal/authz"
	"github.com/enosads/app-starter/backend/internal/db/sqlc"
	"github.com/enosads/app-starter/backend/internal/media"
	"github.com/enosads/app-starter/backend/testnotebook"
)

// testSignInCodeTTL é a vida do código que leva do app ao site (ADR 03):
// curto o bastante para um print do link no grupo não servir a ninguém.
const testSignInCodeTTL = 60 * time.Second

// notebookCatalog carrega o catálogo uma vez. O `TestCatalogIsValid` garante
// que ele se lê; um erro aqui é binário quebrado, e a rota responde 500.
var notebookCatalog = sync.OnceValues(testnotebook.Load)

func (s *Server) requireTests(ctx context.Context) (authz.Actor, error) {
	actor, err := s.actorFrom(ctx)
	if err != nil {
		return actor, businessError(s.log, err)
	}
	if !actor.CanTest() {
		return actor, errorf(http.StatusForbidden, "forbidden",
			"você não tem permissão para o caderno de testes")
	}
	return actor, nil
}

func (s *Server) catalog() (testnotebook.Catalog, error) {
	c, err := notebookCatalog()
	if err != nil {
		s.log.Error("catálogo do caderno não carregou", "erro", err)
		return c, errorf(http.StatusInternalServerError, "internal", "catálogo indisponível")
	}
	return c, nil
}

// RecordTestDeclarations grava a primeira vez que este banco viu cada
// declaração de `touched/` embutida no binário. Roda na subida: como o deploy
// sai do merge, a hora gravada é a hora em que a mudança chegou, e marca
// anterior a ela num caso declarado vira "a retestar". Falhar aqui não derruba
// o servidor — o caderno só deixa de saber o que retestar.
func (s *Server) RecordTestDeclarations(ctx context.Context) error {
	ds, err := testnotebook.Declarations()
	if err != nil {
		return err
	}
	for _, d := range ds {
		if err := s.q.RecordTouchedSeen(ctx, sqlc.RecordTouchedSeenParams{File: d.File, Cases: d.Cases}); err != nil {
			return err
		}
	}
	return nil
}

// --- o catálogo ---

type notebookCaseJSON struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Platforms    []string `json:"platforms"`
	Audience     string   `json:"audience"`
	Needs        []string `json:"needs"`
	Requirements []string `json:"requirements"`
	Pending      []string `json:"pending"`
	Steps        []string `json:"steps"`
	Expected     string   `json:"expected"`
	Hash         string   `json:"hash" doc:"Hash do texto do caso. A marca guarda o desta hora; se mudar, a marca pede reteste"`
}

type notebookFeatureJSON struct {
	Feature string             `json:"feature"`
	Title   string             `json:"title"`
	Cases   []notebookCaseJSON `json:"cases"`
}

type notebookCatalogOutput struct {
	Body struct {
		Features []notebookFeatureJSON `json:"features"`
	}
}

func (s *Server) getTestCatalog(ctx context.Context, _ *struct{}) (*notebookCatalogOutput, error) {
	if _, err := s.requireTests(ctx); err != nil {
		return nil, err
	}
	c, err := s.catalog()
	if err != nil {
		return nil, err
	}
	out := &notebookCatalogOutput{}
	out.Body.Features = []notebookFeatureJSON{}
	for _, f := range c.Features {
		fj := notebookFeatureJSON{Feature: f.Feature, Title: f.Title, Cases: []notebookCaseJSON{}}
		for _, k := range f.Cases {
			platforms := make([]string, 0, len(k.Platforms))
			for _, p := range k.Platforms {
				platforms = append(platforms, string(p))
			}
			fj.Cases = append(fj.Cases, notebookCaseJSON{
				ID: k.ID, Title: k.Title, Platforms: platforms, Audience: string(k.Audience),
				Needs: nonNil(k.Needs), Requirements: nonNil(k.Requirements), Pending: nonNil(k.Pending),
				Steps: nonNil(k.Steps), Expected: k.Expected, Hash: k.TextHash(),
			})
		}
		out.Body.Features = append(out.Body.Features, fj)
	}
	return out, nil
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

// --- as rodadas ---

type testRunJSON struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	IosBuild     string     `json:"ios_build"`
	AndroidBuild string     `json:"android_build"`
	OpenedAt     time.Time  `json:"opened_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty" doc:"Ausente enquanto a rodada está aberta. Rodada fechada é só leitura"`
	Passed       int32      `json:"passed"`
	Failed       int32      `json:"failed"`
	Blocked      int32      `json:"blocked"`
	CaseIssues   int32      `json:"case_issues" doc:"Marcas de 'o caso está errado': o problema é o texto do caso, não o app"`
}

func testRunRowJSON(r sqlc.TestRun) testRunJSON {
	return testRunJSON{
		ID: r.ID.String(), Name: r.Name, IosBuild: r.IosBuild, AndroidBuild: r.AndroidBuild,
		OpenedAt: r.OpenedAt, ClosedAt: r.ClosedAt,
	}
}

type testRunListOutput struct {
	Body struct {
		Runs []testRunJSON `json:"runs"`
	}
}

func (s *Server) listTestRuns(ctx context.Context, _ *struct{}) (*testRunListOutput, error) {
	if _, err := s.requireTests(ctx); err != nil {
		return nil, err
	}
	rows, err := s.q.ListTestRuns(ctx)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	out := &testRunListOutput{}
	out.Body.Runs = []testRunJSON{}
	for _, r := range rows {
		j := testRunRowJSON(sqlc.TestRun{
			ID: r.ID, Name: r.Name, IosBuild: r.IosBuild, AndroidBuild: r.AndroidBuild,
			OpenedAt: r.OpenedAt, ClosedAt: r.ClosedAt,
		})
		j.Passed, j.Failed, j.Blocked, j.CaseIssues = r.Passed, r.Failed, r.Blocked, r.CaseIssues
		out.Body.Runs = append(out.Body.Runs, j)
	}
	return out, nil
}

type createTestRunInput struct {
	Body struct {
		Name         string `json:"name" doc:"Ex.: \"Passada de dezembro\". De 1 a 120 caracteres"`
		IosBuild     string `json:"ios_build,omitempty" doc:"O build do TestFlight testado, ex.: \"1.4 (42)\""`
		AndroidBuild string `json:"android_build,omitempty"`
	}
}

type testRunOutput struct {
	Body testRunJSON
}

func (s *Server) createTestRun(ctx context.Context, in *createTestRunInput) (*testRunOutput, error) {
	actor, err := s.requireTests(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Body.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, errorf(http.StatusUnprocessableEntity, "validation", "o nome da rodada vai de 1 a 120 caracteres")
	}
	ios, android := strings.TrimSpace(in.Body.IosBuild), strings.TrimSpace(in.Body.AndroidBuild)
	if utf8.RuneCountInString(ios) > 60 || utf8.RuneCountInString(android) > 60 {
		return nil, errorf(http.StatusUnprocessableEntity, "validation", "o build vai até 60 caracteres")
	}
	opener := actor.UserID
	r, err := s.q.CreateTestRun(ctx, sqlc.CreateTestRunParams{
		Name: name, IosBuild: ios, AndroidBuild: android, OpenedBy: &opener,
	})
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &testRunOutput{Body: testRunRowJSON(r)}, nil
}

type testRunIDInput struct {
	ID string `path:"id"`
}

func (s *Server) closeTestRun(ctx context.Context, in *testRunIDInput) (*testRunOutput, error) {
	actor, err := s.requireTests(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, errorf(http.StatusNotFound, "not_found", "não encontrado")
	}
	closer := actor.UserID
	r, err := s.q.CloseTestRun(ctx, sqlc.CloseTestRunParams{ID: id, ClosedBy: &closer})
	if errors.Is(err, pgx.ErrNoRows) {
		// Não fechou: ou não existe, ou já estava fechada. As duas se separam
		// pela leitura, porque "já fechada" a tela resolve recarregando.
		if _, gerr := s.q.GetTestRun(ctx, id); gerr == nil {
			return nil, errorf(http.StatusConflict, "run_closed", "esta rodada já foi fechada")
		}
		return nil, errorf(http.StatusNotFound, "not_found", "não encontrado")
	}
	if err != nil {
		return nil, businessError(s.log, err)
	}
	return &testRunOutput{Body: testRunRowJSON(r)}, nil
}

// --- as marcas ---

type testResultJSON struct {
	CaseID     string    `json:"case_id"`
	Platform   string    `json:"platform"`
	TesterID   string    `json:"tester_id"`
	TesterName string    `json:"tester_name"`
	Status     string    `json:"status" enum:"passed,failed,blocked,case_issue"`
	Comment    string    `json:"comment"`
	MarkedAt   time.Time `json:"marked_at"`
	Retest     string    `json:"retest,omitempty" enum:"changed,touched" doc:"Presente quando a marca não vale mais: 'changed' é o texto do caso que mudou depois dela; 'touched' é uma mudança que chegou depois dela e declarou o caso"`
	RetestBy   string    `json:"retest_by,omitempty" doc:"Com 'touched': o arquivo de backend/testnotebook/touched/ que pediu o reteste"`
	PhotoURLs  []string  `json:"photo_urls" doc:"Os prints da marca, até três"`
}

type testRunDetailOutput struct {
	Body struct {
		Run     testRunJSON      `json:"run"`
		Results []testResultJSON `json:"results"`
	}
}

func (s *Server) getTestRun(ctx context.Context, in *testRunIDInput) (*testRunDetailOutput, error) {
	if _, err := s.requireTests(ctx); err != nil {
		return nil, err
	}
	c, err := s.catalog()
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, errorf(http.StatusNotFound, "not_found", "não encontrado")
	}
	r, err := s.q.GetTestRun(ctx, id)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	marks, err := s.q.ListTestResults(ctx, id)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	seen, err := s.q.ListTouchedSeen(ctx)
	if err != nil {
		return nil, businessError(s.log, err)
	}
	arrivals := make([]testnotebook.Arrival, 0, len(seen))
	for _, t := range seen {
		arrivals = append(arrivals, testnotebook.Arrival{File: t.File, Cases: t.Cases, SeenAt: t.FirstSeenAt})
	}

	out := &testRunDetailOutput{}
	out.Body.Run = testRunRowJSON(r)
	out.Body.Results = []testResultJSON{}
	for _, m := range marks {
		reason, by := c.RetestFor(testnotebook.Mark{CaseID: m.CaseID, Hash: m.CaseHash, MarkedAt: m.MarkedAt}, arrivals)
		out.Body.Results = append(out.Body.Results, testResultJSON{
			CaseID: m.CaseID, Platform: m.Platform, TesterID: m.TesterID.String(), TesterName: m.TesterName,
			Status: m.Status, Comment: m.Comment, MarkedAt: m.MarkedAt, Retest: string(reason), RetestBy: by,
			PhotoURLs: nonNil(m.PhotoUrls),
		})
		switch m.Status {
		case "passed":
			out.Body.Run.Passed++
		case "failed":
			out.Body.Run.Failed++
		case "blocked":
			out.Body.Run.Blocked++
		case "case_issue":
			out.Body.Run.CaseIssues++
		}
	}
	return out, nil
}

type markTestResultInput struct {
	ID   string `path:"id"`
	Body struct {
		CaseID   string `json:"case_id" doc:"O id do caso no catálogo, ex.: \"notes.publish\""`
		Platform string `json:"platform" enum:"ios,android,web" doc:"Precisa ser uma das plataformas do caso"`
		Status   string `json:"status" enum:"passed,failed,blocked,case_issue"`
		Comment  string `json:"comment,omitempty" doc:"Obrigatório no erro e no caso errado: é ele que diz o que se esperava, ou o que está errado no caso. Até 2000 caracteres"`
		// Ponteiro para separar "não mexi nas fotos" de "tirei todas".
		PhotoKeys *[]string `json:"photo_keys,omitempty" doc:"Chaves do presign com purpose 'tests', até três. Ausente mantém as fotos da marca anterior; lista vazia tira todas"`
	}
}

type testResultOutput struct {
	Body testResultJSON
}

func (s *Server) markTestResult(ctx context.Context, in *markTestResultInput) (*testResultOutput, error) {
	actor, err := s.requireTests(ctx)
	if err != nil {
		return nil, err
	}
	var photos []string
	if in.Body.PhotoKeys != nil {
		if len(*in.Body.PhotoKeys) > maxTestPhotos {
			return nil, errorf(http.StatusUnprocessableEntity, "too_many_photos", "até três fotos por marca")
		}
		photos = []string{}
		for _, signed := range *in.Body.PhotoKeys {
			key, err := s.media.VerifyKey(signed, actor.UserID)
			if err != nil || !strings.HasPrefix(key, media.PrefixTests+"/") {
				return nil, errorf(http.StatusUnprocessableEntity, "invalid_photo", "foto inválida ou vencida; envie de novo")
			}
			photos = append(photos, s.media.PublicURL(key))
		}
	}
	return s.recordTestMark(ctx, actor, in, photos)
}

// maxTestPhotos é o limite da marca; o banco também o cobra (0002).
const maxTestPhotos = 3

// recordTestMark é a marca, venha da API ou da página. `photos` nulo mantém as
// fotos da marca anterior.
func (s *Server) recordTestMark(ctx context.Context, actor authz.Actor, in *markTestResultInput, photos []string) (*testResultOutput, error) {
	c, err := s.catalog()
	if err != nil {
		return nil, err
	}
	runID, err := uuid.Parse(in.ID)
	if err != nil {
		return nil, errorf(http.StatusNotFound, "not_found", "não encontrado")
	}
	k, ok := c.Case(in.Body.CaseID)
	if !ok {
		return nil, errorf(http.StatusUnprocessableEntity, "unknown_case", "este caso não existe no catálogo")
	}
	platformOK := false
	for _, p := range k.Platforms {
		platformOK = platformOK || string(p) == in.Body.Platform
	}
	if !platformOK {
		return nil, errorf(http.StatusUnprocessableEntity, "wrong_platform", "este caso não se testa nessa plataforma")
	}
	comment := strings.TrimSpace(in.Body.Comment)
	if in.Body.Status == "failed" && comment == "" {
		return nil, errorf(http.StatusUnprocessableEntity, "comment_required",
			"conte o que aconteceu e o que você esperava")
	}
	if in.Body.Status == "case_issue" && comment == "" {
		return nil, errorf(http.StatusUnprocessableEntity, "comment_required",
			"conte o que está errado no caso: o passo, o resultado esperado, ou por que não faz sentido")
	}
	if utf8.RuneCountInString(comment) > 2000 {
		return nil, errorf(http.StatusUnprocessableEntity, "validation", "o comentário vai até 2000 caracteres")
	}
	m, err := s.q.UpsertTestResult(ctx, sqlc.UpsertTestResultParams{
		RunID: runID, CaseID: k.ID, Platform: in.Body.Platform, TesterID: actor.UserID,
		Status: in.Body.Status, Comment: comment, CaseHash: k.TextHash(), PhotoUrls: photos,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, gerr := s.q.GetTestRun(ctx, runID); gerr == nil {
			return nil, errorf(http.StatusConflict, "run_closed", "esta rodada já foi fechada")
		}
		return nil, errorf(http.StatusNotFound, "not_found", "não encontrado")
	}
	if err != nil {
		return nil, businessError(s.log, err)
	}
	// Só a **passagem** para erro avisa: remarcar o mesmo erro com um
	// comentário melhor não manda outro aviso.
	if m.Status == "failed" && m.PreviousStatus != "failed" {
		s.notifyTestFailure(ctx, runID, k, m.Platform, m.Comment, userIn(ctx).Name, actor.UserID)
	}
	return &testResultOutput{Body: testResultJSON{
		CaseID: m.CaseID, Platform: m.Platform, TesterID: m.TesterID.String(), TesterName: userIn(ctx).Name,
		Status: m.Status, Comment: m.Comment, MarkedAt: m.MarkedAt, PhotoURLs: nonNil(m.PhotoUrls),
	}}, nil
}

// notifyTestFailure avisa por e-mail quem abriu a rodada. Com push no app, é
// aqui que ele entra, antes do e-mail.
// Quem marca o erro na própria rodada não é avisado do que acabou de fazer.
//
// Sem deep link: o caderno abre por um código de 60 segundos que só o app
// gera, e um link guardado na notificação venceria antes de alguém tocar.
func (s *Server) notifyTestFailure(ctx context.Context, runID uuid.UUID, k testnotebook.Case,
	platform, comment, tester string, testerID uuid.UUID,
) {
	if !s.mailEnabled {
		return
	}
	run, err := s.q.GetTestRun(ctx, runID)
	if err != nil || run.OpenedBy == nil || *run.OpenedBy == testerID {
		return
	}
	feature := strings.SplitN(k.ID, ".", 2)[0]
	title := "Erro no caderno: " + k.Title
	opener, err := s.q.GetUserByID(ctx, *run.OpenedBy)
	if err != nil {
		return
	}
	link := s.publicBaseURL + notebookPath + "/rodadas/" + runID.String() + "?aba=" + feature + "&plataforma=" + platform + "#" + k.ID
	text := fmt.Sprintf("%s marcou erro na rodada \"%s\".\n\nCaso: %s (%s)\nPlataforma: %s\nComentário: %s\n\n"+
		"Abra o caderno pelo app (Perfil → Caderno de testes) e depois este link:\n%s\n",
		tester, run.Name, k.Title, k.ID, platformName(platform), comment, link)
	// Fora da requisição: o Resend lento não pode segurar a marca de quem testa.
	go func(ctx context.Context) {
		if err := s.mailer.Send(ctx, opener.Email, title, text); err != nil {
			s.log.Warn("e-mail do erro no caderno não saiu", "erro", err)
		}
	}(context.WithoutCancel(ctx))
}

func platformName(p string) string {
	switch p {
	case "ios":
		return "iPhone"
	case "android":
		return "Android"
	}
	return "site"
}

// --- o código de entrada ---

type testSignInCodeOutput struct {
	Body struct {
		Code      string    `json:"code" doc:"Vale uma vez, por 60 segundos. O app abre /app/testes/entrar?codigo=… com ele"`
		ExpiresAt time.Time `json:"expires_at"`
	}
}

// createTestSignInCode é a ponta do app na entrada do caderno (ADR 03).
// Guarda-se o hash: um dump do banco não traz código que ainda valha. A troca
// pelo cookie é do `notebookSignIn`.
func (s *Server) createTestSignInCode(ctx context.Context, _ *struct{}) (*testSignInCodeOutput, error) {
	actor, err := s.requireTests(ctx)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, businessError(s.log, err)
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(code))
	expires := time.Now().Add(testSignInCodeTTL)
	// Os códigos velhos da pessoa saem a cada pedido novo: sem worker de
	// limpeza, a tabela não cresce além de um punhado por testador.
	if err := s.q.DeleteExpiredTestSignInCodes(ctx, actor.UserID); err != nil {
		return nil, businessError(s.log, err)
	}
	if err := s.q.CreateTestSignInCode(ctx, sqlc.CreateTestSignInCodeParams{
		CodeHash: sum[:], UserID: actor.UserID, ExpiresAt: expires,
	}); err != nil {
		return nil, businessError(s.log, err)
	}
	out := &testSignInCodeOutput{}
	out.Body.Code, out.Body.ExpiresAt = code, expires
	return out, nil
}
