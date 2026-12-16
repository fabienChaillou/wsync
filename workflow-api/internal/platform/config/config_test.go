package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func load(t *testing.T, content string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return Load(path)
}

const valid = `
database: {host: db, name: n, user: u}
vault: {address: "http://v", databaseSecret: a, tokensSecret: b}
temporal: {address: "t:7233"}
`

func TestLoad(t *testing.T) {
	cfg, err := load(t, valid+"relaunch: {interval: 1m}\n")
	require.NoError(t, err)
	require.Equal(t, time.Minute, cfg.Relaunch.Interval)
	require.Equal(t, 8888, cfg.Server.Port, "valeur par défaut")
	require.Equal(t, "postgres://u:p%40ss%2F@db:5432/n?sslmode=verify-full", cfg.Database.DSN("p@ss/"))

	_, err = load(t, valid+"tempora1: {}\n")
	require.ErrorContains(t, err, "tempora1")
	_, err = load(t, "server: {port: 1}\n")
	require.ErrorContains(t, err, "vault.address est obligatoire")

	_, err = Load("../../../config.yaml")
	require.NoError(t, err, "le fichier d'exemple doit rester valide")
}
