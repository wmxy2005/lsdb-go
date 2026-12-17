package database

import (
	"fmt"
	"path/filepath"
	"testing"

	"lsdb-go/backend/internal/model"
)

func TestScheduleResultMigrationPreservesLatestOutput(t *testing.T) {
	for _, version := range []int{0, 12, 13, 14, 15} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "schedule.db"))
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			defer sqlDB.Close()
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			row := &model.CmdSchedule{Name: "shutdown", Kind: "once", LastStatus: "ok", LastMessage: "legacy output"}
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"last_output", "last_started_at", "last_process_id"} {
				if err := db.Exec("ALTER TABLE cmd_schedules DROP COLUMN " + field).Error; err != nil {
					t.Fatal(err)
				}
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
			if got.LastOutput != "legacy output" || got.LastStatus != "ok" || got.Name != row.Name {
				t.Fatalf("legacy result: %#v", got)
			}
			if current, err := userVersion(db); err != nil || current != schemaVersion {
				t.Fatalf("schema version: %d %v", current, err)
			}
			if err := db.Model(row).Update("last_output", "full new output").Error; err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			if err := db.First(&got, row.ID).Error; err != nil || got.LastOutput != "full new output" {
				t.Fatalf("repeated migration changed result: %#v %v", got, err)
			}
		})
	}
}
