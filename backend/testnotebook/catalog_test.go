package testnotebook

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const docsDir = "../../docs"

func requirementsInDocs(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(docsDir, "01-requirements.md"))
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, m := range regexp.MustCompile(`RF-[0-9]+[a-z]?`).FindAllString(string(raw), -1) {
		set[m] = true
	}
	if len(set) == 0 {
		t.Fatal("nenhum RF em 01-requirements.md: a leitura quebrou")
	}
	return set
}

func pendingInDocs(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(docsDir, "pending", "[0-9]*-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, f := range files {
		n, err := strconv.Atoi(strings.SplitN(filepath.Base(f), "-", 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		set[strconv.Itoa(n)] = true
	}
	return set
}

func load(t *testing.T) Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// O catálogo embutido passa na validação da ADR 03
func TestCatalogIsValid(t *testing.T) {
	c := load(t)
	if err := c.Validate(requirementsInDocs(t), pendingInDocs(t)); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range c.Features {
		names = append(names, f.Feature)
	}
	if !slices.Equal(names, KnownFeatures) {
		t.Fatalf("as abas do catálogo, na ordem, têm de ser KnownFeatures:\n got %v\nwant %v", names, KnownFeatures)
	}
}

// A sabotagem do validador: cada defeito da ADR 03 reprova sozinho.
func TestValidateCatchesEachDefect(t *testing.T) {
	good := func() Catalog {
		return Catalog{Features: []Feature{{
			Feature: "notes", Title: "Avisos", Order: 1, Paths: []string{"backend/internal/api/notes.go"},
			Cases: []Case{{
				ID: "notes.publish", Title: "Publicar um aviso",
				Platforms: []Platform{PlatformIOS}, Audience: AudienceEveryone,
				Needs: []string{"second-account", "permission:publish"}, Requirements: []string{"RF-01"},
				Pending: []string{"8b"},
				Steps:   []string{"Abra os Avisos."}, Expected: "O aviso aparece.",
			}},
		}}}
	}
	reqs := map[string]bool{"RF-01": true}
	pend := map[string]bool{"8": true}
	if err := good().Validate(reqs, pend); err != nil {
		t.Fatalf("o caso bom reprovou: %v", err)
	}
	cases := map[string]func(c *Catalog){
		"id repetido": func(c *Catalog) {
			c.Features[0].Cases = append(c.Features[0].Cases, c.Features[0].Cases[0])
		},
		"aba desconhecida":       func(c *Catalog) { c.Features[0].Feature = "shop"; c.Features[0].Cases[0].ID = "shop.x" },
		"id de outra aba":        func(c *Catalog) { c.Features[0].Cases[0].ID = "account.x" },
		"plataforma inválida":    func(c *Catalog) { c.Features[0].Cases[0].Platforms = []Platform{"windows"} },
		"sem plataforma":         func(c *Catalog) { c.Features[0].Cases[0].Platforms = nil },
		"tutorial vazio":         func(c *Catalog) { c.Features[0].Cases[0].Steps = nil },
		"passo em branco":        func(c *Catalog) { c.Features[0].Cases[0].Steps = []string{"  "} },
		"sem resultado esperado": func(c *Catalog) { c.Features[0].Cases[0].Expected = "" },
		"RF que não existe":      func(c *Catalog) { c.Features[0].Cases[0].Requirements = []string{"RF-999"} },
		"audience inválida":      func(c *Catalog) { c.Features[0].Cases[0].Audience = "leaders" },
		"exigência desconhecida": func(c *Catalog) { c.Features[0].Cases[0].Needs = []string{"wifi"} },
		"permissão inexistente":  func(c *Catalog) { c.Features[0].Cases[0].Needs = []string{"permission:root"} },
		"pendência sem arquivo":  func(c *Catalog) { c.Features[0].Cases[0].Pending = []string{"99"} },
		"aba sem título":         func(c *Catalog) { c.Features[0].Title = "" },
		"aba sem caso":           func(c *Catalog) { c.Features[0].Cases = nil },
		"caso sem título":        func(c *Catalog) { c.Features[0].Cases[0].Title = " " },
		"aba sem paths":          func(c *Catalog) { c.Features[0].Paths = nil },
		"glob absoluto":          func(c *Catalog) { c.Features[0].Paths = []string{"/etc/passwd"} },
	}
	for name, sabotage := range cases {
		t.Run(name, func(t *testing.T) {
			c := good()
			sabotage(&c)
			if err := c.Validate(reqs, pend); err == nil {
				t.Fatal("passou, e devia reprovar")
			}
		})
	}
}

// Chave errada no YAML reprova na leitura, e o arquivo tem o nome da aba.
func TestLoadRejectsUnknownKeyAndMisnamedFile(t *testing.T) {
	ok := "feature: notes\ntitle: Avisos\norder: 1\ncases:\n  - id: notes.a\n    title: A\n    expected: B\n"
	if _, err := loadFrom(fstest.MapFS{"cases/notes.yaml": {Data: []byte(ok)}}, "cases"); err != nil {
		t.Fatalf("o arquivo bom reprovou: %v", err)
	}
	typo := strings.Replace(ok, "expected:", "expect:", 1)
	if _, err := loadFrom(fstest.MapFS{"cases/notes.yaml": {Data: []byte(typo)}}, "cases"); err == nil {
		t.Fatal("`expect:` passou; chave desconhecida tem de reprovar")
	}
	if _, err := loadFrom(fstest.MapFS{"cases/shop.yaml": {Data: []byte(ok)}}, "cases"); err == nil {
		t.Fatal("notes em shop.yaml passou; o arquivo tem o nome da aba")
	}
}

// As permissões do catálogo são as que o backend concede: o `enum` do campo
// `role` da rota /v1/dev/promote, que acompanha o `parseRole`.
func TestPermissionsMatchTheBackend(t *testing.T) {
	raw, err := os.ReadFile("../internal/api/dev.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`Role +string ` + "`" + `json:"role,omitempty" enum:"([a-z_,]+)"`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("não achei o enum de papéis no dev.go; o teste precisa ser reapontado")
	}
	backend := strings.Split(string(m[1]), ",")
	slices.Sort(backend)
	ours := slices.Clone(Permissions)
	slices.Sort(ours)
	if !slices.Equal(backend, ours) {
		t.Fatalf("o backend concede %v e o catálogo conhece %v", backend, ours)
	}
}
