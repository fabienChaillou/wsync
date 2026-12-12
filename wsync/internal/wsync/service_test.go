package wsync

import (
	"context"
	"errors"
	"reflect"
	"testing"

	c "example.com/wsync/internal/contracts"
)

// ---- Fakes ----

type fakeRepo struct{ ws Workspace }

func (f *fakeRepo) Get(context.Context, string) (Workspace, error) { return f.ws, nil }
func (f *fakeRepo) Update(_ context.Context, _ string, r UpdateRequest) (Workspace, error) {
	if r.VCSBranch != "" {
		f.ws.VCSBranch = r.VCSBranch
	}
	if r.VCSDirectory != "" {
		f.ws.VCSDirectory = r.VCSDirectory
	}
	return f.ws, nil
}

type fakeStarter struct {
	id, workflow string
	input        any
	err          error
}

func (f *fakeStarter) Start(_ context.Context, id, wf string, in any) error {
	f.id, f.workflow, f.input = id, wf, in
	return f.err
}

type fakeReader struct {
	raw    RawOperation
	err    error
	called bool
}

func (f *fakeReader) Read(context.Context, string) (RawOperation, error) {
	f.called = true
	return f.raw, f.err
}

func newService(st *fakeStarter, rd *fakeReader) *Service {
	return &Service{
		Repo: &fakeRepo{ws: before}, Workflows: st, Operations: rd,
		NewOperationID: func(ws string) string { return ws + "-sync-1" },
	}
}

// ---- UpdateAndSync ----

func TestUpdateAndSync_NoChange_StartsParentWithExistingPullOnly(t *testing.T) {
	st := &fakeStarter{}
	opID, err := newService(st, nil).UpdateAndSync(context.Background(), "ws1", UpdateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if opID != "ws1-sync-1" || st.id != opID || st.workflow != c.UpdateWorkspaceWorkflow {
		t.Fatalf("démarrage inattendu: opID=%s %+v", opID, st)
	}
	want := c.SyncPlan{GitPull: &c.GitPullInput{
		WorkspaceID: "ws1", RepoURL: before.RepoURL, Branch: "main", Directory: "envs/dev",
	}}
	if !reflect.DeepEqual(st.input, want) {
		t.Fatalf("plan: %+v", st.input)
	}
}

func TestUpdateAndSync_BothChange_PlanHasThreeSteps(t *testing.T) {
	st := &fakeStarter{}
	if _, err := newService(st, nil).UpdateAndSync(context.Background(), "ws1", UpdateRequest{"feat", "envs/prod"}); err != nil {
		t.Fatal(err)
	}
	p := st.input.(c.SyncPlan)
	if p.SwitchBranch == nil || p.CopyTf == nil || p.GitPull == nil {
		t.Fatalf("3 étapes attendues: %+v", p)
	}
	if p.SwitchBranch.PullAfter || p.CopyTf.PullAfter {
		t.Fatal("un seul pull attendu, à la fin")
	}
}

func TestUpdateAndSync_StartError(t *testing.T) {
	st := &fakeStarter{err: errors.New("temporal down")}
	if _, err := newService(st, nil).UpdateAndSync(context.Background(), "ws1", UpdateRequest{}); err == nil {
		t.Fatal("erreur attendue")
	}
}

// ---- GetOperation ----

func TestGetOperation(t *testing.T) {
	ok := c.StepStatus{Workflow: c.SwitchBranchWorkflow, Status: c.StepSucceeded}
	ko := c.StepStatus{Workflow: c.CopyTfstateAndTfvarsWorkflow, Status: c.StepFailed, Error: "no tfstate"}
	run := c.StepStatus{Workflow: c.CopyTfstateAndTfvarsWorkflow, Status: c.StepRunning}

	tests := []struct {
		name       string
		raw        RawOperation
		wantStatus string
		wantErr    string
	}{
		{"en cours", RawOperation{ExecRunning, []c.StepStatus{ok, run}}, OpRunning, ""},
		{"succès", RawOperation{ExecCompleted, []c.StepStatus{ok}}, OpSucceeded, ""},
		{"étape en échec", RawOperation{ExecCompleted, []c.StepStatus{ok, ko}}, OpFailed,
			c.CopyTfstateAndTfvarsWorkflow + ": no tfstate"},
		{"terminé de force", RawOperation{Execution: ExecTerminated}, OpFailed, "workflow terminated"},
		{"timeout", RawOperation{Execution: ExecTimedOut}, OpFailed, "workflow timed_out"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op, err := newService(nil, &fakeReader{raw: tt.raw}).
				GetOperation(context.Background(), "ws1", "ws1-sync-1")
			if err != nil {
				t.Fatal(err)
			}
			if op.Status != tt.wantStatus || op.Error != tt.wantErr || op.ID != "ws1-sync-1" {
				t.Fatalf("got %+v", op)
			}
			if op.Steps == nil {
				t.Fatal("steps ne doit jamais être nil (JSON [] et pas null)")
			}
		})
	}
}

func TestGetOperation_OtherWorkspace_NotFoundWithoutCallingTemporal(t *testing.T) {
	rd := &fakeReader{}
	_, err := newService(nil, rd).GetOperation(context.Background(), "ws1", "ws2-sync-1")
	if !errors.Is(err, ErrOperationNotFound) {
		t.Fatalf("got %v", err)
	}
	if rd.called {
		t.Fatal("Temporal ne doit pas être interrogé")
	}
}

func TestGetOperation_UnknownID(t *testing.T) {
	rd := &fakeReader{err: ErrOperationNotFound}
	_, err := newService(nil, rd).GetOperation(context.Background(), "ws1", "ws1-sync-404")
	if !errors.Is(err, ErrOperationNotFound) {
		t.Fatalf("got %v", err)
	}
}
