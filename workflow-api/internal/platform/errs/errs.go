// Package errs définit les erreurs métier communes à toutes les fonctionnalités.
package errs

import "errors"

var (
	ErrNotFound = errors.New("ressource introuvable")
	ErrConflict = errors.New("la ressource existe déjà")
)
