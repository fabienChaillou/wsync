// Package config lit la configuration depuis l'environnement.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr              string
	DatabaseDSN           string
	AutoMigrate           bool
	TemporalHostPort      string
	TemporalDefaultNS     string
	NamespaceSyncInterval time.Duration
	// LegacyUpstreamURL : URL de l'ancienne API (v1). Vide = pas de proxy legacy.
	LegacyUpstreamURL string
	// LegacySunset : date annoncée de fin de v1 (header Sunset), RFC3339.
	LegacySunset string
}

func Load() Config {
	return Config{
		HTTPAddr:              env("HTTP_ADDR", ":8080"),
		DatabaseDSN:           env("DATABASE_DSN", "host=localhost user=postgres password=postgres dbname=platform port=5432 sslmode=disable"),
		AutoMigrate:           envBool("AUTO_MIGRATE", true),
		TemporalHostPort:      env("TEMPORAL_HOSTPORT", "localhost:7233"),
		TemporalDefaultNS:     env("TEMPORAL_DEFAULT_NAMESPACE", "default"),
		NamespaceSyncInterval: envDuration("NAMESPACE_SYNC_INTERVAL", time.Minute),
		LegacyUpstreamURL:     env("LEGACY_UPSTREAM_URL", ""),
		LegacySunset:          env("LEGACY_SUNSET", ""),
	}
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if b, err := strconv.ParseBool(os.Getenv(k)); err == nil {
		return b
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(k)); err == nil {
		return d
	}
	return def
}
