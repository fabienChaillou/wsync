package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"

	"example.com/temporal-teams-demo/internal/shared"
)

type Server struct {
	tc       client.Client
	limiters *limiters
}

func NewServer(tc client.Client) *Server {
	return &Server{tc: tc, limiters: newLimiters()}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/deployments", s.withTeam(s.startDeploy))
	mux.HandleFunc("GET /v2/deployments", s.withTeam(s.listDeploys))
	mux.HandleFunc("GET /v2/deployments/{id}", s.withTeam(s.getDeploy))
	mux.HandleFunc("POST /v2/deployments/{id}/approve", s.withTeam(s.approveDeploy))
	return mux
}

type teamHandler func(w http.ResponseWriter, r *http.Request, team Team)

// withTeam : authentification (X-API-Key) + rate limit par équipe.
func (s *Server) withTeam(h teamHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		team, ok := demoTeams[r.Header.Get("X-API-Key")]
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unknown api key")
			return
		}
		if !s.limiters.allow(team) {
			writeErr(w, http.StatusTooManyRequests, "rate limit exceeded for "+team.Name)
			return
		}
		h(w, r, team)
	}
}

// POST /v2/deployments  {"id":"deploy-1","env":"prod","version":"1.2.3"}
func (s *Server) startDeploy(w http.ResponseWriter, r *http.Request, team Team) {
	var body struct {
		ID      string `json:"id"`
		Env     string `json:"env"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
		writeErr(w, http.StatusBadRequest, "body must contain id, env, version")
		return
	}

	run, err := s.tc.ExecuteWorkflow(r.Context(), client.StartWorkflowOptions{
		ID:                       shared.WorkflowID(team.Name, body.ID),
		TaskQueue:                team.Queue(),
		WorkflowIDConflictPolicy: enums.WORKFLOW_ID_CONFLICT_POLICY_FAIL,
		// Sans ça, le SDK renvoie silencieusement le run existant au lieu d'une erreur.
		WorkflowExecutionErrorWhenAlreadyStarted: true,
		TypedSearchAttributes:                    temporal.NewSearchAttributes(shared.TeamKey.ValueSet(team.Name)),
	}, shared.WorkflowDeploy, shared.DeployInput{Team: team.Name, Env: body.Env, Version: body.Version})
	if err != nil {
		var already *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &already) {
			writeErr(w, http.StatusConflict, "deployment already running")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"id":         body.ID,
		"runId":      run.GetRunID(),
		"taskQueue":  team.Queue(),
		"workflowId": run.GetID(), // visible pour la démo ; à masquer en vrai
	})
}

// GET /v2/deployments : uniquement les workflows de l'équipe appelante.
func (s *Server) listDeploys(w http.ResponseWriter, r *http.Request, team Team) {
	query := fmt.Sprintf(`Team = %q`, team.Name)
	if st := r.URL.Query().Get("status"); st != "" { // ex. ?status=Running
		query += fmt.Sprintf(` AND ExecutionStatus = %q`, st)
	}

	resp, err := s.tc.ListWorkflow(r.Context(), &workflowservice.ListWorkflowExecutionsRequest{
		Namespace: shared.Namespace,
		Query:     query,
		PageSize:  50,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	type item struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Start  string `json:"startTime"`
	}
	out := []item{}
	for _, e := range resp.Executions {
		out = append(out, item{
			ID:     shared.LocalID(team.Name, e.Execution.WorkflowId),
			Status: e.Status.String(),
			Start:  e.StartTime.AsTime().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /v2/deployments/{id} : statut Temporal + état métier via query.
func (s *Server) getDeploy(w http.ResponseWriter, r *http.Request, team Team) {
	wid := shared.WorkflowID(team.Name, r.PathValue("id"))

	desc, err := s.tc.DescribeWorkflowExecution(r.Context(), wid, "")
	if err != nil {
		s.handleTemporalErr(w, err)
		return
	}

	res := map[string]any{
		"id":     r.PathValue("id"),
		"status": desc.WorkflowExecutionInfo.Status.String(),
	}

	// La query ne fonctionne que si un worker est disponible.
	if desc.WorkflowExecutionInfo.Status == enums.WORKFLOW_EXECUTION_STATUS_RUNNING {
		if v, err := s.tc.QueryWorkflow(r.Context(), wid, "", shared.QueryStatus); err == nil {
			var st shared.DeployStatus
			if v.Get(&st) == nil {
				res["detail"] = st
			}
		}
	} else {
		var result string
		if err := s.tc.GetWorkflow(r.Context(), wid, "").Get(r.Context(), &result); err == nil {
			res["result"] = result
		} else {
			res["error"] = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// POST /v2/deployments/{id}/approve  {"approved":true}
func (s *Server) approveDeploy(w http.ResponseWriter, r *http.Request, team Team) {
	var body struct {
		Approved bool `json:"approved"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "body must be {\"approved\": bool}")
		return
	}
	wid := shared.WorkflowID(team.Name, r.PathValue("id"))
	if err := s.tc.SignalWorkflow(r.Context(), wid, "", shared.SignalApprove, body.Approved); err != nil {
		s.handleTemporalErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"approved": body.Approved})
}

func (s *Server) handleTemporalErr(w http.ResponseWriter, err error) {
	var nf *serviceerror.NotFound
	if errors.As(err, &nf) {
		// Même réponse si le workflow n'existe pas ou appartient à une autre équipe.
		writeErr(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeErr(w, http.StatusInternalServerError, err.Error())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
