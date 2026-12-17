package database

import (
	"fmt"
	"path/filepath"
	"testing"

	"lsdb-go/backend/internal/model"
)

func TestScheduleCompletionMigrationSeparatesLiveAndCompletedRecords(t *testing.T) {
	for _, version := range []int{0, 12, 13, 14, 15, 16, 17} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "completed.db"))
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			defer sqlDB.Close()
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			finished := &model.CmdSchedule{Name: "shutdown", Kind: "startup", LastStatus: "ok", LastStartedAt: "2026-12-16T11:00:00Z", LastRunAt: "2026-12-16T12:00:00Z", LastProcessID: "finished", LastOutput: "complete output"}
			legacyRunning := &model.CmdSchedule{Name: "shutdown", Kind: "startup", LastStatus: "running", LastStartedAt: "2026-12-16T12:30:00Z", LastProcessID: "old-running", LastMessage: "placeholder", LastOutput: "partial output"}
			legacyFinished := &model.CmdSchedule{Name: "shutdown", Kind: "cron", LastStatus: "error", LastRunAt: "2026-12-16T10:00:00Z", LastOutput: "legacy output"}
			for _, row := range []*model.CmdSchedule{finished, legacyRunning, legacyFinished} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			for _, field := range []string{"active_process_id", "last_attempt_started_at"} {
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
			if err := db.First(&got, finished.ID).Error; err != nil {
				t.Fatal(err)
			}
			if got.LastStatus != finished.LastStatus || got.LastOutput != finished.LastOutput || got.LastStartedAt != finished.LastStartedAt || got.LastRunAt != finished.LastRunAt || got.LastProcessID != finished.LastProcessID || got.LastAttemptStartedAt != finished.LastStartedAt || got.ActiveProcessID != "" {
				t.Fatalf("completed data changed: %#v", got)
			}
			got = model.CmdSchedule{}
			if err := db.First(&got, legacyRunning.ID).Error; err != nil {
				t.Fatal(err)
			}
			if got.ActiveProcessID != legacyRunning.LastProcessID || got.LastAttemptStartedAt != legacyRunning.LastStartedAt || got.LastStatus != "" || got.LastStartedAt != "" || got.LastProcessID != "" || got.LastOutput != "" || got.LastMessage != "" {
				t.Fatalf("running placeholder became completed result: %#v", got)
			}
			got = model.CmdSchedule{}
			if err := db.First(&got, legacyFinished.ID).Error; err != nil || got.LastAttemptStartedAt != legacyFinished.LastRunAt || got.LastOutput != legacyFinished.LastOutput {
				t.Fatalf("legacy attempt backfill: %#v %v", got, err)
			}
			if current, err := userVersion(db); err != nil || current != schemaVersion {
				t.Fatalf("schema version: %d %v", current, err)
			}
			if err := db.Model(finished).Update("last_attempt_started_at", "2026-12-16T13:00:00Z").Error; err != nil {
				t.Fatal(err)
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			got = model.CmdSchedule{}
			if err := db.First(&got, finished.ID).Error; err != nil || got.LastAttemptStartedAt != "2026-12-16T13:00:00Z" || got.LastOutput != finished.LastOutput {
				t.Fatalf("repeated migration reset attempt: %#v %v", got, err)
			}
		})
	}
}
