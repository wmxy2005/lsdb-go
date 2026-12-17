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
	err := r.db.Omit("last_output").Order("id asc").Find(&rows).Error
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
	enabled := row.Enabled
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		// GORM substitutes the model's true default for a zero-value bool.
		// Preserve an explicitly disabled task before making the row visible.
		if !enabled {
			row.Enabled = false
			return tx.Model(row).Update("enabled", false).Error
		}
		return nil
	})
}

func (r *CmdScheduleRepository) Update(row *model.CmdSchedule) error {
	return r.db.Model(&model.CmdSchedule{}).Where("id = ?", row.ID).Select(
		"name", "description", "enabled", "notify_enabled", "kind", "interval_hours", "run_at", "cron_expr", "path",
		"base", "category", "item", "extra_args", "once_done", "updated_at",
	).Updates(row).Error
}

// UpdateExecution never writes command configuration or recreates a deleted row.
func (r *CmdScheduleRepository) UpdateExecution(id int64, processID string, values map[string]any) error {
	query := r.db.Model(&model.CmdSchedule{}).Where("id = ?", id)
	if processID != "" {
		query = query.Where("last_process_id = ?", processID)
	}
	return query.Updates(values).Error
}

func (r *CmdScheduleRepository) ClearActiveExecutions() error {
	return r.db.Model(&model.CmdSchedule{}).Where("active_process_id <> ?", "").Update("active_process_id", "").Error
}

func (r *CmdScheduleRepository) ClearActiveExecution(id int64, processID string) error {
	return r.db.Model(&model.CmdSchedule{}).Where("id = ? AND active_process_id = ?", id, processID).Update("active_process_id", "").Error
}

// FinishExecution commits the complete result and clears only its own active marker.
func (r *CmdScheduleRepository) FinishExecution(id int64, processID string, values map[string]any) error {
	result := r.db.Model(&model.CmdSchedule{}).Where("id = ? AND active_process_id = ?", id, processID).Updates(values)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *CmdScheduleRepository) Delete(id int64) error {
	return r.db.Where("id = ?", id).Delete(&model.CmdSchedule{}).Error
}
