package terraform

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var runIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// ValidateRunID vérifie qu'un identifiant peut servir de nom de dossier.
func ValidateRunID(id string) error {
	if !runIDRe.MatchString(id) {
		return fmt.Errorf("invalid run id %q", id)
	}
	return nil
}

// PrepareWorkspace copie le projet modèle dans workDir/runID et retourne le
// chemin obtenu. Chaque exécution a ainsi son propre état Terraform.
// Les artefacts locaux (.terraform, états, plans) du modèle sont ignorés.
func PrepareWorkspace(templateDir, workDir, runID string) (string, error) {
	if err := ValidateRunID(runID); err != nil {
		return "", err
	}
	dst := filepath.Join(workDir, runID)
	if err := os.MkdirAll(dst, 0o750); err != nil {
		return "", fmt.Errorf("create workspace: %w", err)
	}

	err := filepath.WalkDir(templateDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(templateDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipTemplateEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		if !d.Type().IsRegular() {
			return nil // pas de liens symboliques ni de fichiers spéciaux
		}
		return copyFile(path, target)
	})
	if err != nil {
		return "", fmt.Errorf("copy template: %w", err)
	}
	return dst, nil
}

// EnsureInside vérifie que dir est bien sous root (protection path traversal).
func EnsureInside(root, dir string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, absDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("directory %q is outside work dir", dir)
	}
	return nil
}

func skipTemplateEntry(name string) bool {
	switch {
	case name == ".terraform", name == PlanFile:
		return true
	case strings.HasPrefix(name, "terraform.tfstate"):
		return true
	}
	return false
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
