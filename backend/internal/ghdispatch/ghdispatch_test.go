package ghdispatch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDispatchSendsEventAndToken(t *testing.T) {
	var got struct {
		EventType     string         `json:"event_type"`
		ClientPayload map[string]any `json:"client_payload"`
	}
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	g := GitHub{Repo: "owner/repo", Token: "t0k", BaseURL: srv.URL}
	if err := g.Dispatch(context.Background(), EventTestMark, map[string]any{"case_id": "store.cart"}); err != nil {
		t.Fatal(err)
	}
	if path != "/repos/owner/repo/dispatches" || auth != "Bearer t0k" {
		t.Fatalf("path %q auth %q", path, auth)
	}
	if got.EventType != EventTestMark || got.ClientPayload["case_id"] != "store.cart" {
		t.Fatalf("body %+v", got)
	}
}

func TestDispatchReportsGitHubRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	err := GitHub{Repo: "d/r", Token: "x", BaseURL: srv.URL}.Dispatch(context.Background(), EventTestMark, nil)
	if err == nil {
		t.Fatal("a 403 from GitHub counted as success")
	}
}

func TestDispatchRefusesTooManyKeys(t *testing.T) {
	p := map[string]any{}
	for i := 0; i < 11; i++ {
		p[string(rune('a'+i))] = i
	}
	if err := (GitHub{Repo: "d/r", Token: "x", BaseURL: "http://127.0.0.1:1"}).Dispatch(context.Background(), EventTestMark, p); err == nil {
		t.Fatal("11 keys were accepted")
	}
}
