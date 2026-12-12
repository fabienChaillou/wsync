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
	UpdateAndSync(ctx context.Context, workspaceID string, req wsync.UpdateRequest) (string, error)
}

type UpdateInput struct {
	ID   string `path:"id"`
	Body struct {
		// ... tes champs existants ...
		VCSBranch    string `json:"vcsBranch,omitempty"`
		VCSDirectory string `json:"vcsDirectory,omitempty"`
	}
}

type UpdateOutput struct {
	Location string `header:"Location"`
	Body     struct {
		OperationID string `json:"operationId"`
	}
}

// RegisterUpdate : met à jour le workspace, lance les workflows et répond 202
// sans attendre leur fin. Le client suit l'avancement via la route GET.
func RegisterUpdate(api huma.API, s Syncer) {
	huma.Register(api, huma.Operation{
		OperationID:   "update-workspace",
		Method:        http.MethodPost,
		Path:          "/workspaces/{id}/sync",
		Summary:       "Met à jour le workspace et lance la synchronisation git",
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *UpdateInput) (*UpdateOutput, error) {
		opID, err := s.UpdateAndSync(ctx, in.ID, wsync.UpdateRequest{
			VCSBranch:    in.Body.VCSBranch,
			VCSDirectory: in.Body.VCSDirectory,
		})
		if errors.Is(err, wsync.ErrNotFound) {
			return nil, huma.Error404NotFound("workspace not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("update failed", err)
		}
		out := &UpdateOutput{Location: "/workspaces/" + in.ID + "/operations/" + opID}
		out.Body.OperationID = opID
		return out, nil
	})
}
