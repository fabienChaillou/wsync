package terraform

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

// PlanFile est le nom du plan sauvegardé entre plan et apply.
const PlanFile = "tfplan"

// MaxVariables limite le nombre de variables acceptées.
const MaxVariables = 50

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// ValidateVariables vérifie les noms et valeurs passés en -var.
// Les arguments sont transmis à exec sans shell, il n'y a donc pas
// d'injection possible, mais on refuse les noms invalides pour Terraform
// et les valeurs démesurées.
func ValidateVariables(vars map[string]string) error {
	if len(vars) > MaxVariables {
		return fmt.Errorf("too many variables: %d (max %d)", len(vars), MaxVariables)
	}
	for k, v := range vars {
		if !varNameRe.MatchString(k) {
			return fmt.Errorf("invalid variable name %q", k)
		}
		if len(v) > 1024 {
			return fmt.Errorf("variable %q value too long", k)
		}
	}
	return nil
}

// Runner construit les commandes terraform.
type Runner struct {
	exec Executor
}

// NewRunner crée un Runner à partir d'un Executor.
func NewRunner(e Executor) *Runner { return &Runner{exec: e} }

// Init lance `terraform init`.
func (r *Runner) Init(ctx context.Context, dir string) (Result, error) {
	return r.exec.Run(ctx, dir, "init", "-input=false", "-no-color")
}

// Plan lance `terraform plan` et sauvegarde le plan dans PlanFile.
func (r *Runner) Plan(ctx context.Context, dir string, vars map[string]string) (Result, error) {
	if err := ValidateVariables(vars); err != nil {
		return Result{ExitCode: -1}, err
	}
	return r.exec.Run(ctx, dir, PlanArgs(vars)...)
}

// PlanArgs retourne les arguments de plan, variables triées (sortie déterministe).
func PlanArgs(vars map[string]string) []string {
	args := []string{"plan", "-input=false", "-no-color", "-out=" + PlanFile}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-var="+k+"="+vars[k])
	}
	return args
}

// Apply applique le plan sauvegardé.
func (r *Runner) Apply(ctx context.Context, dir string) (Result, error) {
	return r.exec.Run(ctx, dir, "apply", "-input=false", "-no-color", "-auto-approve", PlanFile)
}

// Output lit `terraform output -json` ; les valeurs sensibles sont masquées.
func (r *Runner) Output(ctx context.Context, dir string) (map[string]any, Result, error) {
	res, err := r.exec.Run(ctx, dir, "output", "-json", "-no-color")
	if err != nil {
		return nil, res, err
	}
	outs, err := ParseOutputs([]byte(res.Stdout))
	return outs, res, err
}

// ParseOutputs décode la sortie JSON de `terraform output -json`.
func ParseOutputs(data []byte) (map[string]any, error) {
	var raw map[string]struct {
		Value     json.RawMessage `json:"value"`
		Sensitive bool            `json:"sensitive"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse terraform outputs: %w", err)
	}
	out := make(map[string]any, len(raw))
	for name, o := range raw {
		if o.Sensitive {
			out[name] = "(sensitive)"
			continue
		}
		var v any
		if err := json.Unmarshal(o.Value, &v); err != nil {
			return nil, fmt.Errorf("parse output %q: %w", name, err)
		}
		out[name] = v
	}
	return out, nil
}
