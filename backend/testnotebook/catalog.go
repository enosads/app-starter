// Package testnotebook é o catálogo do caderno de testes (ADR 03).
//
// Os casos moram em YAML versionado, um arquivo por aba em cases/, embutidos no
// binário. O banco guarda só o que muda numa rodada — as marcas —, e a
// chave de cada marca é o id do caso. Por isso o id é estável: renomear um id
// é perder o histórico dele.
package testnotebook

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed cases/*.yaml
var casesFS embed.FS

// Platform é onde o caso se aplica; a marca é por plataforma (ADR 03).
type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
	PlatformWeb     Platform = "web"
)

// Audience diz quem consegue fazer o caso: quem testa sem ser técnico
// vê os `everyone` por padrão.
type Audience string

const (
	AudienceEveryone  Audience = "everyone"
	AudienceTechnical Audience = "technical"
)

// Case é um caso de teste. O texto é em português; as chaves e o id, em inglês.
type Case struct {
	ID           string     `yaml:"id"`
	Title        string     `yaml:"title"`
	Platforms    []Platform `yaml:"platforms"`
	Audience     Audience   `yaml:"audience"`
	Needs        []string   `yaml:"needs"`
	Requirements []string   `yaml:"requirements"`
	// Pending lista as pendências (docs/pending/) que hoje impedem o caso de
	// rodar. O caso fica escrito assim mesmo: no dia em que a pendência
	// fechar, ele já está pronto.
	Pending  []string `yaml:"pending"`
	Steps    []string `yaml:"steps"`
	Expected string   `yaml:"expected"`
}

// Feature é uma aba do caderno: o que o app faz, e não a jornada de quem testa.
type Feature struct {
	Feature string `yaml:"feature"`
	Title   string `yaml:"title"`
	// Order é a posição da aba na fileira.
	Order int `yaml:"order"`
	// Paths são os globs (com `**`) do código que implementa a aba. É por eles
	// que um PR descobre quais abas tocou.
	Paths []string `yaml:"paths"`
	Cases []Case   `yaml:"cases"`
}

// Catalog é o conjunto das abas, na ordem da fileira.
type Catalog struct {
	Features []Feature
}

// Load lê o catálogo embutido. Erro aqui é erro de formato (YAML inválido,
// chave desconhecida); a coerência do conteúdo é do Validate.
func Load() (Catalog, error) {
	return loadFrom(casesFS, "cases")
}

func loadFrom(fsys fs.FS, dir string) (Catalog, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return Catalog{}, err
	}
	files := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".yaml" {
			continue
		}
		raw, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return Catalog{}, err
		}
		files[e.Name()] = raw
	}
	return LoadFiles(files)
}

// LoadFiles monta um catálogo a partir do conteúdo dos YAML, pelo nome do
// arquivo. É por aqui que o testimpact lê a versão da base, saída do git.
func LoadFiles(files map[string][]byte) (Catalog, error) {
	var c Catalog
	for name, raw := range files {
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		// Chave errada (`expect:` no lugar de `expected:`) tem de reprovar,
		// e não sumir em silêncio deixando o campo vazio.
		dec.KnownFields(true)
		var f Feature
		if err := dec.Decode(&f); err != nil {
			return Catalog{}, fmt.Errorf("%s: %w", name, err)
		}
		if want := strings.TrimSuffix(name, ".yaml"); f.Feature != want {
			return Catalog{}, fmt.Errorf("%s: a aba se chama %q, e o arquivo tem de se chamar %s.yaml", name, f.Feature, f.Feature)
		}
		c.Features = append(c.Features, f)
	}
	slices.SortStableFunc(c.Features, func(a, b Feature) int { return a.Order - b.Order })
	return c, nil
}

// Case acha um caso pelo id.
func (c Catalog) Case(id string) (Case, bool) {
	for _, f := range c.Features {
		for _, k := range f.Cases {
			if k.ID == id {
				return k, true
			}
		}
	}
	return Case{}, false
}

// Cases devolve todos os casos, na ordem das abas.
func (c Catalog) Cases() []Case {
	var all []Case
	for _, f := range c.Features {
		all = append(all, f.Cases...)
	}
	return all
}

// KnownFeatures são as abas que o caderno conhece, na ordem da fileira. Aba
// nova entra aqui e ganha o seu arquivo em cases/.
var KnownFeatures = []string{"account", "notes", "operations"}

// Permissions são as permissões do enum `role` (ADR 04): as que um
// `needs: permission:<nome>` pode citar.
var Permissions = []string{"admin", "publish", "tests"}

// fixedNeeds são as exigências sem parâmetro (ADR 03).
var fixedNeeds = []string{
	"physical-device", // o simulador não responde: câmera, push, teclado
	"two-devices",     // os dois ao mesmo tempo
	"second-account",  // outra conta logada, com permissão diferente
	"push",            // as notificações do sistema ligadas
	"production",      // contra o servidor de produção
	"homolog",         // uma das contas de teste do ambiente de homologação
	"next-day",        // precisa que a data vire
	"set-up-first",    // o dado que o caso exige não é semeado: crie antes
}

var (
	idRE      = regexp.MustCompile(`^[a-z0-9-]+\.[a-z0-9-]+$`)
	reqRE     = regexp.MustCompile(`^RF-[0-9]+[a-z]?$`)
	pendingRE = regexp.MustCompile(`^[0-9]+[a-z]?$`)
)

// Validate confere o catálogo (ADR 03). requirements é o conjunto de RF que
// existem em 01-requirements.md, e pending o de pendências com arquivo em
// docs/pending/; o teste os lê do disco, para o pacote não depender de docs/.
func (c Catalog) Validate(requirements, pending map[string]bool) error {
	var errs []error
	bad := func(id, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", id, fmt.Sprintf(format, args...)))
	}
	seen := map[string]bool{}
	for _, f := range c.Features {
		if !slices.Contains(KnownFeatures, f.Feature) {
			bad(f.Feature, "aba desconhecida (KnownFeatures)")
		}
		if strings.TrimSpace(f.Title) == "" {
			bad(f.Feature, "aba sem título")
		}
		if len(f.Cases) == 0 {
			bad(f.Feature, "aba sem caso nenhum")
		}
		if len(f.Paths) == 0 {
			bad(f.Feature, "aba sem paths: (o código que a implementa)")
		}
		for _, g := range f.Paths {
			if _, err := globRegexp(g); err != nil {
				bad(f.Feature, "glob inválido %q: %v", g, err)
			}
		}
		for _, k := range f.Cases {
			id := k.ID
			switch {
			case !idRE.MatchString(id):
				bad(id, "id fora do formato `aba.slug-em-ingles`")
			case !strings.HasPrefix(id, f.Feature+"."):
				bad(id, "o id começa pelo nome da aba (%s.)", f.Feature)
			}
			if seen[id] {
				bad(id, "id repetido")
			}
			seen[id] = true
			if strings.TrimSpace(k.Title) == "" {
				bad(id, "sem título")
			}
			if len(k.Steps) == 0 {
				bad(id, "sem tutorial (steps)")
			}
			for i, s := range k.Steps {
				if strings.TrimSpace(s) == "" {
					bad(id, "passo %d vazio", i+1)
				}
			}
			if strings.TrimSpace(k.Expected) == "" {
				bad(id, "sem resultado esperado")
			}
			if len(k.Platforms) == 0 {
				bad(id, "sem plataforma")
			}
			for _, p := range k.Platforms {
				if p != PlatformIOS && p != PlatformAndroid && p != PlatformWeb {
					bad(id, "plataforma desconhecida %q", p)
				}
			}
			if k.Audience != AudienceEveryone && k.Audience != AudienceTechnical {
				bad(id, "audience tem de ser everyone ou technical, e é %q", k.Audience)
			}
			for _, n := range k.Needs {
				if p, ok := strings.CutPrefix(n, "permission:"); ok {
					if !slices.Contains(Permissions, p) {
						bad(id, "permissão desconhecida %q", p)
					}
				} else if !slices.Contains(fixedNeeds, n) {
					bad(id, "exigência desconhecida %q", n)
				}
			}
			for _, r := range k.Requirements {
				if !reqRE.MatchString(r) || !requirements[r] {
					bad(id, "%s não existe em 01-requirements.md", r)
				}
			}
			for _, p := range k.Pending {
				// A pendência pode ter itens: `8b` mora no arquivo da 8.
				base := strings.TrimRight(p, "abcdefghijklmnopqrstuvwxyz")
				if !pendingRE.MatchString(p) || !pending[base] {
					bad(id, "pendência %q não tem arquivo em docs/pending/", p)
				}
			}
		}
	}
	return errors.Join(errs...)
}

// TextHash é a impressão do que quem testa lê e executa. A marca guarda este
// hash (ADR 03): se o caso mudou depois da marca, a página avisa em vez de
// herdar um aprovado de outro texto. `requirements` fica fora —
// mudar a referência não muda o teste.
func (k Case) TextHash() string {
	h := sha256.New()
	// Cada campo leva o seu rótulo, para um item não poder trocar de campo
	// (de `needs` para `steps`) sem mudar o hash.
	write := func(label string, values ...string) {
		for _, v := range values {
			h.Write([]byte(label + "\x00" + v + "\x00"))
		}
	}
	write("title", k.Title)
	write("expected", k.Expected)
	write("audience", string(k.Audience))
	for _, p := range k.Platforms {
		write("platform", string(p))
	}
	write("need", k.Needs...)
	write("step", k.Steps...)
	return hex.EncodeToString(h.Sum(nil))[:16]
}
