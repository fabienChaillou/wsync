// Package variable gère les variables d'un namespace. La valeur d'une variable
// secrète est stockée dans Vault ; la base n'en garde que le chemin.
package variable

import (
	"context"
	"fmt"

	"github.com/example/workflow-api/internal/namespace"
)

// SecretKey est la clé qui contient la valeur dans le secret Vault.
const SecretKey = "value"

type Variable struct {
	NamespaceID string
	Key         string
	// Value contient la valeur, ou le chemin Vault si Secret est vrai.
	Value  string
	Secret bool
}

type Repository interface {
	Save(ctx context.Context, v Variable) error // crée ou remplace
	List(ctx context.Context, namespaceID string) ([]Variable, error)
}

type NamespaceFinder interface {
	FindByName(ctx context.Context, name string) (namespace.Namespace, error)
}

type SecretWriter interface {
	Write(ctx context.Context, path string, values map[string]string) error
}

type Service struct {
	repo       Repository
	namespaces NamespaceFinder
	secrets    SecretWriter
}

func NewService(repo Repository, namespaces NamespaceFinder, secrets SecretWriter) *Service {
	return &Service{repo: repo, namespaces: namespaces, secrets: secrets}
}

func (s *Service) Set(ctx context.Context, ns, key, value string, secret bool) error {
	n, err := s.namespaces.FindByName(ctx, ns)
	if err != nil {
		return err
	}
	v := Variable{NamespaceID: n.ID, Key: key, Value: value, Secret: secret}
	if secret {
		// Vault d'abord : la base ne doit jamais pointer vers un secret absent.
		v.Value = fmt.Sprintf("namespaces/%s/%s", n.Name, key)
		if err := s.secrets.Write(ctx, v.Value, map[string]string{SecretKey: value}); err != nil {
			return err
		}
	}
	return s.repo.Save(ctx, v)
}

func (s *Service) List(ctx context.Context, ns string) ([]Variable, error) {
	n, err := s.namespaces.FindByName(ctx, ns)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, n.ID)
}
