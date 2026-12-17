package database

import (
	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
)

func migrateScheduleResults(db *gorm.DB) error {
	return db.Transaction(migrateScheduleResultFields)
}

func migrateScheduleResultFields(db *gorm.DB) error {
	if !db.Migrator().HasTable(&model.CmdSchedule{}) {
		return db.AutoMigrate(&model.CmdSchedule{})
	}
	addedOutput := false
	for _, field := range []string{"LastProcessID", "LastStartedAt", "LastOutput", "IntervalHours", "ActiveProcessID", "LastAttemptStartedAt", "NotifyEnabled"} {
		if !db.Migrator().HasColumn(&model.CmdSchedule{}, field) {
			if err := db.Migrator().AddColumn(&model.CmdSchedule{}, field); err != nil {
				return err
			}
			addedOutput = addedOutput || field == "LastOutput"
		}
	}
	if addedOutput {
		if err := db.Exec("UPDATE cmd_schedules SET last_output = COALESCE(last_message, '') WHERE last_status <> ''").Error; err != nil {
			return err
		}
	}
	if err := db.Exec(`UPDATE cmd_schedules
		SET last_attempt_started_at = COALESCE(NULLIF(last_started_at, ''), last_run_at, '')
		WHERE last_attempt_started_at = ''`).Error; err != nil {
		return err
	}
	// Legacy running rows are placeholders rather than completed results.
	return db.Exec(`UPDATE cmd_schedules SET
		active_process_id = COALESCE(NULLIF(active_process_id, ''), last_process_id, ''),
		last_process_id = '', last_started_at = '', last_run_at = '',
		last_status = '', last_message = '', last_output = ''
		WHERE last_status = 'running'`).Error
}
