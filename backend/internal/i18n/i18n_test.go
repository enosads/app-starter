package i18n

import "testing"

func TestTranslate(t *testing.T) {
	tr, err := New(map[string]map[string]string{"pt-BR": {
		"wrong password":                     "senha errada",
		"unknown feature: %s. There are: %s": "recurso desconhecido: %s. Existem: %s",
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ accept, message, want string }{
		{"pt-BR,pt;q=0.9,en;q=0.8", "wrong password", "senha errada"},
		{"pt", "unknown feature: x. There are: a, b", "recurso desconhecido: x. Existem: a, b"},
		{"pt-BR", "a message with no translation", "a message with no translation"},
		{"en-US", "wrong password", "wrong password"},
		{"ja", "wrong password", "wrong password"},
		{"", "wrong password", "wrong password"},
		{"garbage;;;", "wrong password", "wrong password"},
	} {
		if got := tr.Translate(tr.Language(c.accept), c.message); got != c.want {
			t.Errorf("%q, %q: got %q, want %q", c.accept, c.message, got, c.want)
		}
	}
}

func TestValueWithPlaceholderIsNotTranslatedTwice(t *testing.T) {
	tr, err := New(map[string]map[string]string{"pt-BR": {"%s and %s": "%s e %s"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Translate("pt-BR", "100%s and x"); got != "100%s e x" {
		t.Errorf("got %q", got)
	}
}

func TestPlaceholdersMustMatch(t *testing.T) {
	if _, err := New(map[string]map[string]string{"pt-BR": {"up to %s": "até"}}); err == nil {
		t.Error("a translation that drops a value was accepted")
	}
}

func TestEmbeddedCatalogsLoad(t *testing.T) {
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
