// Package vault lit et écrit des secrets dans un moteur KV v2 de Vault.
package vault

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hashicorp/vault/api"
)

type Config struct {
	Address string
	Mount   string
	// RoleID et SecretID activent l'authentification AppRole. Sans RoleID, le
	// client utilise VAULT_TOKEN.
	RoleID   string
	SecretID string
}

type Client struct {
	api *api.Client
	cfg Config

	mu      sync.Mutex
	renewAt time.Time // zéro : jamais connecté
}

func New(cfg Config) (*Client, error) {
	conf := api.DefaultConfig()
	if conf.Error != nil {
		return nil, fmt.Errorf("vault: %w", conf.Error)
	}
	conf.Address = cfg.Address
	c, err := api.NewClient(conf)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}
	if cfg.RoleID == "" && c.Token() == "" {
		return nil, errors.New("vault: ni roleId dans la configuration, ni VAULT_TOKEN")
	}
	if cfg.RoleID != "" && cfg.SecretID == "" {
		return nil, errors.New("vault: roleId est défini mais VAULT_SECRET_ID est vide")
	}
	return &Client{api: c, cfg: cfg}, nil
}

// Read renvoie les valeurs textuelles d'un secret.
func (c *Client) Read(ctx context.Context, path string) (map[string]string, error) {
	if err := c.login(ctx); err != nil {
		return nil, err
	}
	secret, err := c.api.KVv2(c.cfg.Mount).Get(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("vault: lecture de %s: %w", path, err)
	}
	values := make(map[string]string, len(secret.Data))
	for k, v := range secret.Data {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("vault: %s: la clé %q n'est pas une chaîne", path, k)
		}
		values[k] = s
	}
	return values, nil
}

// Write remplace le contenu d'un secret. KV v2 garde les versions précédentes.
func (c *Client) Write(ctx context.Context, path string, values map[string]string) error {
	if err := c.login(ctx); err != nil {
		return err
	}
	data := make(map[string]any, len(values))
	for k, v := range values {
		data[k] = v
	}
	if _, err := c.api.KVv2(c.cfg.Mount).Put(ctx, path, data); err != nil {
		return fmt.Errorf("vault: écriture de %s: %w", path, err)
	}
	return nil
}

// login se connecte par AppRole, puis à nouveau aux deux tiers de la durée de
// vie du token. Aucune tâche de fond n'est nécessaire.
func (c *Client) login(ctx context.Context) error {
	if c.cfg.RoleID == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.renewAt.IsZero() && time.Now().Before(c.renewAt) {
		return nil
	}
	secret, err := c.api.Logical().WriteWithContext(ctx, "auth/approle/login", map[string]any{
		"role_id":   c.cfg.RoleID,
		"secret_id": c.cfg.SecretID,
	})
	if err != nil {
		return fmt.Errorf("vault: connexion AppRole: %w", err)
	}
	if secret == nil || secret.Auth == nil {
		return errors.New("vault: connexion AppRole: réponse sans token")
	}
	c.api.SetToken(secret.Auth.ClientToken)
	ttl := time.Duration(secret.Auth.LeaseDuration) * time.Second
	if ttl == 0 { // token sans expiration
		ttl = 24 * time.Hour
	}
	c.renewAt = time.Now().Add(ttl * 2 / 3)
	return nil
}
