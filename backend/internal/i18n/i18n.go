// Package i18n traduz o que a API diz às pessoas.
//
// O inglês é o texto do código, e é também a chave: idioma novo é um arquivo em `catalogs/`,
// sem tocar em handler. O desenho está em docs/adr/11-translations.md.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"golang.org/x/text/language"
)

// Source é o idioma em que o código está escrito.
const Source = "en"

//go:embed catalogs
var files embed.FS

// Default são os catálogos embarcados. Um arquivo torto cai no `TestEmbeddedCatalogsLoad` antes
// de chegar aqui.
var Default = func() *Translator {
	t, err := Load()
	if err != nil {
		panic(err)
	}
	return t
}()

type pattern struct {
	re          *regexp.Regexp
	translation string
}

type catalog struct {
	exact    map[string]string
	patterns []pattern
}

// Translator traduz para os idiomas que têm catálogo.
type Translator struct {
	catalogs map[string]catalog
	tags     []language.Tag
	matcher  language.Matcher
}

// Load lê os catálogos embarcados.
func Load() (*Translator, error) {
	entries, err := files.ReadDir("catalogs")
	if err != nil {
		return nil, err
	}
	raw := map[string]map[string]string{}
	for _, entry := range entries {
		lang, isCatalog := strings.CutSuffix(entry.Name(), ".json")
		if !isCatalog {
			continue
		}
		data, err := files.ReadFile(path.Join("catalogs", entry.Name()))
		if err != nil {
			return nil, err
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			return nil, fmt.Errorf("catalog %s: %w", lang, err)
		}
		raw[lang] = messages
	}
	return New(raw)
}

// New monta o tradutor a partir de idioma → texto em inglês → tradução.
func New(raw map[string]map[string]string) (*Translator, error) {
	t := &Translator{catalogs: map[string]catalog{}, tags: []language.Tag{language.Make(Source)}}
	for lang, messages := range raw {
		tag, err := language.Parse(lang)
		if err != nil {
			return nil, fmt.Errorf("catalog %s: %w", lang, err)
		}
		c := catalog{exact: map[string]string{}}
		for source, translation := range messages {
			if strings.Count(source, "%s") != strings.Count(translation, "%s") {
				return nil, fmt.Errorf("catalog %s: the number of %%s differs in %q", lang, source)
			}
			if !strings.Contains(source, "%s") {
				c.exact[source] = translation
				continue
			}
			expression := strings.ReplaceAll(regexp.QuoteMeta(source), "%s", "(.*)")
			c.patterns = append(c.patterns, pattern{regexp.MustCompile(`(?s)^` + expression + `$`), translation})
		}
		t.catalogs[tag.String()] = c
		t.tags = append(t.tags, tag)
	}
	t.matcher = language.NewMatcher(t.tags)
	return t, nil
}

// Language escolhe o idioma pelo cabeçalho `Accept-Language`. Sem um que sirva, o do código.
func (t *Translator) Language(acceptLanguage string) string {
	wanted, _, err := language.ParseAcceptLanguage(acceptLanguage)
	if err != nil || len(wanted) == 0 {
		return Source
	}
	_, index, confidence := t.matcher.Match(wanted...)
	if confidence == language.No {
		return Source
	}
	return t.tags[index].String()
}

// Translate devolve o texto no idioma pedido, ou como está quando não há tradução: texto em
// inglês é melhor do que texto nenhum.
//
// A chave com `%s` casa com o texto já montado, e o valor passa para a tradução. É o que deixa a
// tradução na saída da API, num lugar só, sem cada handler saber de idioma.
func (t *Translator) Translate(lang, message string) string {
	c, ok := t.catalogs[lang]
	if !ok {
		return message
	}
	if translation, ok := c.exact[message]; ok {
		return translation
	}
	for _, p := range c.patterns {
		values := p.re.FindStringSubmatch(message)
		if values == nil {
			continue
		}
		// Em partes: trocar no texto inteiro confundiria o marcador com um `%s` vindo do valor.
		var out strings.Builder
		for i, part := range strings.Split(p.translation, "%s") {
			if i > 0 {
				out.WriteString(values[i])
			}
			out.WriteString(part)
		}
		return out.String()
	}
	return message
}
