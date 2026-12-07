package wsync

import (
	"context"
	"errors"
	"reflect"
	"testing"

	c "example.com/wsync/internal/contracts"
)

// Fakes écrits à la main : pas besoin de Temporal ni de base de données.

type fakeRepo struct {
	ws      Workspace
	updated *[2]string
}

func (f *fakeRepo) Get(context.Context, string) (Workspace, error) { return f.ws, nil }
func (f *fakeRepo) UpdateVCS(_ context.Context, _ string, b, d string) error {
	f.updated = &[2]string{b, d}
	return nil
}

type fakeRunner struct {
	calls  []string
	failOn string
}

func (f *fakeRunner) Run(_ context.Context, _ string, wf string, _ any) error {
	f.calls = append(f.calls, wf)
	if wf == f.failOn {
		return errors.New("boom")
	}
	return nil
}

func TestSync_RunsSequentiallyAndUpdatesDB(t *testing.T) {
	repo := &fakeRepo{ws: ws}
	runner := &fakeRunner{}
	svc := &Service{Repo: repo, Runner: runner}

	done, err := svc.Sync(context.Background(), "ws1", SyncRequest{"feat", "envs/prod"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{c.SwitchBranchWorkflow, c.CopyTfstateAndTfvarsWorkflow, c.GitPullWorkflow}
	if !reflect.DeepEqual(runner.calls, want) || !reflect.DeepEqual(done, want) {
		t.Fatalf("calls=%v done=%v", runner.calls, done)
	}
	if repo.updated == nil || *repo.updated != [2]string{"feat", "envs/prod"} {
		t.Fatalf("DB non mise à jour: %v", repo.updated)
	}
}

func TestSync_StopsOnFirstErrorAndDoesNotUpdate(t *testing.T) {
	repo := &fakeRepo{ws: ws}
	runner := &fakeRunner{failOn: c.SwitchBranchWorkflow}
	svc := &Service{Repo: repo, Runner: runner}

	_, err := svc.Sync(context.Background(), "ws1", SyncRequest{"feat", "envs/prod"})
	if err == nil {
		t.Fatal("erreur attendue")
	}
	if len(runner.calls) != 1 {
		t.Fatalf("les workflows suivants ne doivent pas être lancés: %v", runner.calls)
	}
	if repo.updated != nil {
		t.Fatal("la DB ne doit pas être mise à jour en cas d'échec")
	}
}

func TestSync_NoChange_NoUpdate(t *testing.T) {
	repo := &fakeRepo{ws: ws}
	svc := &Service{Repo: repo, Runner: &fakeRunner{}}
	if _, err := svc.Sync(context.Background(), "ws1", SyncRequest{}); err != nil {
		t.Fatal(err)
	}
	if repo.updated != nil {
		t.Fatal("pas de mise à jour attendue")
	}
}
