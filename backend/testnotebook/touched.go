package testnotebook

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// TouchedDir é onde cada PR deixa a sua declaração dos casos a retestar. Um arquivo por PR, com nome livre (o da branch
// serve), para dois PRs abertos ao mesmo tempo não brigarem pelo mesmo arquivo.
// Os arquivos ficam: são o histórico do que cada mudança pediu para retestar.
const TouchedDir = "backend/testnotebook/touched"

// Touched é a declaração de um PR: os casos que a mudança tocou.
type Touched struct {
	// Cases são ids de caso (`notes.publish`) ou uma aba inteira
	// (`notes.*`).
	Cases []string `yaml:"cases"`
	// Note diz, em português, o que mudou do ponto de vista de quem testa.
	Note string `yaml:"note"`
}

// ParseTouched lê uma declaração, recusando chave desconhecida.
func ParseTouched(raw []byte) (Touched, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var t Touched
	if err := dec.Decode(&t); err != nil {
		return Touched{}, err
	}
	if len(t.Cases) == 0 {
		return Touched{}, errors.New("the declaration names no case (cases:)")
	}
	return t, nil
}

// Resolve troca as entradas da declaração pelos casos do catálogo. Entrada
// que não existe é erro: um id digitado errado faria o caso certo ficar sem
// reteste sem ninguém ver.
func (c Catalog) Resolve(entries []string) ([]Case, error) {
	byID := map[string]Case{}
	byFeature := map[string][]Case{}
	for _, f := range c.Features {
		for _, k := range f.Cases {
			byID[k.ID] = k
		}
		byFeature[f.Feature] = f.Cases
	}
	var out []Case
	seen := map[string]bool{}
	var errs []error
	add := func(k Case) {
		if !seen[k.ID] {
			seen[k.ID] = true
			out = append(out, k)
		}
	}
	for _, e := range entries {
		if feature, ok := strings.CutSuffix(e, ".*"); ok {
			cases, known := byFeature[feature]
			if !known {
				errs = append(errs, fmt.Errorf("%s: the tab %q does not exist", e, feature))
			}
			for _, k := range cases {
				add(k)
			}
			continue
		}
		k, ok := byID[e]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: the case does not exist in the catalog", e))
			continue
		}
		add(k)
	}
	return out, errors.Join(errs...)
}

// FeaturesTouching devolve as abas cujos paths casam com algum dos arquivos
// mudados, na ordem da fileira. O YAML da aba não conta aqui: mexer em
// `paths:` não pede reteste, e caso que mudou de texto é o ChangedCases.
func (c Catalog) FeaturesTouching(files []string) []string {
	var out []string
	for _, f := range c.Features {
		hit := false
		for _, g := range f.Paths {
			if hit {
				break
			}
			re, err := globRegexp(g)
			if err != nil {
				continue
			}
			hit = slices.ContainsFunc(files, re.MatchString)
		}
		if hit {
			out = append(out, f.Feature)
		}
	}
	return out
}

// globRegexp traduz um glob com `**` (qualquer número de pastas), `*` (dentro
// de uma pasta) e `?` para expressão regular ancorada.
func globRegexp(glob string) (*regexp.Regexp, error) {
	if glob == "" || strings.HasPrefix(glob, "/") {
		return nil, errors.New("empty or absolute glob")
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch ch := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case ch == '*':
			b.WriteString("[^/]*")
		case ch == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// ChangedCases devolve os casos de c que são novos ou cujo texto mudou desde
// base — título, plataformas, exigências, tutorial ou resultado esperado. Um
// aprovado dado ao texto antigo não vale para o novo (ADR 03).
func (c Catalog) ChangedCases(base Catalog) []Case {
	before := map[string]Case{}
	for _, k := range base.Cases() {
		before[k.ID] = k
	}
	var out []Case
	for _, k := range c.Cases() {
		old, ok := before[k.ID]
		if !ok || k.TextHash() != old.TextHash() {
			out = append(out, k)
		}
	}
	return out
}

//go:embed touched
var touchedFS embed.FS

// Declaration é uma declaração embutida no binário, pelo nome do arquivo.
type Declaration struct {
	File  string
	Cases []string
}

// Declarations devolve as declarações de touched/ que este binário carrega.
// O servidor grava na subida a primeira vez que viu cada uma (test_touched_seen).
func Declarations() ([]Declaration, error) {
	entries, err := fs.ReadDir(touchedFS, "touched")
	if err != nil {
		return nil, err
	}
	var out []Declaration
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".yaml" {
			continue
		}
		raw, err := fs.ReadFile(touchedFS, path.Join("touched", e.Name()))
		if err != nil {
			return nil, err
		}
		t, err := ParseTouched(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, Declaration{File: e.Name(), Cases: t.Cases})
	}
	return out, nil
}

// Arrival é uma declaração com a hora em que chegou ao banco.
type Arrival struct {
	File   string
	Cases  []string
	SeenAt time.Time
}

// Mark é o que a staleness precisa saber de uma marca.
type Mark struct {
	CaseID   string
	Hash     string
	MarkedAt time.Time
}

// Retest diz por que uma marca não vale mais.
type Retest string

const (
	// RetestNone: a marca vale.
	RetestNone Retest = ""
	// RetestChanged: o texto do caso mudou depois da marca (ADR 03).
	RetestChanged Retest = "changed"
	// RetestTouched: um PR que chegou depois da marca declarou o caso.
	RetestTouched Retest = "touched"
)

// RetestFor diz se a marca precisa ser refeita, e qual declaração pediu
// (vazia quando o motivo é o texto). O texto vem primeiro: é o motivo que o
// testador consegue conferir sozinho, lendo o caso de novo.
func (c Catalog) RetestFor(m Mark, arrivals []Arrival) (Retest, string) {
	k, ok := c.Case(m.CaseID)
	if !ok {
		return RetestNone, ""
	}
	if k.TextHash() != m.Hash {
		return RetestChanged, ""
	}
	feature := strings.SplitN(m.CaseID, ".", 2)[0]
	for _, a := range arrivals {
		if !a.SeenAt.After(m.MarkedAt) {
			continue
		}
		if slices.Contains(a.Cases, m.CaseID) || slices.Contains(a.Cases, feature+".*") {
			return RetestTouched, a.File
		}
	}
	return RetestNone, ""
}
