package workflows

import (
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	c "example.com/wsync/internal/contracts"
)

// Plan "les deux changent" : 3 étapes, un seul pull à la fin.
var fullPlan = c.SyncPlan{
	SwitchBranch: &c.SwitchBranchInput{WorkspaceID: "ws1", FromBranch: "main", ToBranch: "feat"},
	CopyTf:       &c.CopyTfstateAndTfvarsInput{WorkspaceID: "ws1", FromDirectory: "envs/dev", ToDirectory: "envs/prod"},
	GitPull:      &c.GitPullInput{WorkspaceID: "ws1", Branch: "feat", Directory: "envs/prod"},
}

func newParentEnv() *testsuite.TestWorkflowEnvironment {
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	Register(env, &Activities{})
	return env
}

func result(t *testing.T, env *testsuite.TestWorkflowEnvironment) []c.StepStatus {
	t.Helper()
	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var steps []c.StepStatus
	require.NoError(t, env.GetWorkflowResult(&steps))
	return steps
}

func TestUpdateWorkspace_AllSucceed(t *testing.T) {
	env := newParentEnv()
	env.OnActivity(a.GitCheckout, mock.Anything, mock.Anything).Return(nil)
	env.OnActivity(a.CopyTfFiles, mock.Anything, mock.Anything).Return(nil)
	env.OnActivity(a.GitPull, mock.Anything, mock.Anything).Return(nil)

	env.ExecuteWorkflow(UpdateWorkspaceWorkflow, fullPlan)

	require.Equal(t, []c.StepStatus{
		{Workflow: c.SwitchBranchWorkflow, Status: c.StepSucceeded},
		{Workflow: c.CopyTfstateAndTfvarsWorkflow, Status: c.StepSucceeded},
		{Workflow: c.GitPullWorkflow, Status: c.StepSucceeded},
	}, result(t, env))
	env.AssertActivityNumberOfCalls(t, "GitPull", 1)
}

func TestUpdateWorkspace_StepFails_NextOnesSkipped(t *testing.T) {
	env := newParentEnv()
	env.OnActivity(a.GitCheckout, mock.Anything, mock.Anything).Return(nil)
	env.OnActivity(a.CopyTfFiles, mock.Anything, mock.Anything).
		Return(temporal.NewNonRetryableApplicationError("tfstate introuvable", "CopyError", nil))

	env.ExecuteWorkflow(UpdateWorkspaceWorkflow, fullPlan)

	steps := result(t, env)
	require.Equal(t, c.StepSucceeded, steps[0].Status)
	require.Equal(t, c.StepFailed, steps[1].Status)
	require.Contains(t, steps[1].Error, "tfstate introuvable")
	require.NotContains(t, steps[1].Error, "child workflow", "message utilisateur sans la chaîne Temporal")
	require.Equal(t, c.StepSkipped, steps[2].Status)
	env.AssertActivityNumberOfCalls(t, "GitPull", 0)
}

func TestUpdateWorkspace_NoChange_OnlyExistingPull(t *testing.T) {
	env := newParentEnv()
	env.OnActivity(a.GitPull, mock.Anything, mock.Anything).Return(nil)

	env.ExecuteWorkflow(UpdateWorkspaceWorkflow, c.SyncPlan{GitPull: fullPlan.GitPull})

	require.Equal(t, []c.StepStatus{{Workflow: c.GitPullWorkflow, Status: c.StepSucceeded}}, result(t, env))
}

// La query renvoie l'avancement PENDANT l'exécution (workflows longs).
func TestUpdateWorkspace_ProgressQueryWhileRunning(t *testing.T) {
	env := newParentEnv()
	env.OnActivity(a.GitCheckout, mock.Anything, mock.Anything).Return(nil)
	env.OnActivity(a.CopyTfFiles, mock.Anything, mock.Anything).After(10 * time.Minute).Return(nil)
	env.OnActivity(a.GitPull, mock.Anything, mock.Anything).Return(nil)

	var during []c.StepStatus
	env.RegisterDelayedCallback(func() {
		v, err := env.QueryWorkflow(c.ProgressQuery)
		require.NoError(t, err)
		require.NoError(t, v.Get(&during))
	}, time.Minute)

	env.ExecuteWorkflow(UpdateWorkspaceWorkflow, fullPlan)

	require.Equal(t, []c.StepStatus{
		{Workflow: c.SwitchBranchWorkflow, Status: c.StepSucceeded},
		{Workflow: c.CopyTfstateAndTfvarsWorkflow, Status: c.StepRunning},
		{Workflow: c.GitPullWorkflow, Status: c.StepPending},
	}, during)
	result(t, env)
}
