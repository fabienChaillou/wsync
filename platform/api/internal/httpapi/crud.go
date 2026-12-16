// Package httpapi contient les handlers Huma. Ils ne dépendent que de ports
// (repository.Store, temporal.Reader, ActionRunner), jamais de GORM ni du SDK.
package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/fabienChaillou/platform/api/internal/repository"
)

// Resource décrit une ressource CRUD.
//
//	M : modèle GORM renvoyé par l'API
//	C : corps de création
//	U : corps de mise à jour partielle (PATCH, champs pointeurs)
type Resource[M, C, U any] struct {
	Singular string // "action"
	Plural   string // "actions" → chemin /actions
	Tag      string
	New      func(C) M   // C → nouveau modèle
	Apply    func(*M, U) // applique un patch
	Disable  map[Op]bool // opérations à ne pas exposer
}

// Op identifie une opération CRUD.
type Op string

const (
	OpList   Op = "list"
	OpGet    Op = "get"
	OpCreate Op = "create"
	OpUpdate Op = "update"
	OpDelete Op = "delete"
)

// ---- Entrées / sorties génériques ----

type IDInput struct {
	ID string `path:"id" format:"uuid" doc:"UUID de la ressource"`
}

type ListInput struct {
	Limit  int `query:"limit" default:"20" minimum:"1" maximum:"100"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type ListBody[M any] struct {
	Items  []M   `json:"items"`
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

type ListOutput[M any] struct{ Body ListBody[M] }

type ItemOutput[M any] struct{ Body *M }

type CreateInput[C any] struct{ Body C }

type UpdateInput[U any] struct {
	ID   string `path:"id" format:"uuid" doc:"UUID de la ressource"`
	Body U
}

// RegisterCRUD enregistre list/get/create/update/delete pour une ressource.
func RegisterCRUD[M, C, U any](api huma.API, store repository.Store[M], res Resource[M, C, U]) {
	base := "/" + res.Plural
	item := base + "/{id}"
	tags := []string{res.Tag}
	notFound := res.Singular + " not found"

	if !res.Disable[OpList] {
		huma.Register(api, huma.Operation{
			OperationID: "list-" + res.Plural, Method: http.MethodGet, Path: base,
			Summary: "List " + res.Plural, Tags: tags,
		}, func(ctx context.Context, in *ListInput) (*ListOutput[M], error) {
			items, total, err := store.List(ctx, repository.Query{Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			return &ListOutput[M]{Body: ListBody[M]{Items: items, Total: total, Limit: in.Limit, Offset: in.Offset}}, nil
		})
	}

	if !res.Disable[OpGet] {
		huma.Register(api, huma.Operation{
			OperationID: "get-" + res.Singular, Method: http.MethodGet, Path: item,
			Summary: "Get " + res.Singular, Tags: tags,
		}, func(ctx context.Context, in *IDInput) (*ItemOutput[M], error) {
			id, err := parseID(in.ID)
			if err != nil {
				return nil, err
			}
			m, err := store.Get(ctx, id)
			if err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			return &ItemOutput[M]{Body: m}, nil
		})
	}

	if !res.Disable[OpCreate] {
		huma.Register(api, huma.Operation{
			OperationID: "create-" + res.Singular, Method: http.MethodPost, Path: base,
			Summary: "Create " + res.Singular, Tags: tags, DefaultStatus: http.StatusCreated,
		}, func(ctx context.Context, in *CreateInput[C]) (*ItemOutput[M], error) {
			m := res.New(in.Body)
			if err := store.Create(ctx, &m); err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			return &ItemOutput[M]{Body: &m}, nil
		})
	}

	if !res.Disable[OpUpdate] {
		huma.Register(api, huma.Operation{
			OperationID: "update-" + res.Singular, Method: http.MethodPatch, Path: item,
			Summary: "Update " + res.Singular, Tags: tags,
		}, func(ctx context.Context, in *UpdateInput[U]) (*ItemOutput[M], error) {
			id, err := parseID(in.ID)
			if err != nil {
				return nil, err
			}
			m, err := store.Get(ctx, id)
			if err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			res.Apply(m, in.Body)
			if err := store.Update(ctx, m); err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			return &ItemOutput[M]{Body: m}, nil
		})
	}

	if !res.Disable[OpDelete] {
		huma.Register(api, huma.Operation{
			OperationID: "delete-" + res.Singular, Method: http.MethodDelete, Path: item,
			Summary: "Delete " + res.Singular, Tags: tags, DefaultStatus: http.StatusNoContent,
		}, func(ctx context.Context, in *IDInput) (*struct{}, error) {
			id, err := parseID(in.ID)
			if err != nil {
				return nil, err
			}
			if err := store.Delete(ctx, id); err != nil {
				return nil, toHTTPError(ctx, err, notFound)
			}
			return nil, nil
		})
	}
}

// ChildListInput : liste paginée des enfants d'une ressource.
type ChildListInput struct {
	ID     string `path:"id" format:"uuid" doc:"UUID du parent"`
	Limit  int    `query:"limit" default:"20" minimum:"1" maximum:"100"`
	Offset int    `query:"offset" default:"0" minimum:"0"`
}

// RegisterChildList expose GET /{parents}/{id}/{children} filtré par clé étrangère.
func RegisterChildList[M any](api huma.API, store repository.Store[M], parentPlural, childPlural, foreignKey, tag string) {
	huma.Register(api, huma.Operation{
		OperationID: "list-" + parentPlural + "-" + childPlural,
		Method:      http.MethodGet,
		Path:        "/" + parentPlural + "/{id}/" + childPlural,
		Summary:     "List " + childPlural + " of a " + parentPlural,
		Tags:        []string{tag},
	}, func(ctx context.Context, in *ChildListInput) (*ListOutput[M], error) {
		parentID, err := parseID(in.ID)
		if err != nil {
			return nil, err
		}
		items, total, err := store.List(ctx, repository.Query{
			Limit: in.Limit, Offset: in.Offset,
			Where: map[string]any{foreignKey: parentID},
		})
		if err != nil {
			return nil, toHTTPError(ctx, err, "not found")
		}
		return &ListOutput[M]{Body: ListBody[M]{Items: items, Total: total, Limit: in.Limit, Offset: in.Offset}}, nil
	})
}

// parseID : Huma valide déjà format:"uuid", ceci est un filet de sécurité sans panic.
func parseID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, huma.Error422UnprocessableEntity("invalid uuid", err)
	}
	return id, nil
}
