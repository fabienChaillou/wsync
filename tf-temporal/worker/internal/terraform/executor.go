// Package terraform encapsule l'exécution de la CLI Terraform.
// Il ne dépend que de la bibliothèque standard, ce qui le rend testable
// sans Temporal ni binaire terraform installé.
package terraform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Result contient la sortie d'une commande.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Executor exécute un binaire dans un répertoire. C'est le point d'injection
// utilisé par les tests pour éviter de lancer un vrai processus.
type Executor interface {
	Run(ctx context.Context, dir string, args ...string) (Result, error)
}

// ExecExecutor est l'implémentation basée sur os/exec.
type ExecExecutor struct {
	Binary string   // ex: "terraform"
	Env    []string // variables d'environnement supplémentaires (KEY=VALUE)
}

// compile-time assertion
var _ Executor = ExecExecutor{}

// DefaultEnv désactive les prompts et adapte la sortie à l'automatisation.
var DefaultEnv = []string{"TF_IN_AUTOMATION=1", "TF_INPUT=0", "CHECKPOINT_DISABLE=1"}

// Run lance la commande et capture stdout/stderr.
func (e ExecExecutor) Run(ctx context.Context, dir string, args ...string) (Result, error) {
	if e.Binary == "" {
		return Result{ExitCode: -1}, errors.New("terraform: binary not configured")
	}
	cmd := exec.CommandContext(ctx, e.Binary, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), e.Env...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		return res, fmt.Errorf("%s %s: %w", e.Binary, strings.Join(args, " "), err)
	}
	return res, nil
}
