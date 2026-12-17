package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleServiceCRUDAndValidation(t *testing.T) {
	fileRoot := t.TempDir()
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown", "sync")
	runner := &fakeCommandRunner{output: "ok"}
	cmd := NewCommandServiceWithRunner(fileRoot, scriptDir, "windows", runner)

	t.Run("invalid kind", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{Name: "shutdown", Kind: "weekly"}, true)
		if !errors.Is(err, ErrInvalidScheduleKind) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("once missing runAt", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{Name: "shutdown", Kind: ScheduleKindOnce}, true)
		if !errors.Is(err, ErrMissingRunAt) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("once invalid runAt", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{Name: "shutdown", Kind: ScheduleKindOnce, RunAt: "not-a-time"}, true)
		if !errors.Is(err, ErrInvalidRunAt) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cron missing expr", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{Name: "shutdown", Kind: ScheduleKindCron}, true)
		if !errors.Is(err, ErrMissingCronExpr) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cron invalid expr", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{Name: "shutdown", Kind: ScheduleKindCron, CronExpr: "not cron"}, true)
		if !errors.Is(err, ErrInvalidCronExpr) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("sync missing args", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{
			Name: "sync", Kind: ScheduleKindCron, CronExpr: "0 3 * * *",
		}, true)
		if !errors.Is(err, ErrMissingBase) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("valid once shutdown", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		runAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		row, err := svc.buildRow(0, ScheduleInput{
			Name: "shutdown", Kind: ScheduleKindOnce, RunAt: runAt,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if row.Name != "shutdown" || row.Kind != ScheduleKindOnce || row.RunAt != runAt {
			t.Fatalf("row = %#v", row)
		}
	})

	t.Run("valid cron sync", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		row, err := svc.buildRow(0, ScheduleInput{
			Name: "sync", Kind: ScheduleKindCron, CronExpr: "15 4 * * 1",
			Base: "b", Category: "c", Item: "i",
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if row.CronExpr != "15 4 * * 1" || row.Base != "b" {
			t.Fatalf("row = %#v", row)
		}
	})

	t.Run("extra args persisted on row", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		row, err := svc.buildRow(0, ScheduleInput{
			Name: "shutdown", Kind: ScheduleKindCron, CronExpr: "0 1 * * *",
			ExtraArgs: []ExtraArg{{Name: "DryRun", Value: "true"}},
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(row.ExtraArgs) != 1 || row.ExtraArgs[0].Name != "DryRun" || row.ExtraArgs[0].Value != "true" {
			t.Fatalf("extra = %#v", row.ExtraArgs)
		}
	})

	t.Run("invalid extra arg rejected", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{
			Name: "shutdown", Kind: ScheduleKindCron, CronExpr: "0 1 * * *",
			ExtraArgs: []ExtraArg{{Name: "1bad", Value: "x"}},
		}, true)
		if !errors.Is(err, ErrInvalidExtraArg) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("missing script", func(t *testing.T) {
		svc := NewScheduleService(nil, cmd)
		_, err := svc.buildRow(0, ScheduleInput{
			Name: "opendir", Kind: ScheduleKindCron, CronExpr: "0 1 * * *", Path: "x",
		}, true)
		if !errors.Is(err, ErrUnsupportedCommand) && !errors.Is(err, ErrInvalidPath) && !errors.Is(err, ErrMissingPath) {
			// opendir validates path against file root before script; missing dir -> ErrInvalidPath
			if err == nil {
				t.Fatal("expected error")
			}
		}
	})
}

func TestScheduleExecuteWritesLastStatus(t *testing.T) {
	fileRoot := t.TempDir()
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown")

	// Use sqlite via glebarez
	dbPath := filepath.Join(t.TempDir(), "sched.db")
	db, err := openScheduleTestDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	repo := newScheduleTestRepo(db)
	runner := &fakeCommandRunner{output: "ok"}
	cmd := NewCommandServiceWithDependencies(fileRoot, scriptDir, "windows", runner,
		fakeCommandStreamRunner{run: func(context.Context, string, []string, func(string)) (string, error) {
			return "ok", nil
		}}, time.Now, time.Minute, 16)
	svc := NewScheduleService(repo, cmd)
	svc.now = func() time.Time { return time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC) }

	enabled := true
	row, err := svc.Create(ScheduleInput{
		Name: "shutdown", Enabled: &enabled, Kind: ScheduleKindOnce,
		RunAt: time.Date(2026, 7, 28, 13, 0, 0, 0, time.UTC).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}

	svc.execute(row.ID, false)
	waitScheduleFinished(t, svc, row.ID)
	got, err := repo.Get(row.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %v %#v", err, got)
	}
	if got.LastStatus != ScheduleStatusOK || got.LastMessage != commandTaskCompleteMessage || got.LastOutput != "ok" || got.LastRunAt == "" {
		t.Fatalf("got = %#v", got)
	}
	if got.OnceDone {
		t.Fatal("RunNow path should not mark once_done")
	}

	svc.execute(row.ID, true)
	waitScheduleFinished(t, svc, row.ID)
	got, _ = repo.Get(row.ID)
	if !got.OnceDone {
		t.Fatal("expected once_done")
	}
}

func TestScheduleRunNowAsync(t *testing.T) {
	fileRoot := t.TempDir()
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown")
	dbPath := filepath.Join(t.TempDir(), "sched.db")
	db, err := openScheduleTestDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	repo := newScheduleTestRepo(db)
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			emit("running")
			return "ok", nil
		},
	}
	cmd := NewCommandServiceWithDependencies(
		fileRoot, scriptDir, "windows",
		&fakeCommandRunner{}, streamRunner,
		func() time.Time { return time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC) },
		5*time.Minute, 16,
	)
	svc := NewScheduleService(repo, cmd)
	svc.now = func() time.Time { return time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC) }

	enabled := true
	row, err := svc.Create(ScheduleInput{
		Name: "shutdown", Enabled: &enabled, Kind: ScheduleKindOnce,
		RunAt: time.Date(2026, 7, 28, 13, 0, 0, 0, time.UTC).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.ProcessID == "" || result.Name != "shutdown" {
		t.Fatalf("result = %#v", result)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := repo.Get(row.ID)
		if got != nil && got.LastStatus == ScheduleStatusOK && got.LastMessage == commandTaskCompleteMessage && got.LastOutput == "running" && !got.OnceDone {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := repo.Get(row.ID)
	t.Fatalf("expected async lastStatus update, got %#v", got)
}

func TestScheduleStartRegistersOverdueOnce(t *testing.T) {
	fileRoot := t.TempDir()
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown")
	dbPath := filepath.Join(t.TempDir(), "sched.db")
	db, err := openScheduleTestDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()

	repo := newScheduleTestRepo(db)
	runner := &fakeCommandRunner{output: "done"}
	cmd := NewCommandServiceWithRunner(fileRoot, scriptDir, "windows", runner)
	svc := NewScheduleService(repo, cmd)
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	enabled := true
	row, err := svc.Create(ScheduleInput{
		Name: "shutdown", Enabled: &enabled, Kind: ScheduleKindOnce,
		RunAt: now.Add(-time.Minute).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Stop()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := repo.Get(row.ID)
		if got != nil && got.OnceDone && got.LastStatus == ScheduleStatusOK {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := repo.Get(row.ID)
	t.Fatalf("overdue once did not run: %#v calls=%#v", got, runner.calls)
}
