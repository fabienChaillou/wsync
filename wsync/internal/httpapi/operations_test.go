package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"

	c "example.com/wsync/internal/contracts"
	"example.com/wsync/internal/wsync"
)

type fakeGetter struct {
	op           wsync.Operation
	err          error
	gotWS, gotOp string
}

func (f *fakeGetter) GetOperation(_ context.Context, ws, op string) (wsync.Operation, error) {
	f.gotWS, f.gotOp = ws, op
	return f.op, f.err
}

func TestGetOperation_ReturnsStepsWithErrors(t *testing.T) {
	steps := []c.StepStatus{
		{Workflow: c.SwitchBranchWorkflow, Status: c.StepSucceeded},
		{Workflow: c.CopyTfstateAndTfvarsWorkflow, Status: c.StepFailed, Error: "no tfstate"},
		{Workflow: c.GitPullWorkflow, Status: c.StepSkipped},
	}
	fg := &fakeGetter{op: wsync.Operation{
		ID: "ws1-sync-1", Status: wsync.OpFailed, Error: "CopyTfstateAndTfvarsWorkflow: no tfstate", Steps: steps,
	}}
	_, api := humatest.New(t)
	RegisterGetOperation(api, fg)

	resp := api.Get("/workspaces/ws1/operations/ws1-sync-1")

	if resp.Code != http.StatusOK {
		t.Fatalf("status %d: %s", resp.Code, resp.Body.String())
	}
	if fg.gotWS != "ws1" || fg.gotOp != "ws1-sync-1" {
		t.Fatalf("paramètres: %s %s", fg.gotWS, fg.gotOp)
	}
	var body OperationBody
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "failed" || body.Error == "" || !reflect.DeepEqual(body.Steps, steps) {
		t.Fatalf("body: %+v", body)
	}
}

func TestGetOperation_Running(t *testing.T) {
	_, api := humatest.New(t)
	RegisterGetOperation(api, &fakeGetter{op: wsync.Operation{
		ID: "ws1-sync-1", Status: wsync.OpRunning,
		Steps: []c.StepStatus{{Workflow: c.GitPullWorkflow, Status: c.StepRunning}},
	}})

	resp := api.Get("/workspaces/ws1/operations/ws1-sync-1")
	var body OperationBody
	_ = json.Unmarshal(resp.Body.Bytes(), &body)
	if resp.Code != http.StatusOK || body.Status != "running" || body.Error != "" {
		t.Fatalf("status %d body %+v", resp.Code, body)
	}
}

func TestGetOperation_NotFound(t *testing.T) {
	_, api := humatest.New(t)
	RegisterGetOperation(api, &fakeGetter{err: wsync.ErrOperationNotFound})

	if resp := api.Get("/workspaces/ws1/operations/ws2-sync-1"); resp.Code != http.StatusNotFound {
		t.Fatalf("status %d", resp.Code)
	}
}

func TestGetOperation_InternalError(t *testing.T) {
	_, api := humatest.New(t)
	RegisterGetOperation(api, &fakeGetter{err: errors.New("temporal down")})

	if resp := api.Get("/workspaces/ws1/operations/ws1-sync-1"); resp.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", resp.Code)
	}
}
