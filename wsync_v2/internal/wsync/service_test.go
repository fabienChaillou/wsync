package wsync

import (
	"context"
	"errors"
	"reflect"
	"testing"

	c "example.com/wsync/internal/contracts"
)

// Fake en mémoire : simule la logique d'update existante (vide = inchangé).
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

type call struct {
	wf    string
	input any
}

type fakeRunner struct {
	calls  []call
	failOn string
}

func (f *fakeRunner) Run(_ context.Context, _ string, wf string, in any) error {
	f.calls = append(f.calls, call{wf, in})
	if wf == f.failOn {
		return errors.New("boom")
	}
	return nil
}

// Non-régression du flux existant : update en base + un seul GitPull, même input qu'avant.
func TestUpdateAndSync_ExistingBehaviourUnchanged(t *testing.T) {
	repo := &fakeRepo{ws: before}
	runner := &fakeRunner{}
	svc := &Service{Repo: repo, Runner: runner}

	if _, err := svc.UpdateAndSync(context.Background(), "ws1", UpdateRequest{}); err != nil {
		t.Fatal(err)
	}
	want := []call{{c.GitPullWorkflow, c.GitPullInput{
		WorkspaceID: "ws1", RepoURL: before.RepoURL, Branch: "main", Directory: "envs/dev",
	}}}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("got %+v", runner.calls)
	}
}

func TestUpdateAndSync_BothChange_ThreeWorkflowsInOrder(t *testing.T) {
	repo := &fakeRepo{ws: before}
	runner := &fakeRunner{}
	svc := &Service{Repo: repo, Runner: runner}

	done, err := svc.UpdateAndSync(context.Background(), "ws1", UpdateRequest{"feat", "envs/prod"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{c.SwitchBranchWorkflow, c.CopyTfstateAndTfvarsWorkflow, c.GitPullWorkflow}
	if !reflect.DeepEqual(done, want) {
		t.Fatalf("got %v", done)
	}
	if repo.ws.VCSBranch != "feat" || repo.ws.VCSDirectory != "envs/prod" {
		t.Fatalf("DB non mise à jour: %+v", repo.ws)
	}
}

func TestUpdateAndSync_StopsOnFirstError(t *testing.T) {
	runner := &fakeRunner{failOn: c.SwitchBranchWorkflow}
	svc := &Service{Repo: &fakeRepo{ws: before}, Runner: runner}

	if _, err := svc.UpdateAndSync(context.Background(), "ws1", UpdateRequest{"feat", "envs/prod"}); err == nil {
		t.Fatal("erreur attendue")
	}
	if len(runner.calls) != 1 {
		t.Fatalf("les workflows suivants ne doivent pas partir: %+v", runner.calls)
	}
}
