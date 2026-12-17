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
	"lsdb-go/backend/internal/model"
)

func newScheduleIntervalFixture(t *testing.T, run func(context.Context, string, []string, func(string)) (string, error)) (*ScheduleService, *gorm.DB) {
	t.Helper()
	svc, placeholder, db := scheduleExecutionFixture(t, run)
	if err := svc.Delete(placeholder.ID); err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func createIntervalSchedule(t *testing.T, svc *ScheduleService, kind string, hours int) *model.CmdSchedule {
	t.Helper()
	input := ScheduleInput{Name: "shutdown", Kind: kind, IntervalHours: &hours}
	if kind == ScheduleKindOnce {
		input.RunAt = svc.now().Add(time.Hour).UTC().Format(time.RFC3339)
	}
	if kind == ScheduleKindCron {
		input.CronExpr = "0 0 1 1 *"
	}
	row, err := svc.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func seedScheduleIntervalResult(t *testing.T, svc *ScheduleService, id int64, startedAt, finishedAt string) {
	t.Helper()
	if err := svc.repo.UpdateExecution(id, "", map[string]any{
		"last_started_at": startedAt, "last_run_at": finishedAt, "last_status": ScheduleStatusOK,
		"last_process_id": "previous-process", "last_output": "previous complete output",
		"last_message": "previous summary",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestScheduleIntervalConfigurationValidationAndCompatibility(t *testing.T) {
	svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "", nil })
	for _, hours := range []int{0, 1, 24} {
		row := createIntervalSchedule(t, svc, ScheduleKindStartup, hours)
		if row.IntervalHours != hours {
			t.Fatalf("created interval: %d", row.IntervalHours)
		}
	}
	for _, hours := range []int{-1, 25} {
		if _, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, IntervalHours: &hours}); !errors.Is(err, ErrInvalidScheduleInterval) {
			t.Fatalf("invalid interval %d: %v", hours, err)
		}
	}
	defaultRow, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup})
	if err != nil || defaultRow.IntervalHours != 0 {
		t.Fatalf("default interval: %#v %v", defaultRow, err)
	}
	row := createIntervalSchedule(t, svc, ScheduleKindStartup, 24)
	updated, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, Description: "old client update"})
	if err != nil || updated.IntervalHours != 24 {
		t.Fatalf("omitted interval reset configuration: %#v %v", updated, err)
	}
	disabled := false
	updated, err = svc.Update(row.ID, ScheduleInput{Enabled: &disabled})
	if err != nil || updated.IntervalHours != 24 {
		t.Fatalf("toggle reset interval: %#v %v", updated, err)
	}
	zero := 0
	updated, err = svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, IntervalHours: &zero})
	if err != nil || updated.IntervalHours != 0 {
		t.Fatalf("clearing interval: %#v %v", updated, err)
	}
	invalid := 25
	if _, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, IntervalHours: &invalid}); !errors.Is(err, ErrInvalidScheduleInterval) {
		t.Fatalf("invalid update: %v", err)
	}
	stored, _ := svc.repo.Get(row.ID)
	if stored.IntervalHours != 0 {
		t.Fatal("invalid update changed stored interval")
	}
}

