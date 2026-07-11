package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"lsdb-go/backend/internal/model"
)

type SettingRepository struct{ db *gorm.DB }

func NewSettingRepository(db *gorm.DB) *SettingRepository { return &SettingRepository{db: db} }

// Get returns the stored value for key. found is false when no row exists.
func (r *SettingRepository) Get(key string) (value string, found bool, err error) {
	var setting model.Setting
	err = r.db.Where("key = ?", key).First(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return setting.Value, true, nil
}

// Set upserts key with value, refreshing updated_at.
func (r *SettingRepository) Set(key, value string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&model.Setting{Key: key, Value: value, UpdatedAt: &now}).Error
}
