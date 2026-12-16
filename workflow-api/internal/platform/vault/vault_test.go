package vault

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeVault imite AppRole et KV v2 au niveau HTTP.
type fakeVault struct {
	logins int
	data   map[string]any
}

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const kv = "/v1/secret/data/"
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.URL.Path == "/v1/auth/approle/login":
		if in["role_id"] != "role" || in["secret_id"] != "s3cret" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.logins++
		reply(map[string]any{"auth": map[string]any{"client_token": "tok", "lease_duration": 60}})
	case r.Header.Get("X-Vault-Token") != "tok":
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPut:
		f.data[r.URL.Path[len(kv):]] = in["data"]
		reply(map[string]any{"data": map[string]any{"version": 1}})
	default:
		d, ok := f.data[r.URL.Path[len(kv):]]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		reply(map[string]any{"data": map[string]any{"data": d, "metadata": map[string]any{"version": 1}}})
	}
}

func TestClient_AppRole(t *testing.T) {
	f := &fakeVault{data: map[string]any{"bad": map[string]any{"n": 1}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, err := New(Config{Address: srv.URL, Mount: "secret", RoleID: "role", SecretID: "s3cret"})
	require.NoError(t, err)

	require.NoError(t, c.Write(t.Context(), "a/b", map[string]string{"k": "v"}))
	got, err := c.Read(t.Context(), "a/b")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"k": "v"}, got)
	require.Equal(t, 1, f.logins, "le token doit être réutilisé")

	c.renewAt = time.Now().Add(-time.Second)
	_, err = c.Read(t.Context(), "a/b")
	require.NoError(t, err)
	require.Equal(t, 2, f.logins, "reconnexion avant expiration")

	_, err = c.Read(t.Context(), "absent")
	require.Error(t, err)
	_, err = c.Read(t.Context(), "bad")
	require.ErrorContains(t, err, "n'est pas une chaîne")
}

func TestNew_RequiresCredentials(t *testing.T) {
	t.Setenv("VAULT_TOKEN", "")
	_, err := New(Config{Address: "http://x"})
	require.ErrorContains(t, err, "VAULT_TOKEN")
	_, err = New(Config{Address: "http://x", RoleID: "r"})
	require.ErrorContains(t, err, "VAULT_SECRET_ID")
}
