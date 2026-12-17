package database

import (
	"path/filepath"
	"testing"

	"lsdb-go/backend/internal/model"
)

func TestScheduleNotificationMigrationFromVersion18(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "notifications.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	row := &model.CmdSchedule{Name: "shutdown", Description: "old task", Kind: "startup", Enabled: true,
		IntervalHours: 12, LastStatus: "ok", LastOutput: "previous complete output", LastProcessID: "previous",
		LastStartedAt: "2026-12-16T12:00:00Z", LastRunAt: "2026-12-16T13:00:00Z", LastAttemptStartedAt: "2026-12-16T14:00:00Z"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("ALTER TABLE cmd_schedules DROP COLUMN notify_enabled").Error; err != nil {
		t.Fatal(err)
	}
	if err := setUserVersion(db, 18); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var got model.CmdSchedule
	if err := db.First(&got, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.NotifyEnabled || got.Description != row.Description || got.IntervalHours != row.IntervalHours || got.LastOutput != row.LastOutput || got.LastProcessID != row.LastProcessID || got.LastStartedAt != row.LastStartedAt || got.LastRunAt != row.LastRunAt || got.LastAttemptStartedAt != row.LastAttemptStartedAt {
		t.Fatalf("migration changed existing schedule: %#v", got)
	}
	if version, err := userVersion(db); err != nil || version != 19 {
		t.Fatalf("schema version: %d %v", version, err)
	}
	if err := db.Model(&got).Update("notify_enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&got, row.ID).Error; err != nil || !got.NotifyEnabled {
		t.Fatalf("repeated migration reset notifications: %#v %v", got, err)
	}
}
