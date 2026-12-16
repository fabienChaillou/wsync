// Package config lit la configuration du worker depuis l'environnement.
package config

import (
	"os"
	"strings"
)

type Config struct {
	APIBaseURL       string // ex: http://localhost:8080/v2
	APIToken         string // optionnel
	TemporalHostPort string
	// Namespaces : si vide, la liste est lue depuis l'API (GET /v2/namespaces).
	Namespaces []string
}

func Load() Config {
	return Config{
		APIBaseURL:       env("API_BASE_URL", "http://localhost:8080/v2"),
		APIToken:         os.Getenv("API_TOKEN"),
		TemporalHostPort: env("TEMPORAL_HOSTPORT", "localhost:7233"),
		Namespaces:       splitCSV(os.Getenv("WORKER_NAMESPACES")),
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
