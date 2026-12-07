// Package httpapi : couche HTTP (Huma). Ne connaît ni Temporal ni GORM.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"example.com/wsync/internal/wsync"
)

type Syncer interface {
	UpdateAndSync(ctx context.Context, workspaceID string, req wsync.UpdateRequest) ([]string, error)
}

type SyncInput struct {
	ID   string `path:"id"`
	Body struct {
		// ... tes champs existants ...
		VCSBranch    string `json:"vcsBranch,omitempty"`
		VCSDirectory string `json:"vcsDirectory,omitempty"`
	}
}

type SyncOutput struct {
	Body struct {
		Workflows []string `json:"workflows"`
	}
}

func Register(api huma.API, s Syncer) {
	huma.Register(api, huma.Operation{
		OperationID: "sync-workspace",
		Method:      http.MethodPost,
		Path:        "/workspaces/{id}/sync",
		Summary:     "Synchronise le dépôt git d'un workspace",
	}, func(ctx context.Context, in *SyncInput) (*SyncOutput, error) {
		done, err := s.UpdateAndSync(ctx, in.ID, wsync.UpdateRequest{
			VCSBranch:    in.Body.VCSBranch,
			VCSDirectory: in.Body.VCSDirectory,
		})
		if errors.Is(err, wsync.ErrNotFound) {
			return nil, huma.Error404NotFound("workspace not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("sync failed", err)
		}
		out := &SyncOutput{}
		out.Body.Workflows = done
		return out, nil
	})
}
