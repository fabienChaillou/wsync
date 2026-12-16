package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fabienChaillou/platform/shared/contracts"
)

func TestUpdateAction(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL+"/v2", nil, "")
	err := c.UpdateAction(context.Background(), "abc", contracts.ActionPatch{Status: contracts.Ptr(contracts.ActionRunning)})
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/v2/actions/abc" {
		t.Fatalf("%s %s", gotMethod, gotPath)
	}
	if gotBody["status"] != "running" || len(gotBody) != 1 {
		t.Fatalf("body = %v", gotBody)
	}
}

func TestListVariablesPaginates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/workspaces/ws/variables" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{{"key": "region", "value": "eu-west-3"}},
			"total": 1,
		})
	}))
	defer srv.Close()

	vars, err := New(srv.URL+"/v2", nil, "").ListVariables(context.Background(), "ws")
	if err != nil {
		t.Fatal(err)
	}
	if vars["region"] != "eu-west-3" {
		t.Fatalf("vars = %v", vars)
	}
}

func TestStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	err := New(srv.URL, nil, "").UpdateWorkspace(context.Background(), "x", contracts.WorkspacePatch{})
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound || se.Retryable() {
		t.Fatalf("err = %v", err)
	}
}
