// Package server assemble Huma, le groupe /v2 et le fallback legacy.
package server

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/fabienChaillou/platform/api/internal/httpapi"
)

const V2Prefix = "/v2"

// MountV2 enregistre toutes les routes v2 sur n'importe quelle huma.API
// (vraie API ou humatest).
func MountV2(api huma.API, deps httpapi.Deps) {
	v2 := huma.NewGroup(api, V2Prefix)
	httpapi.Register(v2, deps)
}

// New construit le handler HTTP complet.
//
//	/v2/...             → nouvelle API (Huma)
//	/docs, /openapi.*   → documentation générée
//	tout le reste       → legacy (si fourni), sinon 404
func New(deps httpapi.Deps, legacyHandler http.Handler) http.Handler {
	mux := http.NewServeMux()

	cfg := huma.DefaultConfig("Platform API", "2.0.0")
	api := humago.New(mux, cfg)
	MountV2(api, deps)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if legacyHandler != nil {
		// Pattern le moins spécifique : ne capte que ce que v2 n'a pas déclaré.
		mux.Handle("/", legacyHandler)
	}
	return mux
}
