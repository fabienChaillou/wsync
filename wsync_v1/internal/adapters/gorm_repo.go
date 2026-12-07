// Package adapters : implémentations concrètes des ports de wsync (GORM, Temporal).
package adapters

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"example.com/wsync/internal/wsync"
)

type WorkspaceModel struct {
	ID           string `gorm:"primaryKey"`
	RepoURL      string `gorm:"column:repo_url"`
	VCSBranch    string `gorm:"column:vcs_branch"`
	VCSDirectory string `gorm:"column:vcs_directory"`
}

func (WorkspaceModel) TableName() string { return "workspace" }

type GormWorkspaceRepo struct{ DB *gorm.DB }

func (r *GormWorkspaceRepo) Get(ctx context.Context, id string) (wsync.Workspace, error) {
	var m WorkspaceModel
	err := r.DB.WithContext(ctx).First(&m, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return wsync.Workspace{}, wsync.ErrNotFound
	}
	if err != nil {
		return wsync.Workspace{}, err
	}
	return wsync.Workspace{
		ID: m.ID, RepoURL: m.RepoURL, VCSBranch: m.VCSBranch, VCSDirectory: m.VCSDirectory,
	}, nil
}

func (r *GormWorkspaceRepo) UpdateVCS(ctx context.Context, id, branch, dir string) error {
	return r.DB.WithContext(ctx).
		Model(&WorkspaceModel{}).
		Where("id = ?", id).
		Updates(map[string]any{"vcs_branch": branch, "vcs_directory": dir}).Error
}
