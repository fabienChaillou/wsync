// Package httpx contient les middlewares net/http et la traduction des erreurs.
package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/example/workflow-api/internal/platform/errs"
)

// Middleware enveloppe un http.Handler.
type Middleware func(http.Handler) http.Handler

// Chain applique les middlewares dans l'ordre : le premier est le plus externe.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

const requestIDHeader = "X-Request-Id"

type requestIDKey struct{}

// RequestID attribue un identifiant à chaque requête et le renvoie au client.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := uuid.NewString()
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// AccessLog journalise chaque requête, sans ses en-têtes ni ses paramètres.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		slog.InfoContext(r.Context(), "requête", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "duration", time.Since(start), "requestId", requestID(r.Context()))
	})
}

// Recover transforme une panique en réponse 500.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			slog.ErrorContext(r.Context(), "panique", "err", v, "requestId", requestID(r.Context()), "stack", string(debug.Stack()))
			http.Error(w, "erreur interne", http.StatusInternalServerError)
		}()
		next.ServeHTTP(w, r)
	})
}

// Error traduit une erreur métier en erreur HTTP. Le détail d'une erreur
// imprévue va dans les logs, jamais dans la réponse.
func Error(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, errs.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, errs.ErrConflict):
		return huma.Error409Conflict(err.Error())
	}
	slog.ErrorContext(ctx, "erreur interne", "err", err, "requestId", requestID(ctx))
	return huma.Error500InternalServerError("erreur interne")
}
