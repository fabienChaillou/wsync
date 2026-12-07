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

func (f *fakeSyncer) UpdateAndSync(_ context.Context, id string, req wsync.UpdateRequest) ([]string, error) {
	f.gotID, f.gotReq = id, req
	return []string{"X"}, f.err
}

func TestSyncEndpoint(t *testing.T) {
	_, api := humatest.New(t)
	fs := &fakeSyncer{}
	Register(api, fs)

	resp := api.Post("/workspaces/ws1/sync", map[string]any{"vcsBranch": "feat"})

	if resp.Code != http.StatusOK {
		t.Fatalf("status %d: %s", resp.Code, resp.Body.String())
	}
	if fs.gotID != "ws1" || fs.gotReq.VCSBranch != "feat" || fs.gotReq.VCSDirectory != "" {
		t.Fatalf("mauvais inputs transmis: %s %+v", fs.gotID, fs.gotReq)
	}
}

func TestSyncEndpoint_NotFound(t *testing.T) {
	_, api := humatest.New(t)
	Register(api, &fakeSyncer{err: fmt.Errorf("load: %w", wsync.ErrNotFound)})

	resp := api.Post("/workspaces/nope/sync", map[string]any{})
	if resp.Code != http.StatusNotFound {
		t.Fatalf("status %d", resp.Code)
	}
}
