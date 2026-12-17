package service

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestScheduleCompletedResultIsWrittenOnlyAfterExecutionEnds(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			var calls atomic.Int32
			started := make(chan struct{}, 1)
			cancelObserved := make(chan struct{}, 1)
			release := make(chan struct{})
			var releaseOnce sync.Once
			now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
			svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
				if calls.Add(1) == 1 {
					return "previous output", nil
				}
				emit("current output")
				started <- struct{}{}
				select {
				case <-ctx.Done():
					cancelObserved <- struct{}{}
					<-release
					return "current output", ctx.Err()
				case <-release:
					if outcome == "failure" {
						return "current output", errors.New("failed")
					}
					return "current output", nil
				}
			})
			t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
			svc.now = func() time.Time { return now }
			if _, err := svc.RunNow(row.ID); err != nil {
				t.Fatal(err)
			}
			waitScheduleFinished(t, svc, row.ID)
			previous, _ := svc.CompletedResult(row.ID)
			now = now.Add(15 * time.Minute)
			begin := now.Format(time.RFC3339)
			current, err := svc.RunNow(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("current task did not start")
			}
			stored, _ := svc.repo.Get(row.ID)
			completed, _ := svc.CompletedResult(row.ID)
			if !reflect.DeepEqual(previous, completed) || stored.LastProcessID != previous.ProcessID || stored.LastOutput != previous.Output || stored.ActiveProcessID != current.ProcessID || stored.LastAttemptStartedAt != begin {
				t.Fatalf("start changed final result: %#v %#v", completed, stored)
			}
			live, err := svc.Result(row.ID)
			if err != nil || live.Status != ScheduleStatusRunning || live.ProcessID != current.ProcessID || live.StartedAt != begin || live.Output != "current output" {
				t.Fatalf("live result: %#v %v", live, err)
			}
			rows, _ := svc.List()
			if !rows[0].Running || rows[0].ProcessID != current.ProcessID || rows[0].LastStatus != previous.Status || rows[0].LastStartedAt != previous.StartedAt || rows[0].LastRunAt != previous.FinishedAt {
				t.Fatalf("list lost completed result: %#v", rows[0])
			}
			// A stale callback must never overwrite the current execution's marker or result.
			if err := svc.repo.FinishExecution(row.ID, previous.ProcessID, map[string]any{"last_output": "stale result", "active_process_id": ""}); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("stale completion: %v", err)
			}
			if outcome == "cancelled" {
				if err := svc.commands.CancelCommandTask(current.ProcessID); err != nil {
					t.Fatal(err)
				}
				select {
				case <-cancelObserved:
				case <-time.After(time.Second):
					t.Fatal("cancellation was not observed")
				}
				completed, _ = svc.CompletedResult(row.ID)
				if !reflect.DeepEqual(previous, completed) {
					t.Fatal("cancel request saved a result before execution stopped")
				}
			}
			now = now.Add(10 * time.Minute)
			end := now.Format(time.RFC3339)
			releaseOnce.Do(func() { close(release) })
			finished := waitScheduleFinished(t, svc, row.ID)
			expected := ScheduleStatusOK
			if outcome != "success" {
				expected = ScheduleStatusError
			}
			if finished.LastStatus != expected || finished.LastProcessID != current.ProcessID || finished.LastOutput != "current output" || finished.LastStartedAt != begin || finished.LastRunAt != end || finished.ActiveProcessID != "" {
				t.Fatalf("final result: %#v", finished)
			}
			final, _ := svc.Result(row.ID)
			completed, _ = svc.CompletedResult(row.ID)
			if !reflect.DeepEqual(final, completed) {
				t.Fatal("finished result endpoints disagree")
			}
		})
	}
}

func TestScheduleFirstRunHasLiveStateWithoutCompletedResult(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		emit("first output")
		started <- struct{}{}
		select {
		case <-release:
			return "first output", nil
		case <-ctx.Done():
			return "first output", ctx.Err()
		}
	})
	t.Cleanup(func() { close(release) })
	current, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}
	completed, err := svc.CompletedResult(row.ID)
	if err != nil || completed != nil {
		t.Fatalf("first run has a fake completed result: %#v %v", completed, err)
	}
	live, err := svc.Result(row.ID)
	if err != nil || live.ProcessID != current.ProcessID || live.Status != ScheduleStatusRunning {
		t.Fatalf("first live result: %#v %v", live, err)
	}
	rows, _ := svc.List()
	if !rows[0].Running || rows[0].LastStatus != "" || rows[0].LastStartedAt != "" || rows[0].LastRunAt != "" {
		t.Fatalf("first list state: %#v", rows[0])
	}
}

func TestScheduleCompletionSaveFailureKeepsPreviousResult(t *testing.T) {
	var calls atomic.Int32
	svc, row, db := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		if calls.Add(1) == 1 {
			return "previous output", nil
		}
		return "current output", nil
	})
	if _, err := svc.RunNow(row.ID); err != nil {
		t.Fatal(err)
	}
	waitScheduleFinished(t, svc, row.ID)
	previous, _ := svc.CompletedResult(row.ID)
	if err := db.Exec(`CREATE TRIGGER reject_final_result BEFORE UPDATE OF last_output ON cmd_schedules WHEN NEW.last_output='current output' BEGIN SELECT RAISE(ABORT,'cannot save result'); END`).Error; err != nil {
		t.Fatal(err)
	}
	current, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored := waitScheduleFinished(t, svc, row.ID)
	completed, _ := svc.CompletedResult(row.ID)
	if !reflect.DeepEqual(previous, completed) || stored.ActiveProcessID != "" {
		t.Fatalf("save failure damaged prior result or left active marker: %#v %#v", completed, stored)
	}
	rows, _ := svc.List()
	if rows[0].Running {
		t.Fatal("save failure left execution running")
	}
	replay, ch, cancel, err := svc.commands.SubscribeCommandTask(current.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if ch != nil || replay[len(replay)-1].Data.Message != "current output" {
		t.Fatal("current output was lost after save failure")
	}
}

func TestScheduleRestartKeepsCompletedResultAndLatestAttemptInterval(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) { calls.Add(1); return "", nil })
	svc.now = func() time.Time { return now }
	row := createIntervalSchedule(t, svc, ScheduleKindStartup, 24)
	seedScheduleIntervalResult(t, svc, row.ID, now.Add(-48*time.Hour).Format(time.RFC3339), now.Add(-47*time.Hour).Format(time.RFC3339))
	attempt := now.Add(-time.Hour).Format(time.RFC3339)
	if err := svc.repo.UpdateExecution(row.ID, "", map[string]any{"active_process_id": "old-process", "last_attempt_started_at": attempt}); err != nil {
		t.Fatal(err)
	}
	previous, _ := svc.CompletedResult(row.ID)
	restarted := NewScheduleService(svc.repo, svc.commands)
	restarted.now = func() time.Time { return now }
	defer restarted.Stop()
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	if err := restarted.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	completed, _ := restarted.CompletedResult(row.ID)
	stored, _ := svc.repo.Get(row.ID)
	if !reflect.DeepEqual(previous, completed) || stored.ActiveProcessID != "" || stored.LastAttemptStartedAt != attempt || calls.Load() != 0 {
		t.Fatalf("restart lost result or latest attempt interval: %#v %#v calls=%d", completed, stored, calls.Load())
	}
}
