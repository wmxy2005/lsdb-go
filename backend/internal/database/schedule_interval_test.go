package database

import (
	"fmt"
	"path/filepath"
	"testing"

	"lsdb-go/backend/internal/model"
)

func TestScheduleIntervalMigrationDefaultsAndPreservesExistingResults(t *testing.T) {
	for _, version := range []int{0, 12, 13, 14, 15, 16} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "interval.db"))
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			defer sqlDB.Close()
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			row := &model.CmdSchedule{Name: "shutdown", Kind: "startup", LastStatus: "ok", LastOutput: "full output", LastStartedAt: "2026-12-16T12:00:00Z", LastProcessID: "previous-process"}
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("ALTER TABLE cmd_schedules DROP COLUMN interval_hours").Error; err != nil {
				t.Fatal(err)
			}
			if err := setUserVersion(db, version); err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			var got model.CmdSchedule
			if err := db.First(&got, row.ID).Error; err != nil {
				t.Fatal(err)
			}
			if got.IntervalHours != 0 || got.LastOutput != row.LastOutput || got.LastStartedAt != row.LastStartedAt || got.LastProcessID != row.LastProcessID {
				t.Fatalf("migration changed old results: %#v", got)
			}
			if current, err := userVersion(db); err != nil || current != schemaVersion {
				t.Fatalf("migration version: %d %v", current, err)
			}
			if err := db.Model(row).Update("interval_hours", 12).Error; err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			if err := db.First(&got, row.ID).Error; err != nil || got.IntervalHours != 12 || got.LastOutput != row.LastOutput {
				t.Fatalf("repeated migration reset interval: %#v %v", got, err)
			}
		})
	}
}
