package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"demo/internal/workflows"
)

// Le server ne fait que démarrer et consulter des workflows :
// aucun worker ici, l'exécution se fait dans cmd/worker.

func main() {
	c, err := client.Dial(client.Options{}) // localhost:7233 par défaut
	if err != nil {
		log.Fatalf("temporal client: %v", err)
	}
	defer c.Close()

	mux := http.NewServeMux() // routing par méthode + path params (Go 1.22+)
	mux.HandleFunc("POST /workflows", startHandler(c))
	mux.HandleFunc("GET /workflows/{id}", statusHandler(c))

	log.Println("http server listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

// ---------- POST /workflows -> démarre, renvoie les IDs ----------

type StartResponse struct {
	WorkflowID string            `json:"workflow_id"`
	RunID      string            `json:"run_id"`
	Steps      map[string]string `json:"steps"`
}

func startHandler(c client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in workflows.OrchestratorInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "invalid body: "+err.Error(), http.StatusBadRequest)
			return
		}

		// En prod : un UUID ou un ID métier (idempotence).
		parentID := fmt.Sprintf("orchestrator-%d", time.Now().UnixNano())

		run, err := c.ExecuteWorkflow(r.Context(), client.StartWorkflowOptions{
			ID:        parentID,
			TaskQueue: workflows.TaskQueue,
		}, workflows.OrchestratorWorkflow, in)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		resp := StartResponse{
			WorkflowID: run.GetID(),
			RunID:      run.GetRunID(),
			Steps:      map[string]string{},
		}
		for _, s := range workflows.Steps {
			resp.Steps[s] = workflows.ChildID(parentID, s)
		}
		writeJSON(w, http.StatusAccepted, resp)
	}
}

// ---------- GET /workflows/{id} -> statut + résultats ----------

type WorkflowStatus struct {
	WorkflowID string      `json:"workflow_id"`
	Status     string      `json:"status"`
	Result     interface{} `json:"result,omitempty"`
	Error      string      `json:"error,omitempty"`
}

type StatusResponse struct {
	WorkflowStatus
	Steps map[string]WorkflowStatus `json:"steps"`
}

func statusHandler(c client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		parentID := r.PathValue("id")

		parent := describe(ctx, c, parentID, new(workflows.OrchestratorResult))
		if parent.Status == "NOT_FOUND" {
			http.Error(w, "workflow not found", http.StatusNotFound)
			return
		}

		resp := StatusResponse{WorkflowStatus: parent, Steps: map[string]WorkflowStatus{}}
		for _, s := range workflows.Steps {
			resp.Steps[s] = describe(ctx, c, workflows.ChildID(parentID, s), new(string))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// describe renvoie le statut d'un workflow et, s'il est terminé, son résultat ou son erreur.
func describe(ctx context.Context, c client.Client, id string, out interface{}) WorkflowStatus {
	ws := WorkflowStatus{WorkflowID: id}

	desc, err := c.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		var nf *serviceerror.NotFound
		if errors.As(err, &nf) {
			ws.Status = "NOT_FOUND" // pour un enfant : pas encore démarré
			return ws
		}
		ws.Status = "UNKNOWN"
		ws.Error = err.Error()
		return ws
	}

	st := desc.GetWorkflowExecutionInfo().GetStatus()
	ws.Status = st.String()

	switch st {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		// rien de plus à récupérer
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		if err := c.GetWorkflow(ctx, id, "").Get(ctx, out); err != nil {
			ws.Error = err.Error()
		} else {
			ws.Result = out
		}
	default: // Failed, Canceled, Terminated, TimedOut...
		if err := c.GetWorkflow(ctx, id, "").Get(ctx, nil); err != nil {
			ws.Error = err.Error()
		}
	}
	return ws
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
