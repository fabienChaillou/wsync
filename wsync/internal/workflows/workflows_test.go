package workflows

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"example.com/wsync/internal/contracts"
)

func newEnv(t *testing.T) *testsuite.TestWorkflowEnvironment {
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	Register(env, &Activities{})
	// Les activités sont mockées : aucun git ni disque dans les tests.
	env.OnActivity(a.GitCheckout, mock.Anything, mock.Anything).Return(nil).Maybe()
	env.OnActivity(a.CopyTfFiles, mock.Anything, mock.Anything).Return(nil).Maybe()
	env.OnActivity(a.GitPull, mock.Anything, mock.Anything).Return(nil).Maybe()
	return env
}

func TestSwitchBranch_ThenGitPull(t *testing.T) {
	env := newEnv(t)
	env.ExecuteWorkflow(SwitchBranchWorkflow, contracts.SwitchBranchInput{
		WorkspaceID: "ws1", FromBranch: "main", ToBranch: "feat", PullAfter: true,
	})
	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	env.AssertActivityNumberOfCalls(t, "GitCheckout", 1)
	env.AssertActivityNumberOfCalls(t, "GitPull", 1) // via le workflow enfant
}

func TestSwitchBranch_WithoutPull(t *testing.T) {
	env := newEnv(t)
	env.ExecuteWorkflow(SwitchBranchWorkflow, contracts.SwitchBranchInput{
		WorkspaceID: "ws1", ToBranch: "feat", PullAfter: false,
	})
	require.NoError(t, env.GetWorkflowError())
	env.AssertActivityNumberOfCalls(t, "GitPull", 0)
}

func TestCopyTfstate_ThenGitPull(t *testing.T) {
	env := newEnv(t)
	env.ExecuteWorkflow(CopyTfstateAndTfvarsWorkflow, contracts.CopyTfstateAndTfvarsInput{
		WorkspaceID: "ws1", FromDirectory: "envs/dev", ToDirectory: "envs/prod", PullAfter: true,
	})
	require.NoError(t, env.GetWorkflowError())
	env.AssertActivityNumberOfCalls(t, "CopyTfFiles", 1)
	env.AssertActivityNumberOfCalls(t, "GitPull", 1)
}
