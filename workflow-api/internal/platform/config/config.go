// Package config charge la configuration YAML.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Vault    Vault    `yaml:"vault"`
	Temporal Temporal `yaml:"temporal"`
	Relaunch Relaunch `yaml:"relaunch"`
}

type Server struct {
	Port            int           `yaml:"port"`
	ShutdownTimeout time.Duration `yaml:"shutdownTimeout"`
}

type Database struct {
	Host    string `yaml:"host"`
	Port    int    `yaml:"port"`
	Name    string `yaml:"name"`
	User    string `yaml:"user"`
	SSLMode string `yaml:"sslMode"`
}

type Vault struct {
	Address        string `yaml:"address"`
	Mount          string `yaml:"mount"`
	RoleID         string `yaml:"roleId"`
	DatabaseSecret string `yaml:"databaseSecret"`
	TokensSecret   string `yaml:"tokensSecret"`
}

type Temporal struct {
	Address string `yaml:"address"`
}

type Relaunch struct {
	Interval time.Duration `yaml:"interval"`
}

// Load lit le fichier. Une clé inconnue est une erreur : une faute de frappe ne
// doit pas laisser une valeur par défaut s'appliquer en silence.
func Load(path string) (Config, error) {
	cfg := Config{
		Server:   Server{Port: 8888, ShutdownTimeout: 15 * time.Second},
		Database: Database{Port: 5432, SSLMode: "verify-full"},
		Vault:    Vault{Mount: "secret"},
		Relaunch: Relaunch{Interval: 30 * time.Second},
	}
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", path, err)
	}
	return cfg, nil
}

func (c Config) validate() error {
	var missing []error
	for key, value := range map[string]string{
		"database.host":        c.Database.Host,
		"database.name":        c.Database.Name,
		"database.user":        c.Database.User,
		"vault.address":        c.Vault.Address,
		"vault.databaseSecret": c.Vault.DatabaseSecret,
		"vault.tokensSecret":   c.Vault.TokensSecret,
		"temporal.address":     c.Temporal.Address,
	} {
		if value == "" {
			missing = append(missing, fmt.Errorf("%s est obligatoire", key))
		}
	}
	if c.Relaunch.Interval <= 0 {
		missing = append(missing, errors.New("relaunch.interval doit être positif"))
	}
	return errors.Join(missing...)
}

// DSN construit l'URL PostgreSQL. Le mot de passe vient de Vault.
func (d Database) DSN(password string) string {
	return (&url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(d.User, password),
		Host:     net.JoinHostPort(d.Host, strconv.Itoa(d.Port)),
		Path:     d.Name,
		RawQuery: url.Values{"sslmode": {d.SSLMode}}.Encode(),
	}).String()
}
