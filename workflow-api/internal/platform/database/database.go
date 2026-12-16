// Package database ouvre la connexion GORM.
package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/example/workflow-api/internal/platform/errs"
)

// Open se connecte et vérifie que la base répond.
func Open(ctx context.Context, dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		// Tables au singulier : action, namespace, variable, workflow.
		NamingStrategy: schema.NamingStrategy{SingularTable: true},
		TranslateError: true, // donne gorm.ErrDuplicatedKey
		Logger: logger.NewSlogLogger(slog.Default(), logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true, // pas de valeurs dans les logs
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("base de données: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("base de données: %w", err)
	}
	return db, nil
}

// Error traduit les erreurs GORM en erreurs métier.
func Error(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return errs.ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return errs.ErrConflict
	}
	return err
}
