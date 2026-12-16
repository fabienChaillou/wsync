// Package auth authentifie les appelants par token et limite chacun à son namespace.
package auth

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

const (
	scheme = "bearer"
	// Admin est l'appelant qui a accès à tout.
	Admin = "admin"
	// NamespaceParam est le paramètre de chemin contrôlé par le middleware.
	NamespaceParam = "namespace"
)

// Niveaux d'accès, à utiliser dans huma.Operation.Security.
// Sans indication, une opération exige un token valide.
var (
	Public    = []map[string][]string{{}}
	AdminOnly = []map[string][]string{{scheme: {Admin}}}
)

// Tokens associe l'empreinte d'un token à l'appelant : "admin" ou un namespace.
type Tokens map[[sha256.Size]byte]string

// NewTokens construit la table à partir de {appelant: token}.
func NewTokens(byCaller map[string]string) (Tokens, error) {
	if len(byCaller) == 0 {
		return nil, errors.New("auth: aucun token configuré")
	}
	t := make(Tokens, len(byCaller))
	for caller, token := range byCaller {
		if len(token) < 16 {
			return nil, fmt.Errorf("auth: token de %q trop court (16 caractères minimum)", caller)
		}
		sum := sha256.Sum256([]byte(token))
		if other, dup := t[sum]; dup {
			return nil, fmt.Errorf("auth: %q et %q ont le même token", caller, other)
		}
		t[sum] = caller
	}
	return t, nil
}

// Configure déclare le schéma d'authentification dans la spécification OpenAPI.
func Configure(cfg *huma.Config) {
	if cfg.Components.SecuritySchemes == nil {
		cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{}
	}
	cfg.Components.SecuritySchemes[scheme] = &huma.SecurityScheme{Type: "http", Scheme: "bearer"}
	cfg.Security = []map[string][]string{{scheme: {}}}
}

// Middleware refuse par défaut : seule une opération marquée Public se passe de token.
func Middleware(api huma.API, tokens Tokens) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		if isPublic(op) {
			next(ctx)
			return
		}
		token, ok := strings.CutPrefix(ctx.Header("Authorization"), "Bearer ")
		caller, known := tokens[sha256.Sum256([]byte(token))]
		if !ok || !known {
			ctx.SetHeader("WWW-Authenticate", "Bearer")
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "token absent ou invalide")
			return
		}
		namespace := ctx.Param(NamespaceParam)
		if caller != Admin && (isAdminOnly(op) || (namespace != "" && namespace != caller)) {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "accès refusé")
			return
		}
		next(ctx)
	}
}

func isPublic(op *huma.Operation) bool {
	return slices.ContainsFunc(op.Security, func(s map[string][]string) bool { return len(s) == 0 })
}

func isAdminOnly(op *huma.Operation) bool {
	return slices.ContainsFunc(op.Security, func(s map[string][]string) bool { return slices.Contains(s[scheme], Admin) })
}
