// Package database ouvre la connexion Postgres via GORM.
package database

import (
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/fabienChaillou/platform/api/internal/model"
)

// Config par défaut partagée (TranslateError : ErrDuplicatedKey, ErrForeignKeyViolated).
func GormConfig() *gorm.Config {
	return &gorm.Config{
		TranslateError: true,
		Logger:         logger.Default.LogMode(logger.Warn),
	}
}

// Open ouvre Postgres.
func Open(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), GormConfig())
	if err != nil {
		return nil, fmt.Errorf("database: open: %w", err)
	}
	return db, nil
}

// Migrate applique l'AutoMigrate GORM (pratique en dev ; en prod préférer
// des migrations versionnées, cf. README).
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(model.All()...)
}
