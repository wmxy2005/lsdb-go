package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
)

func scheduleExecutionFixture(t *testing.T, run func(context.Context, string, []string, func(string)) (string, error)) (*ScheduleService, *model.CmdSchedule, *gorm.DB) {
	t.Helper()
	db, err := openScheduleTestDB(filepath.Join(t.TempDir(), "schedule.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	scripts := t.TempDir()
	writeOSScripts(t, scripts, "windows", "shutdown")
	commands := NewCommandServiceWithDependencies(t.TempDir(), scripts, "windows", &fakeCommandRunner{},
		fakeCommandStreamRunner{run: run}, time.Now, time.Minute, 16)
	svc := NewScheduleService(newScheduleTestRepo(db), commands)
	t.Cleanup(func() {
		svc.Stop()
		svc.running.Range(func(key, value any) bool {
			commands.CancelCommandTask(value.(*commandTask).processID)
			waitScheduleFinished(t, svc, key.(int64))
			return true
		})
	})
	row, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindOnce,
		RunAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	return svc, row, db
}

func waitScheduleFinished(t *testing.T, svc *ScheduleService, id int64) *model.CmdSchedule {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		row, err := svc.repo.Get(id)
		_, running := svc.running.Load(id)
		if err == nil && row != nil && row.LastStatus != ScheduleStatusRunning && !running {
			return row
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("schedule did not finish")
	return nil
}

func TestScheduleExecutionConcurrencyAndRunningOperations(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		calls.Add(1)
		emit("working")
		started <- struct{}{}
		select {
		case <-release:
			return "working", nil
		case <-ctx.Done():
			return "working", ctx.Err()
		}
	})
	first, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	var wg sync.WaitGroup
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := svc.RunNow(row.ID)
			if err != nil || got.ProcessID != first.ProcessID {
				t.Errorf("duplicate run: %#v %v", got, err)
			}
		}()
	}
	wg.Wait()
	svc.execute(row.ID, true)
	if calls.Load() != 1 {
		t.Fatalf("started %d runners", calls.Load())
	}
	rows, err := svc.List()
	if err != nil || !rows[0].Running || rows[0].ProcessID != first.ProcessID || !rows[0].OnceDone {
		t.Fatalf("running list: %#v %v", rows, err)
	}
	result, err := svc.Result(row.ID)
	if err != nil || result.Status != ScheduleStatusRunning || result.Output != "working" {
		t.Fatalf("live result: %#v %v", result, err)
	}
	input := ScheduleInput{Name: row.Name, Kind: row.Kind, RunAt: row.RunAt, Description: "changed"}
	if _, err := svc.Update(row.ID, input); !errors.Is(err, ErrScheduleRunning) {
		t.Fatalf("edit: %v", err)
	}
	if err := svc.Delete(row.ID); !errors.Is(err, ErrScheduleRunning) {
		t.Fatalf("delete: %v", err)
	}
	input.Description = ""
	disabled := false
	input.Enabled = &disabled
	if _, err := svc.Update(row.ID, input); err != nil {
		t.Fatalf("toggle: %v", err)
	}

	other, err := svc.Create(ScheduleInput{Name: row.Name, Kind: ScheduleKindCron, CronExpr: "0 0 1 1 *"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunNow(other.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("other task did not start")
	}
	svc.execute(other.ID, true) // overlapping cron trigger skips its already running task.
	if calls.Load() != 2 {
		t.Fatalf("different IDs should run in parallel: %d", calls.Load())
	}
	close(release)
	got := waitScheduleFinished(t, svc, row.ID)
	waitScheduleFinished(t, svc, other.ID)
	if got.Enabled || !got.OnceDone || got.LastStatus != ScheduleStatusOK {
		t.Fatalf("completion overwrote settings: %#v", got)
	}
}

func TestScheduleExecutionFullReplayPersistenceAndReplacement(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		if calls.Add(1) > 1 {
			emit("new result")
			return "new result", nil
		}
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		var lines []string
		for i := range 650 {
			line := fmt.Sprintf("line %03d", i)
			emit(line)
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n"), nil
	})
	first, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	read, notifications, cancel, err := svc.commands.SubscribeCommandTaskStream(first.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	close(release)
	waitScheduleFinished(t, svc, row.ID)
	// The notification channel is deliberately left unread until after it fills.
	events := read("")
	if len(events) != 651 || events[0].Data.Text != "line 000" || events[650].Event != "done" {
		t.Fatalf("full replay: %d events", len(events))
	}
	if len(read(events[649].ID())) != 1 {
		t.Fatal("cursor replay repeated logs")
	}
	for range notifications {
	}
	result, err := svc.Result(row.ID)
	if err != nil || len(strings.Split(result.Output, "\n")) != 650 {
		t.Fatalf("persisted output: %#v %v", result, err)
	}
	var streamedLines []string
	for _, event := range events {
		if event.Event == "log" {
			streamedLines = append(streamedLines, event.Data.Text)
		}
	}
	if result.Output != strings.Join(streamedLines, "\n") || result.Message != "Command complete" {
		t.Fatalf("completed result changed live log order or duplicated its prefix: %#v", result)
	}
	rows, _ := svc.List()
	if rows[0].LastOutput != "" || len([]rune(rows[0].LastMessage)) > 201 || rows[0].Running {
		t.Fatalf("list carries full output: %#v", rows[0])
	}

	restarted := NewScheduleService(svc.repo, NewCommandServiceWithRunner("", "", "windows", &fakeCommandRunner{}))
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	restarted.Stop()
	afterRestart, err := restarted.Result(row.ID)
	if err != nil || afterRestart.Output != result.Output || afterRestart.ProcessID != first.ProcessID {
		t.Fatalf("restart result: %#v %v", afterRestart, err)
	}
	svc.commands.forgetCommandTask(first.ProcessID)
	if afterExpiry, err := svc.Result(row.ID); err != nil || afterExpiry.Output != result.Output {
		t.Fatal("result depended on command cache")
	}
	second, err := svc.RunNow(row.ID)
	if err != nil || second.ProcessID == first.ProcessID {
		t.Fatalf("second execution: %#v %v", second, err)
	}
	waitScheduleFinished(t, svc, row.ID)
	latest, _ := svc.Result(row.ID)
	if latest.Output != "new result" || latest.ProcessID != second.ProcessID {
		t.Fatalf("old output retained: %#v", latest)
	}
	// An attached reader remains valid even when its task is removed from the registry.
	if len(read(events[649].ID())) != 1 {
		t.Fatal("old attached stream lost its terminal event")
	}
}

func TestScheduleExecutionFailureAndCancellationKeepOutput(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelled), func(t *testing.T) {
			started := make(chan struct{}, 1)
			svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
				emit("partial output")
				started <- struct{}{}
				if cancelled {
					<-ctx.Done()
					return "partial output", ctx.Err()
				}
				return "partial output", errors.New("failed")
			})
			result, err := svc.RunNow(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			<-started
			if cancelled {
				if err := svc.commands.CancelCommandTask(result.ProcessID); err != nil {
					t.Fatal(err)
				}
			}
			got := waitScheduleFinished(t, svc, row.ID)
			if got.LastStatus != ScheduleStatusError || got.LastOutput != "partial output" {
				t.Fatalf("lost output: %#v", got)
			}
			if cancelled && got.LastMessage != commandTaskCancelledMessage {
				t.Fatalf("cancel message: %s", got.LastMessage)
			}
			if err := svc.Delete(row.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Result(row.ID); !errors.Is(err, ErrScheduleNotFound) {
				t.Fatalf("deleted result: %v", err)
			}
		})
	}
}

