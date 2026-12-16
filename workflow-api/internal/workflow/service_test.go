package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"

	"github.com/example/workflow-api/contracts"
	"github.com/example/workflow-api/internal/action"
	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/platform/errs"
	"github.com/example/workflow-api/internal/variable"
)

type memRepo struct{ rows map[string]Workflow }

func (m *memRepo) Create(_ context.Context, w Workflow) error { m.rows[w.ID] = w; return nil }
func (m *memRepo) Find(_ context.Context, _, id string) (Workflow, error) {
	return m.rows[id], nil
}
func (m *memRepo) MarkStarted(_ context.Context, id string) error {
	w := m.rows[id]
	w.Status = Started
	m.rows[id] = w
	return nil
}
func (m *memRepo) ListPending(_ context.Context, before time.Time, _ int) (out []Workflow, _ error) {
	for _, w := range m.rows {
		if w.Status == Pending && w.CreatedAt.Before(before) {
			out = append(out, w)
		}
	}
	return out, nil
}

type namespaces struct{}

func (namespaces) FindByName(context.Context, string) (namespace.Namespace, error) {
	return namespace.Namespace{ID: "n1", Name: "team-a", TaskQueue: "team-a-main"}, nil
}

type actions struct{}

func (actions) FindByName(_ context.Context, name string) (action.Action, error) {
	if name != "deploy" {
		return action.Action{}, errs.ErrNotFound
	}
	return action.Action{ID: "a1", Name: name, WorkflowType: "Deploy"}, nil
}

type variables struct{}

func (variables) List(context.Context, string) ([]variable.Variable, error) {
	return []variable.Variable{
		{Key: "REGION", Value: "eu-west-3"},
		{Key: "TOKEN", Value: "namespaces/team-a/TOKEN", Secret: true},
	}, nil
}

type starter struct {
	err  error
	sent []contracts.StartInput
}

func (s *starter) Start(_ context.Context, _ Workflow, in contracts.StartInput) error {
	s.sent = append(s.sent, in)
	return s.err
}

func newService(st *starter, now *time.Time) (*Service, *memRepo) {
	repo := &memRepo{rows: map[string]Workflow{}}
	return NewService(Deps{
		Workflows: repo, Namespaces: namespaces{}, Actions: actions{}, Variables: variables{}, Starter: st,
		NewID: func() string { return "w1" }, Now: func() time.Time { return *now },
	}), repo
}

func TestLaunch(t *testing.T) {
	st, now := &starter{}, time.Unix(1000, 0)
	svc, repo := newService(st, &now)
	w, err := svc.Launch(t.Context(), "team-a", "deploy", json.RawMessage(`{"n":1}`))
	require.NoError(t, err)
	require.Equal(t, Started, w.Status)
	require.Equal(t, Started, repo.rows["w1"].Status)
	require.Equal(t, []contracts.StartInput{{
		WorkflowID: "w1", Action: "deploy", Params: json.RawMessage(`{"n":1}`),
		Variables: map[string]string{"REGION": "eu-west-3"},
		Secrets:   map[string]string{"TOKEN": "namespaces/team-a/TOKEN"},
	}}, st.sent)
}

func TestLaunch_UnknownAction(t *testing.T) {
	st, now := &starter{}, time.Unix(1000, 0)
	svc, repo := newService(st, &now)
	_, err := svc.Launch(t.Context(), "team-a", "autre", nil)
	require.ErrorIs(t, err, errs.ErrNotFound)
	require.Empty(t, repo.rows)
	require.Empty(t, st.sent)
}

func TestTemporalDownThenRelaunch(t *testing.T) {
	down := errors.New("injoignable")
	st, now := &starter{err: down}, time.Unix(1000, 0)
	svc, repo := newService(st, &now)
	w, err := svc.Launch(t.Context(), "team-a", "deploy", nil)
	require.NoError(t, err, "une panne de Temporal n'est pas une erreur pour l'appelant")
	require.Equal(t, Pending, w.Status)

	require.NoError(t, svc.Relaunch(t.Context(), time.Minute))
	require.Len(t, st.sent, 1, "trop récent pour être repris")

	now = now.Add(2 * time.Minute)
	require.ErrorIs(t, svc.Relaunch(t.Context(), time.Minute), down)
	st.err = nil
	require.NoError(t, svc.Relaunch(t.Context(), time.Minute))
	require.Equal(t, Started, repo.rows["w1"].Status)
	require.Equal(t, st.sent[0], st.sent[2])
}

type oneClient struct{ c client.Client }

func (o oneClient) For(context.Context, string) (client.Client, error) { return o.c, nil }

func TestTemporalStarter(t *testing.T) {
	c := mocks.NewClient(t)
	in := contracts.StartInput{WorkflowID: "w1"}
	c.On("ExecuteWorkflow", mock.Anything, client.StartWorkflowOptions{
		ID: "deploy/w1", TaskQueue: "team-a-main",
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
	}, "Deploy", in).Return(nil, nil)
	require.NoError(t, NewTemporalStarter(oneClient{c}).Start(t.Context(), Workflow{
		ID: "w1", Namespace: namespace.Namespace{Name: "team-a", TaskQueue: "team-a-main"},
		Action: action.Action{Name: "deploy", WorkflowType: "Deploy"},
	}, in))
}
