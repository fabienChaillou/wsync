package httpapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/internal/service"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
)

// toHTTPError traduit les erreurs de domaine en erreurs HTTP (un seul endroit).
func toHTTPError(ctx context.Context, err error, notFoundMsg string) error {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return huma.Error404NotFound(notFoundMsg)
	case errors.Is(err, repository.ErrConflict):
		return huma.Error409Conflict("resource already exists")
	case errors.Is(err, repository.ErrInvalidReference):
		return huma.Error422UnprocessableEntity("referenced resource does not exist")
	case errors.Is(err, temporal.ErrUnknownNamespace):
		return huma.Error404NotFound("unknown temporal namespace")
	case errors.Is(err, temporal.ErrNotFound):
		return huma.Error404NotFound("workflow execution not found")
	case errors.Is(err, service.ErrWorkflowStart):
		slog.ErrorContext(ctx, "workflow start failed", "err", err)
		return huma.Error502BadGateway("could not start workflow")
	default:
		slog.ErrorContext(ctx, "unexpected error", "err", err)
		return huma.Error500InternalServerError("internal error")
	}
}