func TestScheduleIntervalAutomaticExecutionBoundaries(t *testing.T) {
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                                                string
		hours                                               int
		elapsed                                             time.Duration
		first, legacy, recentlyFinished, invalidTimes, skip bool
	}{
		{name: "unrestricted", hours: 0, elapsed: time.Minute},
		{name: "below one hour", hours: 1, elapsed: time.Hour - time.Second, skip: true},
		{name: "exactly one hour", hours: 1, elapsed: time.Hour},
		{name: "above one hour", hours: 1, elapsed: time.Hour + time.Second},
		{name: "below twenty four hours", hours: 24, elapsed: 24*time.Hour - time.Second, skip: true},
		{name: "exactly twenty four hours", hours: 24, elapsed: 24 * time.Hour},
		{name: "first execution", hours: 24, first: true},
		{name: "legacy recent completion", hours: 1, elapsed: 30 * time.Minute, legacy: true, skip: true},
		{name: "legacy boundary", hours: 1, elapsed: time.Hour, legacy: true},
		{name: "use start rather than finish", hours: 1, elapsed: 2 * time.Hour, recentlyFinished: true},
		{name: "no valid prior time", hours: 24, invalidTimes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
				calls.Add(1)
				return "new output", nil
			})
			svc.now = func() time.Time { return base }
			row := createIntervalSchedule(t, svc, ScheduleKindCron, tc.hours)
			if !tc.first {
				startedAt := base.Add(-tc.elapsed).Format(time.RFC3339)
				finishedAt := startedAt
				if tc.legacy {
					startedAt = ""
				}
				if tc.recentlyFinished {
					finishedAt = base.Add(-time.Minute).Format(time.RFC3339)
				}
				if tc.invalidTimes {
					startedAt, finishedAt = "invalid", "invalid"
				}
				seedScheduleIntervalResult(t, svc, row.ID, startedAt, finishedAt)
			}
			before, _ := svc.Result(row.ID)
			result, err := svc.startExecution(row.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			if tc.skip {
				if result != nil || calls.Load() != 0 {
					t.Fatalf("interval did not skip: %#v calls=%d", result, calls.Load())
				}
				after, _ := svc.Result(row.ID)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("skip replaced result: before=%#v after=%#v", before, after)
				}
			} else {
				if result == nil {
					t.Fatal("eligible execution was skipped")
				}
				finished := waitScheduleFinished(t, svc, row.ID)
				if calls.Load() != 1 || finished.LastOutput != "new output" || finished.LastStartedAt != base.Format(time.RFC3339) {
					t.Fatalf("execution: %#v calls=%d", finished, calls.Load())
				}
			}
		})
	}
}

func TestScheduleIntervalAppliesToAllAutomaticKinds(t *testing.T) {
	for _, kind := range []string{ScheduleKindOnce, ScheduleKindCron, ScheduleKindStartup} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
			svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) { calls.Add(1); return "", nil })
			svc.now = func() time.Time { return now }
			row := createIntervalSchedule(t, svc, kind, 12)
			seedScheduleIntervalResult(t, svc, row.ID, now.Add(-time.Hour).Format(time.RFC3339), now.Add(-time.Minute).Format(time.RFC3339))
			before, _ := svc.Result(row.ID)
			if kind == ScheduleKindStartup {
				if err := svc.Start(); err != nil {
					t.Fatal(err)
				}
				if err := svc.RunStartupTasks(); err != nil {
					t.Fatal(err)
				}
			} else {
				if result, err := svc.startExecution(row.ID, true); err != nil || result != nil {
					t.Fatalf("automatic skip: %#v %v", result, err)
				}
			}
			after, _ := svc.Result(row.ID)
			if calls.Load() != 0 || !reflect.DeepEqual(before, after) {
				t.Fatalf("skip changed execution result: %#v calls=%d", after, calls.Load())
			}
			stored, _ := svc.repo.Get(row.ID)
			if kind == ScheduleKindOnce && !stored.OnceDone {
				t.Fatal("skipped once schedule was not consumed")
			}
			now = now.Add(24 * time.Hour)
			if kind == ScheduleKindStartup {
				if err := svc.RunStartupTasks(); err != nil {
					t.Fatal(err)
				}
			} else if kind == ScheduleKindOnce {
				svc.execute(row.ID, true)
			}
			if calls.Load() != 0 {
				t.Fatal("skipped startup or once schedule was automatically retried")
			}
		})
	}
}

func TestScheduleIntervalManualSuccessFailureAndCancellationCount(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			var calls atomic.Int32
			started := make(chan struct{}, 1)
			base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
			svc, _ := newScheduleIntervalFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
				calls.Add(1)
				emit("manual output")
				started <- struct{}{}
				if outcome == "cancelled" {
					<-ctx.Done()
					return "manual output", ctx.Err()
				}
				if outcome == "failure" {
					return "manual output", errors.New("failed")
				}
				return "manual output", nil
			})
			svc.now = func() time.Time { return base }
			row := createIntervalSchedule(t, svc, ScheduleKindCron, 24)
			seedScheduleIntervalResult(t, svc, row.ID, base.Add(-time.Hour).Format(time.RFC3339), base.Add(-time.Minute).Format(time.RFC3339))
			manual, err := svc.RunNow(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("manual execution did not start")
			}
			if outcome == "cancelled" {
				if err := svc.commands.CancelCommandTask(manual.ProcessID); err != nil {
					t.Fatal(err)
				}
			}
			finished := waitScheduleFinished(t, svc, row.ID)
			if finished.LastStartedAt != base.Format(time.RFC3339) || finished.LastOutput != "manual output" {
				t.Fatalf("manual execution did not update last start: %#v", finished)
			}
			expectedStatus := ScheduleStatusOK
			if outcome != "success" {
				expectedStatus = ScheduleStatusError
			}
			if finished.LastStatus != expectedStatus {
				t.Fatalf("manual outcome: %s", finished.LastStatus)
			}
			before, _ := svc.Result(row.ID)
			if result, err := svc.startExecution(row.ID, true); err != nil || result != nil || calls.Load() != 1 {
				t.Fatalf("manual outcome did not enforce interval: %#v %v calls=%d", result, err, calls.Load())
			}
			after, _ := svc.Result(row.ID)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("automatic skip overwrote manual result")
			}
		})
	}
}

