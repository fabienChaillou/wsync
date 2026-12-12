package terraform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeExecutor enregistre les appels et renvoie une réponse programmée.
type fakeExecutor struct {
	calls [][]string
	dirs  []string
	res   Result
	err   error
}

func (f *fakeExecutor) Run(_ context.Context, dir string, args ...string) (Result, error) {
	f.calls = append(f.calls, args)
	f.dirs = append(f.dirs, dir)
	return f.res, f.err
}

func TestRunner_Commands(t *testing.T) {
	tests := []struct {
		name string
		run  func(r *Runner) error
		want []string
	}{
		{
			name: "init",
			run:  func(r *Runner) error { _, err := r.Init(context.Background(), "/w"); return err },
			want: []string{"init", "-input=false", "-no-color"},
		},
		{
			name: "plan with sorted vars",
			run: func(r *Runner) error {
				_, err := r.Plan(context.Background(), "/w", map[string]string{"pet_prefix": "dev", "pet_length": "3"})
				return err
			},
			want: []string{"plan", "-input=false", "-no-color", "-out=tfplan", "-var=pet_length=3", "-var=pet_prefix=dev"},
		},
		{
			name: "apply",
			run:  func(r *Runner) error { _, err := r.Apply(context.Background(), "/w"); return err },
			want: []string{"apply", "-input=false", "-no-color", "-auto-approve", "tfplan"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeExecutor{}
			if err := tt.run(NewRunner(f)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(f.calls) != 1 {
				t.Fatalf("expected 1 call, got %d", len(f.calls))
			}
			if !reflect.DeepEqual(f.calls[0], tt.want) {
				t.Errorf("args = %v, want %v", f.calls[0], tt.want)
			}
			if f.dirs[0] != "/w" {
				t.Errorf("dir = %q", f.dirs[0])
			}
		})
	}
}

func TestRunner_PlanRejectsInvalidVariables(t *testing.T) {
	f := &fakeExecutor{}
	_, err := NewRunner(f).Plan(context.Background(), "/w", map[string]string{"bad name; rm -rf": "x"})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(f.calls) != 0 {
		t.Error("executor must not be called with invalid variables")
	}
}

func TestRunner_PropagatesExecutorError(t *testing.T) {
	f := &fakeExecutor{res: Result{Stderr: "boom", ExitCode: 1}, err: errors.New("exit status 1")}
	res, err := NewRunner(f).Init(context.Background(), "/w")
	if err == nil || res.Stderr != "boom" || res.ExitCode != 1 {
		t.Fatalf("got res=%+v err=%v", res, err)
	}
}

func TestValidateVariables(t *testing.T) {
	tooMany := map[string]string{}
	for i := 0; i <= MaxVariables; i++ {
		tooMany[fmt.Sprintf("v%d", i)] = "x"
	}
	tests := []struct {
		name    string
		vars    map[string]string
		wantErr bool
	}{
		{"nil", nil, false},
		{"valid", map[string]string{"pet_prefix": "dev", "_x1": ""}, false},
		{"starts with digit", map[string]string{"1abc": "x"}, true},
		{"contains equal", map[string]string{"a=b": "x"}, true},
		{"contains dash", map[string]string{"a-b": "x"}, true},
		{"value too long", map[string]string{"a": strings.Repeat("x", 1025)}, true},
		{"too many", tooMany, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateVariables(tt.vars); (err != nil) != tt.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRunner_Output(t *testing.T) {
	f := &fakeExecutor{res: Result{Stdout: `{
		"pet_name": {"sensitive": false, "type": "string", "value": "dev-happy-cat"},
		"port":     {"sensitive": false, "type": "number", "value": 8042},
		"secret":   {"sensitive": true,  "type": "string", "value": "hidden"}
	}`}}
	outs, _, err := NewRunner(f).Output(context.Background(), "/w")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"pet_name": "dev-happy-cat", "port": float64(8042), "secret": "(sensitive)"}
	if !reflect.DeepEqual(outs, want) {
		t.Errorf("outputs = %v, want %v", outs, want)
	}
	if !reflect.DeepEqual(f.calls[0], []string{"output", "-json", "-no-color"}) {
		t.Errorf("args = %v", f.calls[0])
	}
}

func TestParseOutputs_Invalid(t *testing.T) {
	if _, err := ParseOutputs([]byte("not json")); err == nil {
		t.Fatal("expected error")
	}
}

func TestExecExecutor(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("requires /bin/sh")
	}
	dir := t.TempDir()
	e := ExecExecutor{Binary: "/bin/sh", Env: []string{"FOO=bar"}}

	t.Run("success captures stdout, dir and env", func(t *testing.T) {
		res, err := e.Run(context.Background(), dir, "-c", `pwd; echo "$FOO"; echo warn >&2`)
		if err != nil {
			t.Fatal(err)
		}
		real, _ := filepath.EvalSymlinks(dir)
		if !strings.Contains(res.Stdout, real) || !strings.Contains(res.Stdout, "bar") {
			t.Errorf("stdout = %q", res.Stdout)
		}
		if strings.TrimSpace(res.Stderr) != "warn" || res.ExitCode != 0 {
			t.Errorf("res = %+v", res)
		}
	})

	t.Run("non-zero exit code", func(t *testing.T) {
		res, err := e.Run(context.Background(), dir, "-c", "echo fail >&2; exit 3")
		if err == nil || res.ExitCode != 3 || strings.TrimSpace(res.Stderr) != "fail" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := e.Run(ctx, dir, "-c", "sleep 5"); err == nil {
			t.Fatal("expected error on cancelled context")
		}
	})

	t.Run("missing binary", func(t *testing.T) {
		res, err := ExecExecutor{Binary: "/does/not/exist"}.Run(context.Background(), dir)
		if err == nil || res.ExitCode != -1 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})

	t.Run("empty binary", func(t *testing.T) {
		if _, err := (ExecExecutor{}).Run(context.Background(), dir); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestPrepareWorkspace(t *testing.T) {
	tpl := t.TempDir()
	mustWrite(t, filepath.Join(tpl, "main.tf"), "resource {}")
	mustWrite(t, filepath.Join(tpl, "modules", "m", "x.tf"), "x")
	mustWrite(t, filepath.Join(tpl, "terraform.tfstate"), "state")
	mustWrite(t, filepath.Join(tpl, "terraform.tfstate.backup"), "state")
	mustWrite(t, filepath.Join(tpl, "tfplan"), "plan")
	mustWrite(t, filepath.Join(tpl, ".terraform", "providers", "p"), "bin")

	work := t.TempDir()
	dst, err := PrepareWorkspace(tpl, work, "terraform-123")
	if err != nil {
		t.Fatal(err)
	}
	if dst != filepath.Join(work, "terraform-123") {
		t.Errorf("dst = %q", dst)
	}
	for _, p := range []string{"main.tf", "modules/m/x.tf"} {
		if _, err := os.Stat(filepath.Join(dst, p)); err != nil {
			t.Errorf("expected %s to be copied: %v", p, err)
		}
	}
	for _, p := range []string{"terraform.tfstate", "terraform.tfstate.backup", "tfplan", ".terraform"} {
		if _, err := os.Stat(filepath.Join(dst, p)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be skipped", p)
		}
	}

	// Idempotent : un retry d'activité ne doit pas échouer.
	if _, err := PrepareWorkspace(tpl, work, "terraform-123"); err != nil {
		t.Errorf("second call: %v", err)
	}
}

func TestPrepareWorkspace_Errors(t *testing.T) {
	for _, id := range []string{"", "../escape", "a/b", ".hidden"} {
		if _, err := PrepareWorkspace(t.TempDir(), t.TempDir(), id); err == nil {
			t.Errorf("expected error for run id %q", id)
		}
	}
	if _, err := PrepareWorkspace(filepath.Join(t.TempDir(), "missing"), t.TempDir(), "ok"); err == nil {
		t.Error("expected error for missing template")
	}
}

func TestEnsureInside(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		dir     string
		wantErr bool
	}{
		{filepath.Join(root, "run-1"), false},
		{filepath.Join(root, "a", "b"), false},
		{root, true},
		{filepath.Join(root, ".."), true},
		{filepath.Join(root, "..", "other"), true},
		{"/etc", true},
	}
	for _, tt := range tests {
		if err := EnsureInside(root, tt.dir); (err != nil) != tt.wantErr {
			t.Errorf("EnsureInside(%q) err=%v wantErr=%v", tt.dir, err, tt.wantErr)
		}
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
