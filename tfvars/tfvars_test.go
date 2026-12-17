package tfvars

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
)

func noFormat(context.Context, string) error { return nil }

func TestParseValue(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"bool vrai", `True`, `true`},
		{"bool faux", `False`, `false`},
		{"none", `None`, `null`},
		{"int", `42`, `42`},
		{"int négatif", `-3`, `-3`},
		{"grand int", `123456789012345678901234567890`, `123456789012345678901234567890`},
		{"float", `0.1`, `0.1`},
		{"str sans guillemets", `eu-west-1`, `"eu-west-1"`},
		{"str avec guillemets", `'eu-west-1'`, `"eu-west-1"`},
		{"str vide", ``, `""`},
		{"str numérique", `'42'`, `"42"`},
		{"zéros initiaux", `007`, `"007"`},
		{"version", `1.10`, `"1.10"`},
		{"ip", `10.0.0.1`, `"10.0.0.1"`},
		{"apostrophe", `"l'app"`, `"l'app"`},
		{"échappements", `'a\n\'b\' \xe9'`, `"a\n'b' é"`},
		{"emoji json", `"\ud83d\ude00"`, `"😀"`},
		{"interpolation neutralisée", `'${var.x} %{if}'`, `"$${var.x} %%{if}"`},
		{"list", `['a', 1, True, None]`, `["a", 1, true, null]`},
		{"list vide", `[]`, `[]`},
		{"tuple", `(80, 443)`, `[80, 443]`},
		{"tuple à un élément", `(80,)`, `[80]`},
		{"float dans une list", `[1.0, 1e+16]`, `[1, 10000000000000000]`},
		{"dict vide", `{}`, `{}`},
		{"dict", `{'b': [1, (2, 3)], 'a-b/c': {'x': False}, 1: 'un'}`,
			"{\n  \"1\" = \"un\"\n  \"a-b/c\" = {\n    x = false\n  }\n  b = [1, [2, 3]]\n}"},
		{"json", `{"a": true, "b": null}`, "{\n  a = true\n  b = null\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(hclwrite.Format(hclwrite.TokensForValue(ParseValue(tt.in)).Bytes()))
			want := string(hclwrite.Format([]byte(tt.want)))
			if got != want {
				t.Errorf("obtenu %s, attendu %s", got, want)
			}
		})
	}
}

// Un littéral incomplet ou invalide n'est pas une erreur : c'est une chaîne.
func TestParseValueInvalidLiteralIsString(t *testing.T) {
	for _, in := range []string{
		`[1, 2`, `[1 2]`, `[,]`, `{'a' 1}`, `{'a': }`, `{None: 1}`, `{1, 2}`,
		`'abc`, `'abc\`, `'\xZZ'`, `'\u12'`, `'a' b`, `[foo]`, `[Truex]`, `[01]`,
	} {
		if got := ParseValue(in); !got.RawEquals(cty.StringVal(in)) {
			t.Errorf("%s : obtenu %#v", in, got)
		}
	}
}

// Les secrets doivent ressortir à l'identique quand Terraform relit le fichier.
func TestSecretsRoundTrip(t *testing.T) {
	for _, secret := range []string{
		`{}[]abc`, `{x[9}]$`, `[p4ss{w0rd}]`, `ab{}[]cd`, `(k]}`, `}{][`,
		`a"b'c\d\n`, `${x}%{y}`, `$${x}`, `"{[`, ` {esp aces] `, "multi\n{ligne}\n", `#//=,;&<>`,
	} {
		t.Run(secret, func(t *testing.T) {
			path, err := Write(context.Background(), t.TempDir(), []Variable{{"secret", secret}}, noFormat)
			if err != nil {
				t.Fatal(err)
			}
			// Même lecture que Terraform : analyse HCL puis évaluation.
			file, diags := hclparse.NewParser().ParseHCLFile(path)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			attrs, diags := file.Body.JustAttributes()
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			got, diags := attrs["secret"].Expr.Value(nil)
			if diags.HasErrors() {
				t.Fatal(diags)
			}
			if !got.RawEquals(cty.StringVal(secret)) {
				t.Errorf("obtenu %#v, attendu %q", got, secret)
			}
		})
	}
}

func TestRenderSortsByName(t *testing.T) {
	got, err := Render([]Variable{{"region", "eu-west-1"}, {"enabled", "True"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "enabled = true\nregion  = \"eu-west-1\"\n"; string(hclwrite.Format(got)) != want {
		t.Errorf("obtenu :\n%s\nattendu :\n%s", got, want)
	}
}

func TestRenderErrors(t *testing.T) {
	tests := map[string][]Variable{
		"nom invalide": {{"mon nom", "1"}},
		"nom injecté":  {{"a = 1\nb", "1"}},
		"doublon":      {{"a", "1"}, {"b", "1"}, {"a", "2"}},
	}
	for name, vars := range tests {
		if _, err := Render(vars); err == nil {
			t.Errorf("%s : erreur attendue", name)
		}
	}
}

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	var formatted string
	path, err := Write(context.Background(), dir, []Variable{{"count", "3"}},
		func(_ context.Context, p string) error { formatted = p; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "variables.tfvars") {
		t.Errorf("chemin : %s", path)
	}
	if filepath.Ext(formatted) != ".tfvars" {
		t.Errorf("le formatter a reçu %q", formatted)
	}
	if got, _ := os.ReadFile(path); strings.TrimSpace(string(got)) != "count = 3" {
		t.Errorf("contenu : %s", got)
	}
}

func TestWriteKeepsExistingFileOnFormatError(t *testing.T) {
	dir := t.TempDir()
	path, err := Write(context.Background(), dir, []Variable{{"a", "1"}}, noFormat)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	boom := errors.New("boom")
	_, err = Write(context.Background(), dir, []Variable{{"a", "2"}},
		func(context.Context, string) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("erreur : %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("le fichier existant a été modifié")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("fichier temporaire oublié : %v", entries)
	}
}

// Test d'intégration : ignoré si terraform n'est pas installé.
func TestWriteWithTerraform(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform absent du PATH")
	}
	path, err := Write(context.Background(), t.TempDir(), []Variable{
		{"tags", `{'env': 'prod', 'team': "l'infra"}`},
		{"ports", `(80, 443)`},
	}, TerraformFmt)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "ports = [80, 443]\ntags = {\n  env  = \"prod\"\n  team = \"l'infra\"\n}\n"
	if string(got) != want {
		t.Errorf("obtenu :\n%s\nattendu :\n%s", got, want)
	}
}
