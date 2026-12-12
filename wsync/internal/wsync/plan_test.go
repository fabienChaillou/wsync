package wsync

import (
	"reflect"
	"testing"

	c "example.com/wsync/internal/contracts"
)

var before = Workspace{ID: "ws1", RepoURL: "git@x:repo.git", VCSBranch: "main", VCSDirectory: "envs/dev"}

func with(branch, dir string) Workspace {
	w := before
	w.VCSBranch, w.VCSDirectory = branch, dir
	return w
}

func names(steps []Step) []string {
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.Workflow
	}
	return out
}

func TestPlan(t *testing.T) {
	tests := []struct {
		name  string
		after Workspace
		want  []string
	}{
		{"rien ne change (historique)", before, []string{c.GitPullWorkflow}},
		{"branche", with("feat", "envs/dev"), []string{c.SwitchBranchWorkflow}},
		{"dossier", with("main", "envs/prod"), []string{c.CopyTfstateAndTfvarsWorkflow}},
		{"les deux", with("feat", "envs/prod"),
			[]string{c.SwitchBranchWorkflow, c.CopyTfstateAndTfvarsWorkflow, c.GitPullWorkflow}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names(Plan(before, tt.after)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Non-régression : sans changement de branche/dossier, l'input du workflow
// existant est strictement celui d'avant l'évolution.
func TestPlan_NoChange_SameInputAsBefore(t *testing.T) {
	got := Plan(before, before)[0].Input
	want := c.GitPullInput{WorkspaceID: "ws1", RepoURL: before.RepoURL, Branch: "main", Directory: "envs/dev"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestPlan_BranchOnly(t *testing.T) {
	in := Plan(before, with("feat", "envs/dev"))[0].Input.(c.SwitchBranchInput)
	if !in.PullAfter || in.FromBranch != "main" || in.ToBranch != "feat" {
		t.Fatalf("input inattendu: %+v", in)
	}
}

func TestPlan_DirectoryOnly(t *testing.T) {
	in := Plan(before, with("main", "envs/prod"))[0].Input.(c.CopyTfstateAndTfvarsInput)
	want := c.CopyTfstateAndTfvarsInput{
		WorkspaceID: "ws1", RepoURL: before.RepoURL, Branch: "main",
		FromDirectory: "envs/dev", ToDirectory: "envs/prod", PullAfter: true,
	}
	if in != want {
		t.Fatalf("got %+v, want %+v", in, want)
	}
}

func TestPlan_Both_SinglePullAtTheEnd(t *testing.T) {
	steps := Plan(before, with("feat", "envs/prod"))
	if steps[0].Input.(c.SwitchBranchInput).PullAfter ||
		steps[1].Input.(c.CopyTfstateAndTfvarsInput).PullAfter {
		t.Fatal("pas de pull dans les workflows quand le serveur enchaîne les 3")
	}
	if b := steps[1].Input.(c.CopyTfstateAndTfvarsInput).Branch; b != "feat" {
		t.Fatalf("copie sur la mauvaise branche: %q", b)
	}
	pull := steps[2].Input.(c.GitPullInput)
	if pull.Branch != "feat" || pull.Directory != "envs/prod" {
		t.Fatalf("pull final inattendu: %+v", pull)
	}
}

func TestToSyncPlan(t *testing.T) {
	p := ToSyncPlan(Plan(before, with("main", "envs/prod")))
	if p.SwitchBranch != nil || p.GitPull != nil || p.CopyTf == nil || p.CopyTf.ToDirectory != "envs/prod" {
		t.Fatalf("plan inattendu: %+v", p)
	}
}
