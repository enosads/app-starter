package api_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type crashList struct {
	Crashes []struct {
		Title  string `json:"title"`
		System string `json:"system"`
		Times  int    `json:"times"`
	} `json:"crashes"`
}

func crash(title, system string) obj {
	return obj{
		"platform": "ios", "app_version": "1.4.0 (87)", "system": system, "title": title,
		"stack": "Starter 0x1f30\nUIKitCore",
	}
}

func TestCrashesAreGroupedAndOnlyAdminsSeeThem(t *testing.T) {
	a := newAPI(t)
	for _, c := range []obj{crash("SIGSEGV", "iOS 26.1"), crash("SIGTRAP", "iOS 26.1"), crash("SIGTRAP", "iOS 26.2")} {
		a.want(http.StatusNoContent, "POST", "/v1/crashes", c, "")
	}
	a.want(http.StatusUnauthorized, "GET", "/v1/admin/crashes", nil, "")
	a.want(http.StatusForbidden, "GET", "/v1/admin/crashes", nil, a.signUp("ana").AccessToken)

	list := decode[crashList](t, a.want(http.StatusOK, "GET", "/v1/admin/crashes", nil, a.signUp("boss", "admin").AccessToken))
	if len(list.Crashes) != 2 {
		t.Fatalf("crashes = %+v, want 2 groups", list.Crashes)
	}
	if c := list.Crashes[0]; c.Title != "SIGTRAP" || c.Times != 2 || c.System != "iOS 26.2" {
		t.Errorf("the latest = %+v", c)
	}
}

// A rota é aberta: um relato estranho não pode virar 500, que é o que toca o alarme.
func TestAStrangeCrashReportIsNotAServerError(t *testing.T) {
	a := newAPI(t)
	a.want(http.StatusNoContent, "POST", "/v1/crashes", crash("SIG\x00TRAP", "iOS"), "")
	a.want(http.StatusUnprocessableEntity, "POST", "/v1/crashes", crash(" ", "iOS"), "")
	a.want(http.StatusUnprocessableEntity, "POST", "/v1/crashes", crash(strings.Repeat("x", 201), "iOS"), "")
}

func TestInventedCrashesDoNotFillTheTable(t *testing.T) {
	a := newAPI(t)
	for n := range 55 {
		a.want(http.StatusNoContent, "POST", "/v1/crashes", crash("made up "+strconv.Itoa(n), "iOS"), "")
	}
	a.want(http.StatusNoContent, "POST", "/v1/crashes", crash("made up 0", "iOS"), "")
	var groups, first int
	if err := a.pool.QueryRow(t.Context(),
		`select count(*), max(times) from app_crashes`).Scan(&groups, &first); err != nil {
		t.Fatal(err)
	}
	if groups != 50 || first != 2 {
		t.Errorf("%d groups and the known one counted %d times, want 50 and 2", groups, first)
	}
}
