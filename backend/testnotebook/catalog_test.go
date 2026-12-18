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
		t.Fatal("no RF in 01-requirements.md: the parsing broke")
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
		t.Fatalf("the catalog tabs, in order, have to be KnownFeatures:\n got %v\nwant %v", names, KnownFeatures)
	}
}

// A sabotagem do validador: cada defeito da ADR 03 reprova sozinho.
func TestValidateCatchesEachDefect(t *testing.T) {
	good := func() Catalog {
		return Catalog{Features: []Feature{{
			Feature: "notes", Title: "Notes", Order: 1, Paths: []string{"backend/internal/api/notes.go"},
			Cases: []Case{{
				ID: "notes.publish", Title: "Publish a note",
				Platforms: []Platform{PlatformIOS}, Audience: AudienceEveryone,
				Needs: []string{"second-account", "permission:publish"}, Requirements: []string{"RF-01"},
				Pending: []string{"8b"},
				Steps:   []string{"Open the Notes."}, Expected: "The note appears.",
			}},
		}}}
	}
	reqs := map[string]bool{"RF-01": true}
	pend := map[string]bool{"8": true}
	if err := good().Validate(reqs, pend); err != nil {
		t.Fatalf("the good case was rejected: %v", err)
	}
	cases := map[string]func(c *Catalog){
		"repeated id": func(c *Catalog) {
			c.Features[0].Cases = append(c.Features[0].Cases, c.Features[0].Cases[0])
		},
		"unknown tab":               func(c *Catalog) { c.Features[0].Feature = "shop"; c.Features[0].Cases[0].ID = "shop.x" },
		"id from another tab":       func(c *Catalog) { c.Features[0].Cases[0].ID = "account.x" },
		"invalid platform":          func(c *Catalog) { c.Features[0].Cases[0].Platforms = []Platform{"windows"} },
		"no platform":               func(c *Catalog) { c.Features[0].Cases[0].Platforms = nil },
		"empty tutorial":            func(c *Catalog) { c.Features[0].Cases[0].Steps = nil },
		"blank step":                func(c *Catalog) { c.Features[0].Cases[0].Steps = []string{"  "} },
		"no expected result":        func(c *Catalog) { c.Features[0].Cases[0].Expected = "" },
		"RF that does not exist":    func(c *Catalog) { c.Features[0].Cases[0].Requirements = []string{"RF-999"} },
		"invalid audience":          func(c *Catalog) { c.Features[0].Cases[0].Audience = "leaders" },
		"unknown need":              func(c *Catalog) { c.Features[0].Cases[0].Needs = []string{"wifi"} },
		"nonexistent permission":    func(c *Catalog) { c.Features[0].Cases[0].Needs = []string{"permission:root"} },
		"pending item with no file": func(c *Catalog) { c.Features[0].Cases[0].Pending = []string{"99"} },
		"tab with no title":         func(c *Catalog) { c.Features[0].Title = "" },
		"tab with no case":          func(c *Catalog) { c.Features[0].Cases = nil },
		"case with no title":        func(c *Catalog) { c.Features[0].Cases[0].Title = " " },
		"tab with no paths":         func(c *Catalog) { c.Features[0].Paths = nil },
		"absolute glob":             func(c *Catalog) { c.Features[0].Paths = []string{"/etc/passwd"} },
	}
	for name, sabotage := range cases {
		t.Run(name, func(t *testing.T) {
			c := good()
			sabotage(&c)
			if err := c.Validate(reqs, pend); err == nil {
				t.Fatal("it was accepted, and should be rejected")
			}
		})
	}
}

// Chave errada no YAML reprova na leitura, e o arquivo tem o nome da aba.
func TestLoadRejectsUnknownKeyAndMisnamedFile(t *testing.T) {
	ok := "feature: notes\ntitle: Notes\norder: 1\ncases:\n  - id: notes.a\n    title: A\n    expected: B\n"
	if _, err := loadFrom(fstest.MapFS{"cases/notes.yaml": {Data: []byte(ok)}}, "cases"); err != nil {
		t.Fatalf("the good file was rejected: %v", err)
	}
	typo := strings.Replace(ok, "expected:", "expect:", 1)
	if _, err := loadFrom(fstest.MapFS{"cases/notes.yaml": {Data: []byte(typo)}}, "cases"); err == nil {
		t.Fatal("`expect:` was accepted; an unknown key has to be rejected")
	}
	if _, err := loadFrom(fstest.MapFS{"cases/shop.yaml": {Data: []byte(ok)}}, "cases"); err == nil {
		t.Fatal("notes in shop.yaml was accepted; the file carries the tab name")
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
		t.Fatal("could not find the role enum in dev.go; this test needs a new target")
	}
	backend := strings.Split(string(m[1]), ",")
	slices.Sort(backend)
	ours := slices.Clone(Permissions)
	slices.Sort(ours)
	if !slices.Equal(backend, ours) {
		t.Fatalf("the backend grants %v and the catalog knows %v", backend, ours)
	}
}
