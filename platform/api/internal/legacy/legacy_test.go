package legacy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeprecatedHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("legacy:" + r.URL.Path))
	}))
	defer upstream.Close()

	proxy, err := Proxy(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	sunset := time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
	h := Deprecated(proxy, sunset, "/docs")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/workspaces", nil))

	if rec.Body.String() != "legacy:/workspaces" {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if rec.Header().Get("Deprecation") != "true" {
		t.Fatal("missing Deprecation header")
	}
	if rec.Header().Get("Sunset") != "Wed, 30 Jun 2027 00:00:00 GMT" {
		t.Fatalf("Sunset = %q", rec.Header().Get("Sunset"))
	}
}
