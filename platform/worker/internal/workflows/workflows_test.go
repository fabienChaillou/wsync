package workflows

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/fabienChaillou/platform/shared/contracts"
	wf "github.com/fabienChaillou/platform/shared/workflows"
	"github.com/fabienChaillou/platform/worker/internal/activities"
	"github.com/fabienChaillou/platform/worker/internal/executor"
)

// fakeAPI enregistre les patchs reçus.
type fakeAPI struct {
	mu         sync.Mutex
	actions    []contracts.ActionPatch
	workspaces []contracts.WorkspacePatch
}

func (f *fakeAPI) UpdateAction(_ context.Context, _ string, p contracts.ActionPatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actions = append(f.actions, p)
	return nil
}

func (f *fakeAPI) UpdateWorkspace(_ context.Context, _ string, p contracts.WorkspacePatch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.workspaces = append(f.workspaces, p)
	return nil
}

func (f *fakeAPI) ListVariables(context.Context, string) (map[string]string, error) {
	return map[string]string{"region": "eu-west-3"}, nil
}

type failingExec struct{}

func (failingExec) Run(context.Context, executor.Request) (string, error) {
	return "", errors.New("terraform exploded")
}

func newEnv(api *fakeAPI, exec executor.Executor) *testsuite.TestWorkflowEnvironment {
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	env.RegisterActivity(&activities.Activities{API: api, Exec: exec})
	return env
}

func TestRunActionSuccess(t *testing.T) {
	api := &fakeAPI{}
	env := newEnv(api, executor.Echo{})

	env.ExecuteWorkflow(RunAction, wf.RunActionInput{ActionID: "a1", WorkspaceID: "w1", Namespace: "ns", Type: contracts.ActionPlan})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var res wf.RunActionResult
	require.NoError(t, env.GetWorkflowResult(&res))
	require.Contains(t, res.Output, "region")

	require.Len(t, api.actions, 2)
	require.Equal(t, contracts.ActionRunning, *api.actions[0].Status)
	require.Equal(t, contracts.ActionSucceeded, *api.actions[1].Status)
	require.Equal(t, contracts.WorkspaceIdle, *api.workspaces[len(api.workspaces)-1].Status)
}

func TestRunActionFailureIsRecorded(t *testing.T) {
	api := &fakeAPI{}
	env := newEnv(api, failingExec{})

	env.ExecuteWorkflow(RunAction, wf.RunActionInput{ActionID: "a1", WorkspaceID: "w1", Type: contracts.ActionApply})

	require.True(t, env.IsWorkflowCompleted())
	require.Error(t, env.GetWorkflowError())

	last := api.actions[len(api.actions)-1]
	require.Equal(t, contracts.ActionFailed, *last.Status)
	require.Contains(t, *last.Error, "terraform exploded")
	require.Equal(t, contracts.WorkspaceErrored, *api.workspaces[len(api.workspaces)-1].Status)
}

// Garde-fou : chaque workflow du catalogue partagé a une implémentation.
func TestEveryCatalogWorkflowIsImplemented(t *testing.T) {
	impls := Implementations()
	for _, d := range wf.All() {
		require.Contains(t, impls, d.Name, "workflow %s declared in shared but not implemented", d.Name)
	}
}
