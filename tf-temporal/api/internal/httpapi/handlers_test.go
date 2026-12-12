package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/example/terraform-api/internal/model"
	"github.com/example/terraform-api/internal/runs"
)

type fakeService struct {
	gotReq    model.RunRequest
	gotID     string
	startRes  model.StartResult
	startErr  error
	status    model.RunStatus
	statusErr error
	calls     int
}

func (f *fakeService) Start(_ context.Context, req model.RunRequest) (model.StartResult, error) {
	f.calls++
	f.gotReq = req
	return f.startRes, f.startErr
}

func (f *fakeService) Status(_ context.Context, id string) (model.RunStatus, error) {
	f.calls++
	f.gotID = id
	return f.status, f.statusErr
}

func newTestAPI(t *testing.T, svc RunService) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t)
	Register(api, svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return api
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(body, &v), string(body))
	return v
}

func TestCreateRun_Accepted(t *testing.T) {
	svc := &fakeService{startRes: model.StartResult{WorkflowID: "terraform-abc", RunID: "run-1"}}
	api := newTestAPI(t, svc)

	resp := api.Post("/runs", map[string]any{
		"variables": map[string]string{"pet_prefix": "dev", "pet_length": "3"},
		"plan_only": true,
	})

	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	assert.Equal(t, "/runs/terraform-abc", resp.Header().Get("Location"))
	body := decode[CreateRunBody](t, resp.Body.Bytes())
	assert.Equal(t, CreateRunBody{WorkflowID: "terraform-abc", RunID: "run-1", StatusURL: "/runs/terraform-abc"}, body)
	assert.Equal(t, model.RunRequest{Variables: map[string]string{"pet_prefix": "dev", "pet_length": "3"}, PlanOnly: true}, svc.gotReq)
}

func TestCreateRun_EmptyBodyObject(t *testing.T) {
	svc := &fakeService{startRes: model.StartResult{WorkflowID: "terraform-abc", RunID: "run-1"}}
	resp := newTestAPI(t, svc).Post("/runs", map[string]any{})
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
}

func TestCreateRun_InvalidVariableName(t *testing.T) {
	svc := &fakeService{}
	resp := newTestAPI(t, svc).Post("/runs", map[string]any{
		"variables": map[string]string{"bad name": "x"},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	assert.Zero(t, svc.calls, "temporal must not be called")
}

func TestCreateRun_WrongTypes(t *testing.T) {
	svc := &fakeService{}
	resp := newTestAPI(t, svc).Post("/runs", map[string]any{
		"variables": map[string]any{"pet_length": 3}, // doit être une chaîne
		"plan_only": "yes",
	})
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	assert.Zero(t, svc.calls)
}

func TestCreateRun_TemporalError(t *testing.T) {
	svc := &fakeService{startErr: errors.New("connection refused")}
	resp := newTestAPI(t, svc).Post("/runs", map[string]any{})
	assert.Equal(t, http.StatusBadGateway, resp.Code)
	assert.NotContains(t, resp.Body.String(), "connection refused", "internal errors must not leak")
}

func TestGetRun_Completed(t *testing.T) {
	svc := &fakeService{status: model.RunStatus{
		WorkflowID: "terraform-abc",
		RunID:      "run-1",
		Status:     model.StatusCompleted,
		Result: &model.WorkflowResult{
			Applied: true,
			Steps:   []model.StepResult{{Step: "init"}, {Step: "plan"}, {Step: "apply"}},
			Outputs: map[string]any{"pet_name": "dev-cat"},
		},
	}}
	resp := newTestAPI(t, svc).Get("/runs/terraform-abc")

	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Equal(t, "terraform-abc", svc.gotID)
	st := decode[model.RunStatus](t, resp.Body.Bytes())
	assert.Equal(t, model.StatusCompleted, st.Status)
	require.NotNil(t, st.Result)
	assert.Len(t, st.Result.Steps, 3)
	assert.Equal(t, "dev-cat", st.Result.Outputs["pet_name"])
}

func TestGetRun_Failed(t *testing.T) {
	runErr := &model.RunError{
		Message:   "terraform plan failed: exit status 1",
		Type:      "TerraformError",
		Activity:  "Plan",
		Retryable: true,
		Details:   []string{"Error: Value for undeclared variable", "A variable named \"property1\"…"},
	}
	svc := &fakeService{status: model.RunStatus{WorkflowID: "terraform-abc", Status: model.StatusFailed, Error: runErr}}
	resp := newTestAPI(t, svc).Get("/runs/terraform-abc")

	require.Equal(t, http.StatusOK, resp.Code)
	st := decode[model.RunStatus](t, resp.Body.Bytes())
	assert.Equal(t, model.StatusFailed, st.Status)
	assert.Equal(t, runErr, st.Error)
	assert.Contains(t, resp.Body.String(), `"details":["Error: Value for undeclared variable"`)
}

func TestGetRun_NotFound(t *testing.T) {
	svc := &fakeService{statusErr: runs.ErrNotFound}
	resp := newTestAPI(t, svc).Get("/runs/terraform-unknown")
	assert.Equal(t, http.StatusNotFound, resp.Code)
}

func TestGetRun_TemporalError(t *testing.T) {
	svc := &fakeService{statusErr: fmt.Errorf("describe: %w", errors.New("unavailable"))}
	resp := newTestAPI(t, svc).Get("/runs/terraform-abc")
	assert.Equal(t, http.StatusBadGateway, resp.Code)
}

func TestGetRun_InvalidID(t *testing.T) {
	svc := &fakeService{}
	resp := newTestAPI(t, svc).Get("/runs/bad.id")
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	assert.Zero(t, svc.calls)
}

func TestOpenAPI_ContainsOperations(t *testing.T) {
	_, api := humatest.New(t)
	Register(api, &fakeService{}, nil)
	paths := api.OpenAPI().Paths
	require.Contains(t, paths, "/runs")
	require.Contains(t, paths, "/runs/{workflowId}")
	assert.NotNil(t, paths["/runs"].Post)
	assert.NotNil(t, paths["/runs/{workflowId}"].Get)
}
