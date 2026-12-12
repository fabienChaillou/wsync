package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"

	"example.com/wsync/internal/wsync"
)

type fakeSyncer struct {
	gotID  string
	gotReq wsync.UpdateRequest
	err    error
}

func (f *fakeSyncer) UpdateAndSync(_ context.Context, id string, req wsync.UpdateRequest) (string, error) {
	f.gotID, f.gotReq = id, req
	return id + "-sync-1", f.err
}

func TestUpdateEndpoint_Returns202WithOperation(t *testing.T) {
	_, api := humatest.New(t)
	fs := &fakeSyncer{}
	RegisterUpdate(api, fs)

	resp := api.Post("/workspaces/ws1/sync", map[string]any{"vcsBranch": "feat"})

	if resp.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.Code, resp.Body.String())
	}
	if loc := resp.Header().Get("Location"); loc != "/workspaces/ws1/operations/ws1-sync-1" {
		t.Fatalf("Location: %q", loc)
	}
	if fs.gotID != "ws1" || fs.gotReq.VCSBranch != "feat" || fs.gotReq.VCSDirectory != "" {
		t.Fatalf("mauvais inputs transmis: %s %+v", fs.gotID, fs.gotReq)
	}
}

func TestUpdateEndpoint_NotFound(t *testing.T) {
	_, api := humatest.New(t)
	RegisterUpdate(api, &fakeSyncer{err: fmt.Errorf("load: %w", wsync.ErrNotFound)})

	if resp := api.Post("/workspaces/nope/sync", map[string]any{}); resp.Code != http.StatusNotFound {
		t.Fatalf("status %d", resp.Code)
	}
}
