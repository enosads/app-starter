package testnotebook

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func trackedFiles(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", "../..", "ls-files").Output()
	if err != nil {
		t.Skipf("sem git para listar os arquivos: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// Todo glob de toda aba casa com algum arquivo de verdade. Glob que não casa
// com nada é aba que nunca se acusa — renomear ou mover o código o deixa
// assim, mudo, se este teste não existir.
func TestEveryPathGlobMatchesSomething(t *testing.T) {
	files := trackedFiles(t)
	for _, f := range load(t).Features {
		for _, g := range f.Paths {
			re, err := globRegexp(g)
			if err != nil {
				t.Errorf("%s: %q: %v", f.Feature, g, err)
				continue
			}
			if !slices.ContainsFunc(files, re.MatchString) {
				t.Errorf("%s: o glob %q não casa com arquivo nenhum", f.Feature, g)
			}
		}
	}
}

func TestGlobSemantics(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"ios/App/Sources/Features/Notes/**", "ios/App/Sources/Features/Notes/Detail/NoteView.swift", true},
		{"ios/App/Sources/Features/Notes/**", "ios/App/Sources/Features/NotesX/A.swift", false},
		{"backend/internal/api/event_registration*.go", "backend/internal/api/event_registrations.go", true},
		{"backend/internal/api/event_registration*.go", "backend/internal/api/x/event_registration.go", false},
		{"**/Theme.kt", "android/ui/Theme.kt", true},
		{"**/Theme.kt", "Theme.kt", true},
		{"backend/internal/api/notes.go", "backend/internal/api/store_test.go", false},
		{"a?.go", "ab.go", true},
	}
	for _, c := range cases {
		re, err := globRegexp(c.glob)
		if err != nil {
			t.Fatal(err)
		}
		if got := re.MatchString(c.path); got != c.want {
			t.Errorf("%q contra %q: %v, devia ser %v", c.glob, c.path, got, c.want)
		}
	}
}

func TestFeaturesTouching(t *testing.T) {
	c := load(t)
	got := c.FeaturesTouching([]string{
		"backend/internal/api/notes.go",
		"backend/internal/auth/service.go",
		"backend/testnotebook/cases/operations.yaml", // o YAML da aba não conta: é o ChangedCases
		"README.md",
	})
	if !slices.Equal(got, []string{"account", "notes"}) {
		t.Fatalf("got %v", got)
	}
	if got := c.FeaturesTouching([]string{"docs/03-roadmap.md"}); len(got) != 0 {
		t.Fatalf("doc solto não toca aba nenhuma, e tocou %v", got)
	}
}

func TestResolve(t *testing.T) {
	c := load(t)
	got, err := c.Resolve([]string{"notes.publish", "operations.*", "notes.publish"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, k := range got {
		ids = append(ids, k.ID)
	}
	if !slices.Equal(ids, []string{
		"notes.publish", "operations.notebook-sign-in",
		"operations.feature-flag", "operations.readyz",
	}) {
		t.Fatalf("got %v", ids)
	}
	// A sabotagem: id digitado errado e aba que não existe reprovam.
	for _, bad := range []string{"notes.publsh", "shop.*"} {
		if _, err := c.Resolve([]string{bad}); err == nil {
			t.Errorf("%s passou, e devia reprovar", bad)
		}
	}
}

func TestParseTouched(t *testing.T) {
	if _, err := ParseTouched([]byte("cases: [notes.*]\nnote: A lista mudou.\n")); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"vazio":            "note: nada\n",
		"chave errada":     "case: [notes.*]\n",
		"lista sem nenhum": "cases: []\n",
	} {
		if _, err := ParseTouched([]byte(raw)); err == nil {
			t.Errorf("%s passou, e devia reprovar", name)
		}
	}
}

// As declarações versionadas continuam válidas: caso renomeado no catálogo
// tem de levar junto as declarações que o citam.
func TestTouchedDeclarationsAreValid(t *testing.T) {
	c := load(t)
	files, err := filepath.Glob(filepath.Join("touched", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d, err := ParseTouched(raw)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if _, err := c.Resolve(d.Cases); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// Caso novo ou de texto mudado pede reteste; mexer só em requirements
// ou nos paths da aba não pede.
func TestChangedCases(t *testing.T) {
	base := load(t)
	head := load(t)
	if got := head.ChangedCases(base); len(got) != 0 {
		t.Fatalf("catálogo igual e %d casos mudados", len(got))
	}
	notes := &head.Features[slices.IndexFunc(head.Features, func(f Feature) bool { return f.Feature == "notes" })]
	notes.Paths = append(notes.Paths, "outro/**")
	notes.Cases[0].Requirements = nil
	if got := head.ChangedCases(base); len(got) != 0 {
		t.Fatalf("só metadado mudou, e %d casos pedem reteste", len(got))
	}
	notes.Cases[1].Steps = append(notes.Cases[1].Steps, "Mais um passo.")
	notes.Cases = append(notes.Cases, Case{ID: "notes.brand-new", Title: "Novo"})
	got := head.ChangedCases(base)
	var ids []string
	for _, k := range got {
		ids = append(ids, k.ID)
	}
	if !slices.Equal(ids, []string{notes.Cases[1].ID, "notes.brand-new"}) {
		t.Fatalf("got %v", ids)
	}
	// Um item que troca de campo muda o hash.
	a := Case{Needs: []string{"push"}, Steps: []string{"x"}}
	b := Case{Steps: []string{"push", "x"}}
	if a.TextHash() == b.TextHash() {
		t.Fatal("item trocado de campo deu o mesmo hash")
	}
}

func TestRetestFor(t *testing.T) {
	c := load(t)
	k, _ := c.Case("notes.publish")
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	mark := Mark{CaseID: k.ID, Hash: k.TextHash(), MarkedAt: t0}

	if r, _ := c.RetestFor(mark, nil); r != RetestNone {
		t.Fatalf("marca fresca pede reteste: %q", r)
	}
	old := mark
	old.Hash = "outro-texto"
	if r, _ := c.RetestFor(old, nil); r != RetestChanged {
		t.Fatalf("texto mudado devia ser changed, e é %q", r)
	}
	before := []Arrival{{File: "a.yaml", Cases: []string{k.ID}, SeenAt: t0.Add(-time.Hour)}}
	if r, _ := c.RetestFor(mark, before); r != RetestNone {
		t.Fatalf("declaração anterior à marca pede reteste: %q", r)
	}
	after := []Arrival{
		{File: "outra.yaml", Cases: []string{"account.*"}, SeenAt: t0.Add(time.Hour)},
		{File: "avisos.yaml", Cases: []string{"notes.*"}, SeenAt: t0.Add(time.Hour)},
	}
	if r, f := c.RetestFor(mark, after); r != RetestTouched || f != "avisos.yaml" {
		t.Fatalf("declaração da aba depois da marca: %q %q", r, f)
	}
	if r, _ := c.RetestFor(Mark{CaseID: "notes.sumiu"}, after); r != RetestNone {
		t.Fatalf("caso que saiu do catálogo não tem o que retestar: %q", r)
	}
}

// As declarações embutidas são as mesmas de touched/ e todas se leem.
func TestDeclarationsEmbedded(t *testing.T) {
	ds, err := Declarations()
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join("touched", "*.yaml"))
	if len(ds) != len(files) {
		t.Fatalf("%d embutidas e %d no disco", len(ds), len(files))
	}
}
