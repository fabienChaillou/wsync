// Package legacy gère la cohabitation avec l'ancienne API pendant la migration v2
// (pattern "strangler fig") : tout ce qui n'est pas /v2 part vers l'ancienne API,
// avec des headers de dépréciation standard (RFC 9745 Deprecation, RFC 8594 Sunset).
package legacy

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// Deprecated ajoute Deprecation / Sunset / Link aux réponses legacy.
func Deprecated(next http.Handler, sunset time.Time, successorDoc string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Deprecation", "true")
		if !sunset.IsZero() {
			h.Set("Sunset", sunset.UTC().Format(http.TimeFormat))
		}
		if successorDoc != "" {
			h.Set("Link", "<"+successorDoc+`>; rel="successor-version"`)
		}
		next.ServeHTTP(w, r)
	})
}

// Proxy renvoie un reverse proxy vers l'ancienne API.
func Proxy(upstream string) (http.Handler, error) {
	u, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	return httputil.NewSingleHostReverseProxy(u), nil
}
