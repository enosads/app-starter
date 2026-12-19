package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func getLegal(t *testing.T, info LegalInfo, path string) *httptest.ResponseRecorder {
	t.Helper()
	s := NewServer(Deps{Log: slog.New(slog.DiscardHandler), RelaxLimits: true, Legal: info})
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestLegalPagesNameWhoAnswersForTheApp(t *testing.T) {
	info := LegalInfo{Operator: "Acme <Ltd>", Contact: "privacy@example.com"}
	for path, title := range legalPages {
		w := getLegal(t, info, path)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, title) || !strings.Contains(body, info.Contact) {
			t.Errorf("%s = %d, without the title or the contact", path, w.Code)
		}
		if strings.Contains(body, "<Ltd>") || strings.Contains(body, "{{") {
			t.Errorf("%s was not escaped or not filled in", path)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s has no CSP", path)
		}
		for _, incomplete := range []LegalInfo{{}, {Operator: "Acme"}, {Contact: "a@b.co"}} {
			if code := getLegal(t, incomplete, path).Code; code != http.StatusNotFound {
				t.Errorf("%s without someone responsible = %d, want 404", path, code)
			}
		}
	}
}

// O manifesto da Apple diz que dado o app coleta, e a política tem de dizer o mesmo. Tipo novo no
// manifesto reprova aqui até a política falar dele.
func TestPrivacyPolicyCoversTheAppleManifest(t *testing.T) {
	phrases := map[string]string{
		"Name":           "your name",
		"PhotosorVideos": "your photo",
		"EmailAddress":   "email address",
		"CrashData":      "where the app crashed",
		"DeviceID":       "notification address of your device",
	}
	manifest, err := os.ReadFile("../../../ios/App/Resources/PrivacyInfo.xcprivacy")
	if err != nil {
		t.Fatal(err)
	}
	policy := strings.ToLower(getLegal(t, LegalInfo{Operator: "Acme", Contact: "a@b.co"}, "/privacy").Body.String())
	collected := regexp.MustCompile(`<string>NSPrivacyCollectedDataType(\w+)</string>`).FindAllSubmatch(manifest, -1)
	found := 0
	for _, m := range collected {
		kind := string(m[1])
		if strings.HasPrefix(kind, "Purpose") {
			continue
		}
		found++
		if phrase := phrases[kind]; phrase == "" || !strings.Contains(policy, phrase) {
			t.Errorf("the app collects %s and the privacy policy does not say so", kind)
		}
	}
	if found == 0 {
		t.Fatal("no data type was read from the manifest")
	}
}
