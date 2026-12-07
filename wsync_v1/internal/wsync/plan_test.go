package wsync

import (
	"reflect"
	"testing"

	c "example.com/wsync/internal/contracts"
)

var ws = Workspace{ID: "ws1", RepoURL: "git@x:repo.git", VCSBranch: "main", VCSDirectory: "envs/dev"}

func names(steps []Step) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.Workflow
	}
	return out
}

func TestPlan(t *testing.T) {
	tests := []struct {
		name string
		req  SyncRequest
		want []string
	}{
		{"rien ne change", SyncRequest{}, []string{c.GitPullWorkflow}},
		{"mêmes valeurs", SyncRequest{"main", "envs/dev"}, []string{c.GitPullWorkflow}},
		{"branche", SyncRequest{VCSBranch: "feat"}, []string{c.SwitchBranchWorkflow}},
		{"dossier", SyncRequest{VCSDirectory: "envs/prod"}, []string{c.CopyTfstateAndTfvarsWorkflow}},
		{"les deux", SyncRequest{"feat", "envs/prod"},
			[]string{c.SwitchBranchWorkflow, c.CopyTfstateAndTfvarsWorkflow, c.GitPullWorkflow}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names(Plan(ws, tt.req)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPlan_BranchOnly_PullsInside(t *testing.T) {
	in := Plan(ws, SyncRequest{VCSBranch: "feat"})[0].Input.(c.SwitchBranchInput)
	if !in.PullAfter || in.FromBranch != "main" || in.ToBranch != "feat" {
		t.Fatalf("input inattendu: %+v", in)
	}
}

func TestPlan_DirectoryOnly_PullsInside(t *testing.T) {
	in := Plan(ws, SyncRequest{VCSDirectory: "envs/prod"})[0].Input.(c.CopyTfstateAndTfvarsInput)
	want := c.CopyTfstateAndTfvarsInput{
		WorkspaceID: "ws1", RepoURL: ws.RepoURL, Branch: "main",
		FromDirectory: "envs/dev", ToDirectory: "envs/prod", PullAfter: true,
	}
	if in != want {
		t.Fatalf("got %+v, want %+v", in, want)
	}
}

func TestPlan_Both_HandlerDoesSinglePull(t *testing.T) {
	steps := Plan(ws, SyncRequest{"feat", "envs/prod"})
	if steps[0].Input.(c.SwitchBranchInput).PullAfter ||
		steps[1].Input.(c.CopyTfstateAndTfvarsInput).PullAfter {
		t.Fatal("aucun pull ne doit être fait dans les workflows quand le handler enchaîne")
	}
	cp := steps[1].Input.(c.CopyTfstateAndTfvarsInput)
	if cp.Branch != "feat" {
		t.Fatalf("la copie doit se faire sur la nouvelle branche, got %q", cp.Branch)
	}
	pull := steps[2].Input.(c.GitPullInput)
	if pull.Branch != "feat" || pull.Directory != "envs/prod" {
		t.Fatalf("pull final inattendu: %+v", pull)
	}
}
