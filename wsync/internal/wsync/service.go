package wsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/wsync/internal/contracts"
)

var (
	// ErrNotFound : le workspace n'existe pas.
	ErrNotFound = errors.New("workspace not found")
	// ErrOperationNotFound : l'opération n'existe pas (ou n'appartient pas à ce workspace).
	ErrOperationNotFound = errors.New("operation not found")
)

// UpdateRequest : inputs reçus par l'endpoint (ajoute ici tes champs existants).
type UpdateRequest struct {
	VCSBranch    string
	VCSDirectory string
}

// ---- Ports (implémentés dans internal/adapters) ----

type WorkspaceRepository interface {
	Get(ctx context.Context, id string) (Workspace, error)
	// Update = ta logique EXISTANTE de mise à jour ; renvoie l'état après mise à jour.
	Update(ctx context.Context, id string, req UpdateRequest) (Workspace, error)
}

// WorkflowStarter démarre un workflow SANS attendre sa fin.
type WorkflowStarter interface {
	Start(ctx context.Context, workflowID, workflow string, input any) error
}

// États bruts d'une exécution Temporal, traduits par l'adaptateur.
const (
	ExecRunning    = "running"
	ExecCompleted  = "completed"
	ExecFailed     = "failed"
	ExecCanceled   = "canceled"
	ExecTerminated = "terminated"
	ExecTimedOut   = "timed_out"
)

type RawOperation struct {
	Execution string
	Steps     []contracts.StepStatus
}

// OperationReader lit l'état d'une opération dans Temporal.
// Doit renvoyer ErrOperationNotFound si l'ID est inconnu.
type OperationReader interface {
	Read(ctx context.Context, operationID string) (RawOperation, error)
}

// ---- Service ----

// Statuts exposés au client.
const (
	OpRunning   = "running"
	OpSucceeded = "succeeded"
	OpFailed    = "failed"
)

type Operation struct {
	ID     string
	Status string
	Error  string
	Steps  []contracts.StepStatus
}

type Service struct {
	Repo       WorkspaceRepository
	Workflows  WorkflowStarter
	Operations OperationReader
	// NewOperationID est injectable pour les tests ; par défaut <workspaceID>-sync-<nanos>.
	NewOperationID func(workspaceID string) string
}

func operationPrefix(workspaceID string) string { return workspaceID + "-sync-" }

func (s *Service) newOperationID(workspaceID string) string {
	if s.NewOperationID != nil {
		return s.NewOperationID(workspaceID)
	}
	return fmt.Sprintf("%s%d", operationPrefix(workspaceID), time.Now().UnixNano())
}

// UpdateAndSync : flux existant + stratégie, sans bloquer la requête.
//  1. lire l'état avant mise à jour   2. mise à jour en base (existant)
//  3. calculer le plan                4. démarrer le workflow parent et rendre la main
func (s *Service) UpdateAndSync(ctx context.Context, id string, req UpdateRequest) (string, error) {
	before, err := s.Repo.Get(ctx, id)
	if err != nil {
		return "", fmt.Errorf("load workspace %s: %w", id, err)
	}
	after, err := s.Repo.Update(ctx, id, req)
	if err != nil {
		return "", fmt.Errorf("update workspace %s: %w", id, err)
	}

	opID := s.newOperationID(after.ID)
	plan := ToSyncPlan(Plan(before, after))
	if err := s.Workflows.Start(ctx, opID, contracts.UpdateWorkspaceWorkflow, plan); err != nil {
		return "", fmt.Errorf("start %s: %w", contracts.UpdateWorkspaceWorkflow, err)
	}
	return opID, nil
}

// GetOperation renvoie l'état global de l'opération et celui de chaque workflow.
func (s *Service) GetOperation(ctx context.Context, workspaceID, operationID string) (Operation, error) {
	// Empêche de lire l'opération d'un autre workspace via cette route.
	if !strings.HasPrefix(operationID, operationPrefix(workspaceID)) {
		return Operation{}, ErrOperationNotFound
	}
	raw, err := s.Operations.Read(ctx, operationID)
	if err != nil {
		return Operation{}, err
	}
	status, msg := computeStatus(raw)
	steps := raw.Steps
	if steps == nil {
		steps = []contracts.StepStatus{}
	}
	return Operation{ID: operationID, Status: status, Error: msg, Steps: steps}, nil
}

// computeStatus : le workflow parent se termine toujours "completed" et
// porte l'échec métier dans ses étapes ; les autres états Temporal sont des échecs techniques.
func computeStatus(raw RawOperation) (status, msg string) {
	switch raw.Execution {
	case ExecRunning:
		return OpRunning, ""
	case ExecCompleted:
		for _, st := range raw.Steps {
			if st.Status == contracts.StepFailed {
				return OpFailed, fmt.Sprintf("%s: %s", st.Workflow, st.Error)
			}
		}
		return OpSucceeded, ""
	default:
		return OpFailed, "workflow " + raw.Execution
	}
}
