package workflows

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"example.com/wsync/internal/contracts"
)

// Activities : tout ce qui touche au disque / à git. BaseDir contient un clone par workspace.
type Activities struct {
	BaseDir string
}

func (a *Activities) repoDir(workspaceID string) string {
	return filepath.Join(a.BaseDir, workspaceID)
}

func (a *Activities) GitCheckout(ctx context.Context, in contracts.SwitchBranchInput) error {
	dir := a.repoDir(in.WorkspaceID)
	if err := git(ctx, dir, "fetch", "origin", in.ToBranch); err != nil {
		return err
	}
	return git(ctx, dir, "checkout", in.ToBranch)
}

func (a *Activities) GitPull(ctx context.Context, in contracts.GitPullInput) error {
	return git(ctx, a.repoDir(in.WorkspaceID), "pull", "--ff-only", "origin", in.Branch)
}

// CopyTfFiles copie terraform.tfstate et *.tfvars de FromDirectory vers ToDirectory.
func (a *Activities) CopyTfFiles(_ context.Context, in contracts.CopyTfstateAndTfvarsInput) error {
	root := a.repoDir(in.WorkspaceID)
	src := filepath.Join(root, in.FromDirectory)
	dst := filepath.Join(root, in.ToDirectory)

	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(src, "*.tfvars"))
	if err != nil {
		return err
	}
	files = append(files, filepath.Join(src, "terraform.tfstate"))

	for _, f := range files {
		if _, err := os.Stat(f); os.IsNotExist(err) {
			continue
		}
		if err := copyFile(f, filepath.Join(dst, filepath.Base(f))); err != nil {
			return err
		}
	}
	return nil
}

func git(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
