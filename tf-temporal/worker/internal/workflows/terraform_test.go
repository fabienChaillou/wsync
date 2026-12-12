package workflows

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/example/terraform-worker/internal/activities"
)

const (
	testWorkflowID = "terraform-test-1"
	testDir        = "/work/terraform-test-1"
)

func newEnv(t *testing.T) (*testsuite.TestWorkflowEnvironment, *activities.Activities) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: testWorkflowID})
	a := &activities.Activities{}
	env.RegisterActivity(a)
	t.Cleanup(func() { env.AssertExpectations(t) })
	return env, a
}

func ok(step string) activities.StepResult {
	return activities.StepResult{Step: step, Stdout: step + " ok"}
}

func TestTerraformWorkflow_InitPlanApply(t *testing.T) {
	env, a := newEnv(t)
	vars := map[string]string{"pet_prefix": "dev", "pet_length": "3"}

	env.OnActivity(a.PrepareWorkspace, mock.Anything, testWorkflowID).Return(testDir, nil).Once()
	env.OnActivity(a.Init, mock.Anything, testDir).Return(ok("init"), nil).Once()
	env.OnActivity(a.Plan, mock.Anything, activities.PlanInput{Dir: testDir, Variables: vars}).Return(ok("plan"), nil).Once()
	env.OnActivity(a.Apply, mock.Anything, testDir).Return(ok("apply"), nil).Once()
	env.OnActivity(a.Output, mock.Anything, testDir).Return(map[string]any{"pet_name": "dev-happy-cat"}, nil).Once()

	env.ExecuteWorkflow(TerraformWorkflow, Input{Variables: vars})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	var res Result
	require.NoError(t, env.GetWorkflowResult(&res))
	assert.True(t, res.Applied)
	assert.Equal(t, testDir, res.WorkspaceDir)
	require.Len(t, res.Steps, 3)
	assert.Equal(t, []string{"init", "plan", "apply"}, []string{res.Steps[0].Step, res.Steps[1].Step, res.Steps[2].Step})
	assert.Equal(t, "dev-happy-cat", res.Outputs["pet_name"])
}

func TestTerraformWorkflow_PlanOnly(t *testing.T) {
	env, a := newEnv(t)

	env.OnActivity(a.PrepareWorkspace, mock.Anything, testWorkflowID).Return(testDir, nil).Once()
	env.OnActivity(a.Init, mock.Anything, testDir).Return(ok("init"), nil).Once()
	env.OnActivity(a.Plan, mock.Anything, mock.Anything).Return(ok("plan"), nil).Once()
	// Apply et Output ne sont pas mockés : s'ils étaient appelés, la vraie
	// implémentation (sans Runner) échouerait et le test aussi.

	env.ExecuteWorkflow(TerraformWorkflow, Input{PlanOnly: true})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var res Result
	require.NoError(t, env.GetWorkflowResult(&res))
	assert.False(t, res.Applied)
	assert.Len(t, res.Steps, 2)
	assert.Nil(t, res.Outputs)
}

func TestTerraformWorkflow_InvalidVariables(t *testing.T) {
	env, _ := newEnv(t)

	env.ExecuteWorkflow(TerraformWorkflow, Input{Variables: map[string]string{"bad name": "x"}})

	require.True(t, env.IsWorkflowCompleted())
	err := env.GetWorkflowError()
	require.Error(t, err)
	var appErr *temporal.ApplicationError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, activities.ErrTypeInvalidInput, appErr.Type())
}

func TestTerraformWorkflow_PlanFailureStopsWorkflow(t *testing.T) {
	env, a := newEnv(t)

	env.OnActivity(a.PrepareWorkspace, mock.Anything, testWorkflowID).Return(testDir, nil).Once()
	env.OnActivity(a.Init, mock.Anything, testDir).Return(ok("init"), nil).Once()
	env.OnActivity(a.Plan, mock.Anything, mock.Anything).Return(activities.StepResult{},
		temporal.NewNonRetryableApplicationError("terraform plan failed: Error: Invalid value", activities.ErrTypeTerraform, nil)).Once()

	env.ExecuteWorkflow(TerraformWorkflow, Input{})

	require.True(t, env.IsWorkflowCompleted())
	err := env.GetWorkflowError()
	require.Error(t, err)
	var appErr *temporal.ApplicationError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, activities.ErrTypeTerraform, appErr.Type())
	assert.Contains(t, appErr.Error(), "Invalid value")
}

func TestTerraformWorkflow_InitIsRetried(t *testing.T) {
	env, a := newEnv(t)

	env.OnActivity(a.PrepareWorkspace, mock.Anything, testWorkflowID).Return(testDir, nil).Once()
	env.OnActivity(a.Init, mock.Anything, testDir).Return(activities.StepResult{},
		temporal.NewApplicationError("registry timeout", activities.ErrTypeTerraform)).Once()
	env.OnActivity(a.Init, mock.Anything, testDir).Return(ok("init"), nil).Once()
	env.OnActivity(a.Plan, mock.Anything, mock.Anything).Return(ok("plan"), nil).Once()
	env.OnActivity(a.Apply, mock.Anything, testDir).Return(ok("apply"), nil).Once()
	env.OnActivity(a.Output, mock.Anything, testDir).Return(map[string]any{}, nil).Once()

	env.ExecuteWorkflow(TerraformWorkflow, Input{})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
}

func TestTerraformWorkflow_PrepareWorkspaceFailure(t *testing.T) {
	env, a := newEnv(t)

	env.OnActivity(a.PrepareWorkspace, mock.Anything, testWorkflowID).Return("",
		temporal.NewNonRetryableApplicationError("invalid run id", activities.ErrTypeInvalidInput, nil)).Once()

	env.ExecuteWorkflow(TerraformWorkflow, Input{})

	require.True(t, env.IsWorkflowCompleted())
	require.Error(t, env.GetWorkflowError())
}

func TestActivityOptions(t *testing.T) {
	opts := ActivityOptions()
	assert.NotZero(t, opts.StartToCloseTimeout)
	require.NotNil(t, opts.RetryPolicy)
	assert.Equal(t, int32(3), opts.RetryPolicy.MaximumAttempts)
	assert.Contains(t, opts.RetryPolicy.NonRetryableErrorTypes, activities.ErrTypeInvalidInput)
}
