package tfvars

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclwrite"
)

// TestCases génère un variables.tfvars pour chaque jeu de testdata/cases.json.
// Pour voir le rendu : go test -run TestCases -v
func TestCases(t *testing.T) {
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name      string
		Variables []Variable
		Want      []string // lignes attendues ; si absent, le rendu est juste affiché
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}

	format := TerraformFmt
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Log("terraform absent du PATH : formatage avec hclwrite")
		format = formatWithHCL
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			// t.TempDir est dans le dossier temporaire du système, et Go le
			// supprime à la fin du test, même en cas d'échec.
			path, err := Write(context.Background(), t.TempDir(), tc.Variables, format)
			if err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.TrimSpace(string(content))
			t.Logf("%s\n%s", path, got)

			if want := strings.Join(tc.Want, "\n"); tc.Want != nil && got != want {
				t.Errorf("attendu :\n%s", want)
			}
		})
	}
}

func TestAllCasesInOneFile(t *testing.T) {
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Variables []Variable }
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}

	var all []Variable
	for _, tc := range cases {
		all = append(all, tc.Variables...)
	}

	path, err := Write(context.Background(), t.TempDir(), all, formatWithHCL)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s\n%s", path, content)
}

func formatWithHCL(_ context.Context, path string) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, hclwrite.Format(src), 0o600)
}
