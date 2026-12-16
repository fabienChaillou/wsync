package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"

	"github.com/fabienChaillou/platform/api/internal/httpapi"
	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/internal/server"
	"github.com/fabienChaillou/platform/api/internal/service"
	"github.com/fabienChaillou/platform/api/internal/testutil"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
	"github.com/fabienChaillou/platform/shared/workflows"
)

// ---- fakes Temporal ----

type fakeStarter struct {
	calls []startCall
	err   error
}

type startCall struct {
	Namespace string
	Req       temporal.StartRequest
}

func (f *fakeStarter) Start(_ context.Context, ns string, req temporal.StartRequest) (temporal.Execution, error) {
	f.calls = append(f.calls, startCall{ns, req})
	if f.err != nil {
		return temporal.Execution{}, f.err
	}
	return temporal.Execution{Namespace: ns, WorkflowID: req.ID, RunID: "run-1"}, nil
}

type fakeReader map[string]*temporal.WorkflowState

func (f fakeReader) Describe(_ context.Context, ns, wid, _ string) (*temporal.WorkflowState, error) {
	if st, ok := f[ns+"/"+wid]; ok {
		return st, nil
	}
	return nil, temporal.ErrNotFound
}

// ---- setup ----

type env struct {
	api     humatest.TestAPI
	starter *fakeStarter
}

func setup(t *testing.T) env {
	t.Helper()
	db := testutil.NewDB(t)
	ns := repository.NewGorm[model.Namespace](db)
	ws := repository.NewGorm[model.Workspace](db)
	vars := repository.NewGorm[model.Variable](db)
	acts := repository.NewGorm[model.Action](db)
	starter := &fakeStarter{}

	_, api := humatest.New(t)
	server.MountV2(api, httpapi.Deps{
		Namespaces: ns, Workspaces: ws, Variables: vars, Actions: acts,
		Runner: service.NewActionService(ws, ns, acts, starter),
		Workflows: fakeReader{
			"team-a/action-x": {Namespace: "team-a", WorkflowID: "action-x", Status: "Completed", Result: "done"},
		},
	})
	return env{api: api, starter: starter}
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(body, &v), string(body))
	return v
}

// ---- tests ----

func TestNamespaceCRUD(t *testing.T) {
	e := setup(t)

	resp := e.api.Post("/v2/namespaces", map[string]any{"name": "team-a"})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	ns := decode[model.Namespace](t, resp.Body.Bytes())

	resp = e.api.Get("/v2/namespaces/" + ns.ID.String())
	require.Equal(t, http.StatusOK, resp.Code)

	resp = e.api.Patch("/v2/namespaces/"+ns.ID.String(), map[string]any{"description": "hello"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.Equal(t, "hello", decode[model.Namespace](t, resp.Body.Bytes()).Description)

	resp = e.api.Get("/v2/namespaces?limit=10")
	require.Equal(t, http.StatusOK, resp.Code)
	list := decode[httpapi.ListBody[model.Namespace]](t, resp.Body.Bytes())
	require.EqualValues(t, 1, list.Total)

	resp = e.api.Delete("/v2/namespaces/" + ns.ID.String())
	require.Equal(t, http.StatusNoContent, resp.Code)

	resp = e.api.Get("/v2/namespaces/" + ns.ID.String())
	require.Equal(t, http.StatusNotFound, resp.Code)
}

func TestValidation(t *testing.T) {
	e := setup(t)
	require.Equal(t, http.StatusUnprocessableEntity, e.api.Post("/v2/namespaces", map[string]any{}).Code)
	require.Equal(t, http.StatusUnprocessableEntity, e.api.Get("/v2/namespaces/not-a-uuid").Code)
}

func TestRunActionStartsWorkflowAndWorkerCanPatch(t *testing.T) {
	e := setup(t)

	ns := decode[model.Namespace](t, e.api.Post("/v2/namespaces", map[string]any{"name": "team-a"}).Body.Bytes())
	resp := e.api.Post("/v2/workspaces", map[string]any{"name": "infra", "namespace_id": ns.ID})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	ws := decode[model.Workspace](t, resp.Body.Bytes())
	require.EqualValues(t, "idle", ws.Status)

	resp = e.api.Post("/v2/workspaces/"+ws.ID.String()+"/actions", map[string]any{"type": "plan"})
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	action := decode[model.Action](t, resp.Body.Bytes())

	// Le workflow a été démarré dans le bon namespace, sur la bonne task queue.
	require.Len(t, e.starter.calls, 1)
	call := e.starter.calls[0]
	require.Equal(t, "team-a", call.Namespace)
	require.Equal(t, workflows.TaskQueueActions, call.Req.Workflow.TaskQueue)
	require.Equal(t, workflows.ActionWorkflowID(action.ID.String()), action.WorkflowID)
	require.Equal(t, "run-1", action.RunID)
	require.EqualValues(t, "pending", action.Status)

	// Le worker met à jour l'action via PATCH.
	resp = e.api.Patch("/v2/actions/"+action.ID.String(), map[string]any{"status": "succeeded", "output": "ok"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.EqualValues(t, "succeeded", decode[model.Action](t, resp.Body.Bytes()).Status)

	// Liste des actions du workspace.
	resp = e.api.Get("/v2/workspaces/" + ws.ID.String() + "/actions")
	require.Equal(t, http.StatusOK, resp.Code)
	require.EqualValues(t, 1, decode[httpapi.ListBody[model.Action]](t, resp.Body.Bytes()).Total)

	// Statut invalide refusé par l'enum.
	resp = e.api.Patch("/v2/actions/"+action.ID.String(), map[string]any{"status": "weird"})
	require.Equal(t, http.StatusUnprocessableEntity, resp.Code)
}

func TestRunActionUnknownWorkspace(t *testing.T) {
	e := setup(t)
	resp := e.api.Post("/v2/workspaces/00000000-0000-0000-0000-000000000001/actions", map[string]any{"type": "plan"})
	require.Equal(t, http.StatusNotFound, resp.Code)
}

func TestRunActionTemporalDown(t *testing.T) {
	e := setup(t)
	e.starter.err = errors.New("unavailable")

	ns := decode[model.Namespace](t, e.api.Post("/v2/namespaces", map[string]any{"name": "team-a"}).Body.Bytes())
	ws := decode[model.Workspace](t, e.api.Post("/v2/workspaces", map[string]any{"name": "w", "namespace_id": ns.ID}).Body.Bytes())

	resp := e.api.Post("/v2/workspaces/"+ws.ID.String()+"/actions", map[string]any{"type": "apply"})
	require.Equal(t, http.StatusBadGateway, resp.Code)
}

func TestWorkflowStatus(t *testing.T) {
	e := setup(t)

	resp := e.api.Get("/v2/workflows/action-x?namespace=team-a")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	st := decode[temporal.WorkflowState](t, resp.Body.Bytes())
	require.Equal(t, "Completed", st.Status)
	require.Equal(t, "done", st.Result)

	require.Equal(t, http.StatusNotFound, e.api.Get("/v2/workflows/missing?namespace=team-a").Code)
	require.Equal(t, http.StatusUnprocessableEntity, e.api.Get("/v2/workflows/action-x").Code) // namespace requis
}
