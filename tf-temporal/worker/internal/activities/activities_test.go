package activities

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/example/terraform-worker/internal/terraform"
)

type fakeRunner struct {
	res     terraform.Result
	err     error
	outputs map[string]any
	gotDir  string
	gotVars map[string]string
	called  []string
}

func (f *fakeRunner) Init(_ context.Context, dir string) (terraform.Result, error) {
	f.called, f.gotDir = append(f.called, "init"), dir
	return f.res, f.err
}

func (f *fakeRunner) Plan(_ context.Context, dir string, vars map[string]string) (terraform.Result, error) {
	f.called, f.gotDir, f.gotVars = append(f.called, "plan"), dir, vars
	return f.res, f.err
}

func (f *fakeRunner) Apply(_ context.Context, dir string) (terraform.Result, error) {
	f.called, f.gotDir = append(f.called, "apply"), dir
	return f.res, f.err
}

func (f *fakeRunner) Output(_ context.Context, dir string) (map[string]any, terraform.Result, error) {
	f.called, f.gotDir = append(f.called, "output"), dir
	return f.outputs, f.res, f.err
}

func newActivityEnv(t *testing.T, r *fakeRunner) (*testsuite.TestActivityEnvironment, *Activities) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	a := &Activities{Runner: r, TemplateDir: t.TempDir(), WorkDir: t.TempDir()}
	env.RegisterActivity(a)
	return env, a
}

func requireAppError(t *testing.T, err error, wantType string, wantNonRetryable bool) *temporal.ApplicationError {
	t.Helper()
	require.Error(t, err)
	var appErr *temporal.ApplicationError
	require.True(t, errors.As(err, &appErr), "expected ApplicationError, got %T: %v", err, err)
	assert.Equal(t, wantType, appErr.Type())
	assert.Equal(t, wantNonRetryable, appErr.NonRetryable())
	return appErr
}

func TestPrepareWorkspace(t *testing.T) {
	env, a := newActivityEnv(t, &fakeRunner{})
	require.NoError(t, os.WriteFile(filepath.Join(a.TemplateDir, "main.tf"), []byte("# tf"), 0o644))

	val, err := env.ExecuteActivity(a.PrepareWorkspace, "terraform-abc")
	require.NoError(t, err)
	var dir string
	require.NoError(t, val.Get(&dir))
	assert.Equal(t, filepath.Join(a.WorkDir, "terraform-abc"), dir)
	assert.FileExists(t, filepath.Join(dir, "main.tf"))
}

func TestPrepareWorkspace_InvalidRunID(t *testing.T) {
	env, a := newActivityEnv(t, &fakeRunner{})
	_, err := env.ExecuteActivity(a.PrepareWorkspace, "../../etc")
	requireAppError(t, err, ErrTypeInvalidInput, true)
}

func TestInit_Success(t *testing.T) {
	r := &fakeRunner{res: terraform.Result{Stdout: "Terraform has been successfully initialized!"}}
	env, a := newActivityEnv(t, r)
	dir := filepath.Join(a.WorkDir, "run-1")

	val, err := env.ExecuteActivity(a.Init, dir)
	require.NoError(t, err)
	var sr StepResult
	require.NoError(t, val.Get(&sr))
	assert.Equal(t, "init", sr.Step)
	assert.Contains(t, sr.Stdout, "successfully initialized")
	assert.Equal(t, dir, r.gotDir)
}

func TestInit_FailureIsRetryable(t *testing.T) {
	r := &fakeRunner{res: terraform.Result{Stderr: "registry unreachable", ExitCode: 1}, err: errors.New("exit status 1")}
	env, a := newActivityEnv(t, r)

	_, err := env.ExecuteActivity(a.Init, filepath.Join(a.WorkDir, "run-1"))
	appErr := requireAppError(t, err, ErrTypeTerraform, false)
	assert.Contains(t, appErr.Error(), "registry unreachable")
}

func TestPlan_PassesVariables(t *testing.T) {
	r := &fakeRunner{res: terraform.Result{Stdout: "Plan: 3 to add"}}
	env, a := newActivityEnv(t, r)
	vars := map[string]string{"pet_prefix": "dev"}

	_, err := env.ExecuteActivity(a.Plan, PlanInput{Dir: filepath.Join(a.WorkDir, "run-1"), Variables: vars})
	require.NoError(t, err)
	assert.Equal(t, vars, r.gotVars)
}

func TestPlan_InvalidVariables(t *testing.T) {
	r := &fakeRunner{}
	env, a := newActivityEnv(t, r)

	_, err := env.ExecuteActivity(a.Plan, PlanInput{Dir: filepath.Join(a.WorkDir, "run-1"), Variables: map[string]string{"bad-name!": "x"}})
	requireAppError(t, err, ErrTypeInvalidInput, true)
	assert.Empty(t, r.called)
}

func TestApply_FailureIsNonRetryable(t *testing.T) {
	r := &fakeRunner{res: terraform.Result{Stderr: "Error: Saved plan is stale"}, err: errors.New("exit status 1")}
	env, a := newActivityEnv(t, r)

	_, err := env.ExecuteActivity(a.Apply, filepath.Join(a.WorkDir, "run-1"))
	appErr := requireAppError(t, err, ErrTypeTerraform, true)
	assert.Contains(t, appErr.Error(), "Saved plan is stale")
}

func TestSteps_RejectDirOutsideWorkDir(t *testing.T) {
	r := &fakeRunner{}
	env, a := newActivityEnv(t, r)

	for name, fn := range map[string]any{"init": a.Init, "apply": a.Apply, "output": a.Output} {
		t.Run(name, func(t *testing.T) {
			_, err := env.ExecuteActivity(fn, "/etc")
			requireAppError(t, err, ErrTypeInvalidInput, true)
		})
	}
	assert.Empty(t, r.called, "runner must never be called outside the work dir")
}

func TestOutput(t *testing.T) {
	r := &fakeRunner{outputs: map[string]any{"pet_name": "dev-happy-cat"}}
	env, a := newActivityEnv(t, r)

	val, err := env.ExecuteActivity(a.Output, filepath.Join(a.WorkDir, "run-1"))
	require.NoError(t, err)
	var outs map[string]any
	require.NoError(t, val.Get(&outs))
	assert.Equal(t, "dev-happy-cat", outs["pet_name"])
}

func TestTruncate(t *testing.T) {
	assert.Equal(t, "short", Truncate("short", 10))
	long := strings.Repeat("a", 100) + "END"
	got := Truncate(long, 30)
	assert.Len(t, got, 30)
	assert.True(t, strings.HasPrefix(got, "...(truncated)\n"))
	assert.True(t, strings.HasSuffix(got, "END"))
	assert.Equal(t, "END", Truncate(long, 3))
}