func TestScheduleIntervalPersistsAcrossStartupLifecycles(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		calls.Add(1)
		return "startup output", nil
	})
	svc.now = func() time.Time { return now }
	row := createIntervalSchedule(t, svc, ScheduleKindStartup, 24)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	first := waitScheduleFinished(t, svc, row.ID)
	svc.Stop()
	svc.commands.forgetCommandTask(first.LastProcessID)
	restarted := NewScheduleService(svc.repo, svc.commands)
	restarted.now = func() time.Time { return now }
	defer restarted.Stop()
	now = now.Add(time.Hour)
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	if err := restarted.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	result, err := restarted.Result(row.ID)
	if err != nil || calls.Load() != 1 || result.ProcessID != first.LastProcessID || result.Output != first.LastOutput {
		t.Fatalf("restart ignored persisted interval: %#v %v calls=%d", result, err, calls.Load())
	}
	restarted.Stop()
	now = now.Add(23 * time.Hour)
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	if err := restarted.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	second := waitScheduleFinished(t, restarted, row.ID)
	if calls.Load() != 2 || second.LastProcessID == first.LastProcessID {
		t.Fatalf("eligible restart was skipped: %#v calls=%d", second, calls.Load())
	}
}

func TestScheduleIntervalConcurrentTriggersAndRunningUpdates(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	base := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc, _ := newScheduleIntervalFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
		calls.Add(1)
		emit("output")
		started <- struct{}{}
		select {
		case <-release:
			return "output", nil
		case <-ctx.Done():
			return "output", ctx.Err()
		}
	})
	svc.now = func() time.Time { return base }
	row := createIntervalSchedule(t, svc, ScheduleKindCron, 1)
	var wg sync.WaitGroup
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.startExecution(row.ID, true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	if calls.Load() != 1 {
		t.Fatalf("concurrent automatic starts: %d", calls.Load())
	}
	two := 2
	if _, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, CronExpr: row.CronExpr, IntervalHours: &two}); !errors.Is(err, ErrScheduleRunning) {
		t.Fatalf("running interval edit: %v", err)
	}
	disabled := false
	if _, err := svc.Update(row.ID, ScheduleInput{Enabled: &disabled, IntervalHours: &two}); !errors.Is(err, ErrScheduleRunning) {
		t.Fatalf("combined toggle bypassed running edit restriction: %v", err)
	}
	updated, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, CronExpr: row.CronExpr, Enabled: &disabled})
	if err != nil || updated.IntervalHours != 1 {
		t.Fatalf("old client toggle changed interval: %#v %v", updated, err)
	}
	if _, err := svc.Update(row.ID, ScheduleInput{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	close(release)
	finished := waitScheduleFinished(t, svc, row.ID)
	if finished.IntervalHours != 1 || finished.Enabled {
		t.Fatalf("completion changed configuration: %#v", finished)
	}
}

func TestScheduleIntervalSkippedTriggerKeepsNextEligibleTime(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		calls.Add(1)
		return "new output", nil
	})
	svc.now = func() time.Time { return now }
	row := createIntervalSchedule(t, svc, ScheduleKindCron, 1)
	seedScheduleIntervalResult(t, svc, row.ID, now.Add(-30*time.Minute).Format(time.RFC3339), now.Add(-time.Minute).Format(time.RFC3339))
	if result, err := svc.startExecution(row.ID, true); err != nil || result != nil {
		t.Fatalf("recent trigger was not skipped: %#v %v", result, err)
	}
	now = now.Add(30 * time.Minute)
	if result, err := svc.startExecution(row.ID, true); err != nil || result == nil {
		t.Fatalf("next eligible trigger was skipped: %#v %v", result, err)
	}
	if finished := waitScheduleFinished(t, svc, row.ID); calls.Load() != 1 || finished.LastOutput != "new output" {
		t.Fatalf("next trigger: %#v calls=%d", finished, calls.Load())
	}
}
