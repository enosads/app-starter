package i18n

import "testing"

func TestTranslate(t *testing.T) {
	tr, err := New(map[string]map[string]string{"fr": {
		"wrong password":                     "wrong, in French",
		"unknown feature: %s. There are: %s": "option inconnue: %s. Voici: %s",
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ accept, message, want string }{
		{"fr-CA,fr;q=0.9,en;q=0.8", "wrong password", "wrong, in French"},
		{"fr-FR", "unknown feature: x. There are: a, b", "option inconnue: x. Voici: a, b"},
		{"fr", "a message with no translation", "a message with no translation"},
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
	tr, err := New(map[string]map[string]string{"fr": {"%s and %s": "%s et %s"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Translate("fr", "100%s and x"); got != "100%s et x" {
		t.Errorf("got %q", got)
	}
}

func TestPlaceholdersMustMatch(t *testing.T) {
	if _, err := New(map[string]map[string]string{"fr": {"up to %s": "max"}}); err == nil {
		t.Error("a translation that drops a value was accepted")
	}
}

func TestEmbeddedCatalogsLoad(t *testing.T) {
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