func TestScheduleExecutionStartFailurePreservesPreviousResult(t *testing.T) {
	var calls atomic.Int32
	svc, row, db := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		calls.Add(1)
		return "saved", nil
	})
	if _, err := svc.RunNow(row.ID); err != nil {
		t.Fatal(err)
	}
	previous := waitScheduleFinished(t, svc, row.ID)
	if err := db.Exec(`CREATE TRIGGER reject_start BEFORE UPDATE OF active_process_id ON cmd_schedules WHEN NEW.active_process_id<>'' BEGIN SELECT RAISE(ABORT,'cannot record start'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunNow(row.ID); err == nil {
		t.Fatal("expected start record failure")
	}
	got, _ := svc.repo.Get(row.ID)
	if calls.Load() != 1 || got.LastProcessID != previous.LastProcessID || got.LastOutput != "saved" {
		t.Fatalf("failed start replaced result: %#v calls=%d", got, calls.Load())
	}
}

func TestScheduleExecutionStartupPreservesCompletedResult(t *testing.T) {
	svc, row, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "", nil })
	if err := svc.repo.UpdateExecution(row.ID, "", map[string]any{
		"last_status": ScheduleStatusOK, "last_process_id": "completed-process", "last_output": "saved output",
		"active_process_id": "interrupted-process", "last_attempt_started_at": "2026-12-16T12:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	got, err := svc.CompletedResult(row.ID)
	stored, _ := svc.repo.Get(row.ID)
	if err != nil || got.Status != ScheduleStatusOK || got.Output != "saved output" || got.ProcessID != "completed-process" || stored.ActiveProcessID != "" || stored.LastAttemptStartedAt != "2026-12-16T12:00:00Z" {
		t.Fatalf("startup changed completed result: %#v %#v %v", got, stored, err)
	}
}

func TestScheduleExecutionRetainsPreviousResultUntilFinish(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		if calls.Add(1) == 1 {
			emit("old result")
			return "old result", nil
		}
		emit("new partial output")
		started <- struct{}{}
		select {
		case <-release:
			return "new partial output", nil
		case <-ctx.Done():
			return "new partial output", ctx.Err()
		}
	})
	first, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitScheduleFinished(t, svc, row.ID)
	readOld, _, cancel, err := svc.commands.SubscribeCommandTaskStream(first.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	second, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("new execution did not start")
	}
	got, err := svc.Result(row.ID)
	if err != nil || got.ProcessID != second.ProcessID || got.Status != ScheduleStatusRunning || got.Output != "new partial output" || got.FinishedAt != "" {
		t.Fatalf("current live result: %#v %v", got, err)
	}
	completed, err := svc.CompletedResult(row.ID)
	stored, _ := svc.repo.Get(row.ID)
	if err != nil || completed.ProcessID != first.ProcessID || completed.Output != "old result" || stored.LastProcessID != first.ProcessID || stored.ActiveProcessID != second.ProcessID {
		t.Fatalf("new run overwrote completed result: %#v %#v %v", completed, stored, err)
	}
	if _, _, cancelOld, err := svc.commands.SubscribeCommandTask(first.ProcessID); err != nil {
		t.Fatalf("old cache removed before completion: %v", err)
	} else {
		cancelOld()
	}
	if events := readOld(""); len(events) != 2 || events[1].Event != "done" {
		t.Fatalf("existing old subscriber lost result: %#v", events)
	}
	close(release)
	finished := waitScheduleFinished(t, svc, row.ID)
	if finished.LastProcessID != second.ProcessID || finished.LastOutput != "new partial output" || finished.ActiveProcessID != "" {
		t.Fatalf("completion did not replace result: %#v", finished)
	}
	if _, _, _, err := svc.commands.SubscribeCommandTask(first.ProcessID); !errors.Is(err, ErrCommandTaskNotFound) {
		t.Fatalf("old cache retained after completion: %v", err)
	}
}
