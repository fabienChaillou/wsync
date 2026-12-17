// Package tfvars génère un fichier variables.tfvars à partir de variables dont les
// valeurs sont des littéraux Python (bool, int, float, str, list, tuple, dict).
package tfvars

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// FileName est le nom du fichier généré.
const FileName = "variables.tfvars"

// Variable correspond à une ligne de la table (colonnes name et value).
type Variable struct {
	Name  string
	Value string
}

// Formatter formate le fichier situé à path. À remplacer par un faux en test.
type Formatter func(ctx context.Context, path string) error

// TerraformFmt formate le fichier avec le binaire terraform du PATH.
func TerraformFmt(ctx context.Context, path string) error {
	out, err := exec.CommandContext(ctx, "terraform", "fmt", "-no-color", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("terraform fmt: %w: %s", err, out)
	}
	return nil
}

// Render convertit les variables en HCL, triées par nom.
func Render(vars []Variable) ([]byte, error) {
	sorted := append([]Variable(nil), vars...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	file := hclwrite.NewEmptyFile()
	for i, v := range sorted {
		if !hclsyntax.ValidIdentifier(v.Name) {
			return nil, fmt.Errorf("nom de variable invalide : %q", v.Name)
		}
		if i > 0 && sorted[i-1].Name == v.Name {
			return nil, fmt.Errorf("variable en double : %q", v.Name)
		}
		file.Body().SetAttributeValue(v.Name, ParseValue(v.Value))
	}
	return file.Bytes(), nil
}

// Write crée dir/variables.tfvars, le formate et retourne son chemin.
//
// Le travail se fait dans un fichier temporaire renommé à la fin : en cas
// d'erreur, un variables.tfvars existant reste intact. Le fichier est en 0600, car
// il peut contenir des secrets.
func Write(ctx context.Context, dir string, vars []Variable, format Formatter) (string, error) {
	content, err := Render(vars)
	if err != nil {
		return "", err
	}

	// terraform fmt n'accepte que certaines extensions, dont .tfvars.
	tmp, err := os.CreateTemp(dir, ".ramen-*.tfvars")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // sans effet après le renommage

	_, err = tmp.Write(content)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}

	if err := format(ctx, tmp.Name()); err != nil {
		return "", err
	}

	path := filepath.Join(dir, FileName)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}
