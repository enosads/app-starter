package api_test

import (
	"net/http"
	"testing"
)

func TestNotebookNeedsTheTestsPermission(t *testing.T) {
	a := newAPI(t)
	member, tester, admin := a.signUp("member"), a.signUp("tester", "tests"), a.signUp("admin", "admin")
	a.want(http.StatusUnauthorized, "GET", "/v1/test-notebook/catalog", nil, "")
	a.want(http.StatusForbidden, "GET", "/v1/test-notebook/catalog", nil, member.AccessToken)
	a.want(http.StatusForbidden, "POST", "/v1/test-notebook/sign-in-code", nil, member.AccessToken)
	a.want(http.StatusOK, "GET", "/v1/test-notebook/catalog", nil, tester.AccessToken)
	a.want(http.StatusOK, "GET", "/v1/test-notebook/catalog", nil, admin.AccessToken)
}

func TestNotebookMarks(t *testing.T) {
	a := newAPI(t)
	token := a.signUp("tester", "tests").AccessToken
	run := decode[struct{ ID string }](t, a.want(http.StatusCreated, "POST", "/v1/test-notebook/runs",
		obj{"name": "Pass", "ios_build": "0.1 (1)"}, token))
	results := "/v1/test-notebook/runs/" + run.ID + "/results"
	for _, c := range []struct {
		name string
		mark obj
		want int
	}{
		{"passed", obj{"case_id": "notes.publish", "platform": "ios", "status": "passed"}, http.StatusOK},
		{"failure without a comment", obj{"case_id": "notes.publish", "platform": "android", "status": "failed", "comment": " "}, http.StatusUnprocessableEntity},
		{"failure with a comment", obj{"case_id": "notes.publish", "platform": "android", "status": "failed", "comment": "gone"}, http.StatusOK},
		{"unknown case", obj{"case_id": "notes.does-not-exist", "platform": "ios", "status": "passed"}, http.StatusUnprocessableEntity},
		{"wrong platform", obj{"case_id": "notes.publish", "platform": "web", "status": "passed"}, http.StatusUnprocessableEntity},
		{"marking again", obj{"case_id": "notes.publish", "platform": "ios", "status": "blocked", "comment": "no device"}, http.StatusOK},
	} {
		if r := a.call("PUT", results, c.mark, token); r.status != c.want {
			t.Errorf("%s = %d, want %d\n%s", c.name, r.status, c.want, r.body)
		}
	}
	detail := decode[struct{ Results []any }](t, a.want(http.StatusOK, "GET", "/v1/test-notebook/runs/"+run.ID, nil, token))
	if len(detail.Results) != 2 {
		t.Errorf("%d marks, want 2: marking again replaces", len(detail.Results))
	}
	a.want(http.StatusOK, "POST", "/v1/test-notebook/runs/"+run.ID+"/close", nil, token)
	a.want(http.StatusConflict, "PUT", results, obj{"case_id": "notes.publish", "platform": "ios", "status": "passed"}, token)
}
