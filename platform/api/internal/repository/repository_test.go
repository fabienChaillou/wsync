package repository_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/internal/testutil"
)

func TestGormCRUD(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewGorm[model.Namespace](testutil.NewDB(t))

	ns := &model.Namespace{Name: "team-a"}
	require.NoError(t, repo.Create(ctx, ns))
	require.NotEqual(t, uuid.Nil, ns.ID)
	require.False(t, ns.CreatedAt.IsZero())

	got, err := repo.Get(ctx, ns.ID)
	require.NoError(t, err)
	require.Equal(t, "team-a", got.Name)

	got.Description = "updated"
	require.NoError(t, repo.Update(ctx, got))

	items, total, err := repo.List(ctx, repository.Query{Limit: 10})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "updated", items[0].Description)

	require.NoError(t, repo.Delete(ctx, ns.ID))
	_, err = repo.Get(ctx, ns.ID)
	require.ErrorIs(t, err, repository.ErrNotFound) // soft delete invisible

	require.ErrorIs(t, repo.Delete(ctx, ns.ID), repository.ErrNotFound)
}

func TestGormListWhere(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewDB(t)
	nsRepo := repository.NewGorm[model.Namespace](db)
	wsRepo := repository.NewGorm[model.Workspace](db)
	varRepo := repository.NewGorm[model.Variable](db)

	ns := &model.Namespace{Name: "ns"}
	require.NoError(t, nsRepo.Create(ctx, ns))
	ws1 := &model.Workspace{Name: "w1", NamespaceID: ns.ID, Status: "idle"}
	ws2 := &model.Workspace{Name: "w2", NamespaceID: ns.ID, Status: "idle"}
	require.NoError(t, wsRepo.Create(ctx, ws1))
	require.NoError(t, wsRepo.Create(ctx, ws2))

	require.NoError(t, varRepo.Create(ctx, &model.Variable{WorkspaceID: ws1.ID, Key: "a", Value: "1"}))
	require.NoError(t, varRepo.Create(ctx, &model.Variable{WorkspaceID: ws1.ID, Key: "b", Value: "2"}))
	require.NoError(t, varRepo.Create(ctx, &model.Variable{WorkspaceID: ws2.ID, Key: "a", Value: "3"}))

	items, total, err := varRepo.List(ctx, repository.Query{Limit: 10, Where: map[string]any{"workspace_id": ws1.ID}})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 2)
}
