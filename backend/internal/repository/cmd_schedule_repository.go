package repository

import (
	"errors"

	"gorm.io/gorm"

	"lsdb-go/backend/internal/model"
)

type CmdScheduleRepository struct{ db *gorm.DB }

func NewCmdScheduleRepository(db *gorm.DB) *CmdScheduleRepository {
	return &CmdScheduleRepository{db: db}
}

func (r *CmdScheduleRepository) List() ([]model.CmdSchedule, error) {
	var rows []model.CmdSchedule
	err := r.db.Order("id asc").Find(&rows).Error
	return rows, err
}

func (r *CmdScheduleRepository) ListEnabled() ([]model.CmdSchedule, error) {
	var rows []model.CmdSchedule
	err := r.db.Where("enabled = ?", true).Order("id asc").Find(&rows).Error
	return rows, err
}

func (r *CmdScheduleRepository) Get(id int64) (*model.CmdSchedule, error) {
	var row model.CmdSchedule
	err := r.db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *CmdScheduleRepository) Create(row *model.CmdSchedule) error {
	return r.db.Create(row).Error
}

func (r *CmdScheduleRepository) Update(row *model.CmdSchedule) error {
	return r.db.Save(row).Error
}

func (r *CmdScheduleRepository) Delete(id int64) error {
	return r.db.Where("id = ?", id).Delete(&model.CmdSchedule{}).Error
}
