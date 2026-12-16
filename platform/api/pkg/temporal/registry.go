// Package temporal est la façade Temporal côté API.
//
// Il ne contient AUCUN workflow ni activity (ils vivent dans l'application
// worker). L'API ne fait que :
//   - démarrer un workflow par son nom (catalogue shared/workflows),
//   - lire l'état / le résultat / l'erreur d'une exécution.
//
// Registry gère un client par namespace, en partageant une seule connexion gRPC.
package temporal

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"

	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
)

var (
	ErrUnknownNamespace = errors.New("temporal: unknown namespace")
	ErrNotFound         = errors.New("temporal: workflow execution not found")
)

// Options configure la connexion.
type Options struct {
	HostPort string
	// DefaultNamespace sert à ouvrir la connexion racine ("default" en dev).
	DefaultNamespace string
	Logger           *slog.Logger
}

// ClientProvider est le port utilisé par le Gateway (facile à fausser en test).
type ClientProvider interface {
	Get(namespace string) (client.Client, error)
}

// Registry maintient un client Temporal par namespace connu.
type Registry struct {
	opts    Options
	root    client.Client
	mu      sync.RWMutex
	clients map[string]client.Client
}

var _ ClientProvider = (*Registry)(nil)

// NewRegistry ouvre la connexion racine. Les namespaces sont ajoutés via Sync.
func NewRegistry(opts Options) (*Registry, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.DefaultNamespace == "" {
		opts.DefaultNamespace = "default"
	}
	root, err := client.Dial(client.Options{
		HostPort:  opts.HostPort,
		Namespace: opts.DefaultNamespace,
		Logger:    tlog.NewStructuredLogger(opts.Logger),
	})
	if err != nil {
		return nil, fmt.Errorf("temporal: dial %s: %w", opts.HostPort, err)
	}
	return &Registry{opts: opts, root: root, clients: map[string]client.Client{}}, nil
}

// Sync aligne le registre sur la liste fournie (typiquement la table namespaces).
// Ajoute les nouveaux namespaces, ferme ceux qui ont disparu.
func (r *Registry) Sync(namespaces []string) error {
	wanted := make(map[string]struct{}, len(namespaces))
	for _, ns := range namespaces {
		wanted[ns] = struct{}{}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var errs []error
	for ns := range wanted {
		if _, ok := r.clients[ns]; ok {
			continue
		}
		c, err := client.NewClientFromExisting(r.root, client.Options{
			Namespace: ns,
			Logger:    tlog.NewStructuredLogger(r.opts.Logger),
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("namespace %q: %w", ns, err))
			continue
		}
		r.clients[ns] = c
		r.opts.Logger.Info("temporal namespace registered", "namespace", ns)
	}
	for ns, c := range r.clients {
		if _, ok := wanted[ns]; !ok {
			c.Close()
			delete(r.clients, ns)
			r.opts.Logger.Info("temporal namespace removed", "namespace", ns)
		}
	}
	return errors.Join(errs...)
}

// Get retourne le client du namespace.
func (r *Registry) Get(namespace string) (client.Client, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.clients[namespace]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownNamespace, namespace)
	}
	return c, nil
}

// Namespaces retourne les namespaces enregistrés (triés).
func (r *Registry) Namespaces() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.clients))
	for ns := range r.clients {
		out = append(out, ns)
	}
	sort.Strings(out)
	return out
}

// Close ferme tous les clients puis la connexion racine.
func (r *Registry) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ns, c := range r.clients {
		c.Close()
		delete(r.clients, ns)
	}
	r.root.Close()
}
