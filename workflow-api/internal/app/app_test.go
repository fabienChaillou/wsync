package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/example/workflow-api/contracts"
	"github.com/example/workflow-api/internal/action"
	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/platform/auth"
	"github.com/example/workflow-api/internal/platform/database"
	"github.com/example/workflow-api/internal/variable"
	"github.com/example/workflow-api/internal/workflow"
)

const (
	adminToken = "admin-token-0123456789"
	teamAToken = "team-a-token-0123456789"
	teamBToken = "team-b-token-0123456789"
)

func testTokens(t *testing.T) auth.Tokens {
	t.Helper()
	tokens, err := auth.NewTokens(map[string]string{"admin": adminToken, "team-a": teamAToken, "team-b": teamBToken})
	require.NoError(t, err)
	return tokens
}

type request func(method, path, token, body string) *httptest.ResponseRecorder

func client(h http.Handler) request {
	return func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

type brokenNamespaces struct{}

func (brokenNamespaces) Create(context.Context, namespace.Namespace) error { panic("boum") }
func (brokenNamespaces) List(context.Context) ([]namespace.Namespace, error) {
	return nil, errors.New("détail interne")
}

// Sans base ni service : seuls les middlewares et les erreurs sont testés.
func TestMiddlewares(t *testing.T) {
	h := newAPI(testTokens(t), services{namespaces: brokenNamespaces{}})
	do := client(h)
	for name, tc := range map[string]struct {
		method, path, token string
		want                int
	}{
		"santé sans token":       {"GET", "/healthz", "", 204},
		"openapi sans token":     {"GET", "/openapi.json", "", 200},
		"sans token":             {"GET", "/v2/actions", "", 401},
		"mauvais token":          {"GET", "/v2/actions", "faux", 401},
		"équipe sur route admin": {"GET", "/v2/namespaces", teamAToken, 403},
		"namespace d'une autre":  {"GET", "/v2/namespaces/team-b/variables", teamAToken, 403},
		"erreur interne":         {"GET", "/v2/namespaces", adminToken, 500},
	} {
		t.Run(name, func(t *testing.T) {
			res := do(tc.method, tc.path, tc.token, "")
			require.Equal(t, tc.want, res.Code, res.Body.String())
			require.NotEmpty(t, res.Header().Get("X-Request-Id"))
			require.NotContains(t, res.Body.String(), "détail interne")
		})
	}
	res := do("POST", "/v2/namespaces", adminToken, `{"name":"team-a","taskQueue":"q"}`)
	require.Equal(t, 500, res.Code, "une panique ne doit pas couper le serveur")
	require.NotContains(t, res.Body.String(), "boum")
}

type memSecrets map[string]map[string]string

func (m memSecrets) Write(_ context.Context, path string, v map[string]string) error {
	m[path] = v
	return nil
}

type fakeStarter struct {
	err  error
	sent []contracts.StartInput
}

func (f *fakeStarter) Start(_ context.Context, _ workflow.Workflow, in contracts.StartInput) error {
	f.sent = append(f.sent, in)
	return f.err
}

// TestAPI_Postgres parcourt toute l'API sur un vrai PostgreSQL, dans un schéma
// jetable. Seuls Vault et Temporal sont simulés.
func TestAPI_Postgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN non défini")
	}
	ctx := t.Context()
	root, err := database.Open(ctx, dsn)
	require.NoError(t, err)
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		root.Exec("DROP SCHEMA " + schema + " CASCADE")
		closeDB(root)
	})
	db, err := database.Open(ctx, dsn+"&search_path="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { closeDB(db) })
	require.NoError(t, autoMigrate(ctx, db))
	require.NoError(t, autoMigrate(ctx, db), "rejouable")

	secrets, starter := memSecrets{}, &fakeStarter{}
	ns, ac, va := namespace.NewStore(db), action.NewStore(db), variable.NewStore(db)
	workflows := workflow.NewService(workflow.Deps{
		Workflows: workflow.NewStore(db), Namespaces: ns, Actions: ac, Variables: va,
		Starter: starter, NewID: uuid.NewString, Now: time.Now,
	})
	h := newAPI(testTokens(t), services{ns, ac, variable.NewService(va, ns, secrets), workflows})
	do := client(h)
	expect := func(code int, res *httptest.ResponseRecorder) string {
		t.Helper()
		require.Equal(t, code, res.Code, res.Body.String())
		return res.Body.String()
	}

	expect(201, do("POST", "/v2/namespaces", adminToken, `{"name":"team-a","taskQueue":"team-a-main"}`))
	expect(409, do("POST", "/v2/namespaces", adminToken, `{"name":"team-a","taskQueue":"x"}`))
	expect(422, do("POST", "/v2/namespaces", adminToken, `{"name":"../x","taskQueue":"x"}`))
	expect(201, do("POST", "/v2/namespaces", adminToken, `{"name":"team-b","taskQueue":"team-b-main"}`))
	expect(201, do("POST", "/v2/actions", adminToken, `{"name":"deploy","workflowType":"Deploy"}`))
	require.Contains(t, expect(200, do("GET", "/v2/actions", teamAToken, "")), "Deploy")

	expect(204, do("PUT", "/v2/namespaces/team-a/variables/REGION", teamAToken, `{"value":"us"}`))
	expect(204, do("PUT", "/v2/namespaces/team-a/variables/REGION", teamAToken, `{"value":"eu"}`))
	expect(204, do("PUT", "/v2/namespaces/team-a/variables/TOKEN", teamAToken, `{"value":"hush","secret":true}`))
	list := expect(200, do("GET", "/v2/namespaces/team-a/variables", teamAToken, ""))
	require.JSONEq(t, `[{"key":"REGION","value":"eu","secret":false},{"key":"TOKEN","secret":true}]`, list)
	require.Equal(t, memSecrets{"namespaces/team-a/TOKEN": {"value": "hush"}}, secrets)

	expect(404, do("POST", "/v2/namespaces/team-a/workflows", teamAToken, `{"action":"inconnue"}`))
	starter.err = errors.New("temporal arrêté")
	require.Contains(t, expect(202, do("POST", "/v2/namespaces/team-a/workflows", teamAToken,
		`{"action":"deploy","params":{"ref":"main"}}`)), `"pending"`)
	in := starter.sent[0]
	require.JSONEq(t, `{"ref":"main"}`, string(in.Params))
	require.Equal(t, map[string]string{"REGION": "eu"}, in.Variables)
	require.Equal(t, map[string]string{"TOKEN": "namespaces/team-a/TOKEN"}, in.Secrets)

	starter.err = nil
	require.NoError(t, workflows.Relaunch(ctx, -time.Second))
	path := "/workflows/" + in.WorkflowID
	require.Contains(t, expect(200, do("GET", "/v2/namespaces/team-a"+path, teamAToken, "")), `"started"`)
	expect(404, do("GET", "/v2/namespaces/team-b"+path, teamBToken, ""))

	require.NoError(t, workflows.Relaunch(ctx, -time.Second))
	require.Len(t, starter.sent, 2, "un workflow lancé n'est pas repris")
}
