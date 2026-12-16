// Package temporal fournit un client Temporal par namespace.
package temporal

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
)

// Clients partage une seule connexion entre tous les namespaces. Elle n'est
// ouverte qu'au premier usage : l'API démarre même si Temporal est arrêté.
type Clients struct {
	address string

	mu          sync.Mutex
	root        client.Client
	byNamespace map[string]client.Client
}

func NewClients(address string) *Clients {
	return &Clients{address: address, byNamespace: map[string]client.Client{}}
}

func (c *Clients) For(ctx context.Context, namespace string) (client.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.byNamespace[namespace]; ok {
		return cl, nil
	}
	opts := client.Options{HostPort: c.address, Namespace: namespace, Logger: log.NewStructuredLogger(slog.Default())}
	var cl client.Client
	var err error
	if c.root == nil {
		cl, err = client.DialContext(ctx, opts)
	} else {
		cl, err = client.NewClientFromExistingWithContext(ctx, c.root, opts)
	}
	if err != nil {
		return nil, fmt.Errorf("temporal: namespace %q: %w", namespace, err)
	}
	if c.root == nil {
		c.root = cl
	}
	c.byNamespace[namespace] = cl
	return cl, nil
}

func (c *Clients) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cl := range c.byNamespace {
		cl.Close()
	}
	c.byNamespace, c.root = map[string]client.Client{}, nil
}
