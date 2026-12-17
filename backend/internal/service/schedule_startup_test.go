package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartupScheduleCRUDDoesNotExecuteImmediately(t *testing.T) {
	var calls atomic.Int32
	svc, _, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		calls.Add(1)
		return "manual output", nil
	})
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	row, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, RunAt: "invalid", CronExpr: "invalid"})
	if err != nil || row.Kind != ScheduleKindStartup || row.RunAt != "" || row.CronExpr != "" {
		t.Fatalf("startup create: %#v %v", row, err)
	}
	updated, err := svc.Update(row.ID, ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, Description: "updated", RunAt: "unused", CronExpr: "unused"})
	if err != nil || updated.RunAt != "" || updated.CronExpr != "" {
		t.Fatalf("startup update: %#v %v", updated, err)
	}
	for _, enabled := range []bool{false, true} {
		if _, err := svc.Update(row.ID, ScheduleInput{Enabled: &enabled}); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("creating, updating or enabling triggered a startup task")
	}
	if _, err := svc.buildRow(0, ScheduleInput{Name: "sync", Kind: ScheduleKindStartup}, true); !errors.Is(err, ErrMissingBase) {
		t.Fatalf("startup invocation skipped validation: %v", err)
	}
	if _, err := svc.RunNow(row.ID); err != nil {
		t.Fatal(err)
	}
	finished := waitScheduleFinished(t, svc, row.ID)
	if calls.Load() != 1 || finished.LastOutput != "manual output" || finished.OnceDone {
		t.Fatalf("startup manual execution: %#v calls=%d", finished, calls.Load())
	}
}

func TestStartupScheduleTriggersOncePerLifecycle(t *testing.T) {
	var calls atomic.Int32
	svc, _, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		return fmt.Sprintf("execution %d", calls.Add(1)), nil
	})
	startup, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup})
	if err != nil {
		t.Fatal(err)
	}
	disabled := false
	inactive, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, Enabled: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	cronRow, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindCron, CronExpr: "0 0 1 1 *"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	} // Not initialized yet.
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("timer initialization launched startup tasks")
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.RunStartupTasks(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	first := waitScheduleFinished(t, svc, startup.ID)
	if calls.Load() != 1 {
		t.Fatalf("startup ran %d times", calls.Load())
	}
	for _, id := range []int64{inactive.ID, cronRow.ID} {
		result, err := svc.Result(id)
		if err != nil || result != nil {
			t.Fatalf("unexpected startup task: %#v %v", result, err)
		}
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	late, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("same lifecycle or late creation triggered another execution")
	}
	svc.Stop()
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	second := waitScheduleFinished(t, svc, startup.ID)
	waitScheduleFinished(t, svc, late.ID)
	if calls.Load() != 3 || second.LastProcessID == first.LastProcessID || second.LastOutput == first.LastOutput {
		t.Fatalf("next lifecycle did not replace results: %#v calls=%d", second, calls.Load())
	}
}

func TestStartupScheduleSharesRunningManualExecution(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	svc, _, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, emit func(string)) (string, error) {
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
	row, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	manual, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("manual task did not start")
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Result(row.ID)
	if err != nil || result.ProcessID != manual.ProcessID || calls.Load() != 1 {
		t.Fatalf("startup duplicated a manual run: %#v %v", result, err)
	}
	close(release)
	waitScheduleFinished(t, svc, row.ID)
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("startup automatically retried after manual completion")
	}
}

func TestStartupScheduleFailureDoesNotBlockOtherTasks(t *testing.T) {
	for _, missingScript := range []bool{false, true} {
		t.Run(fmt.Sprint(missingScript), func(t *testing.T) {
			var calls atomic.Int32
			svc, _, _ := scheduleExecutionFixture(t, func(_ context.Context, _ string, args []string, emit func(string)) (string, error) {
				calls.Add(1)
				emit("output")
				if strings.Contains(strings.Join(args, " "), "startup-broken") {
					return "output", errors.New("failed")
				}
				return "output", nil
			})
			writeOSScripts(t, svc.commands.scriptDir, "windows", "startup-broken", "startup-good")
			broken, err := svc.Create(ScheduleInput{Name: "startup-broken", Kind: ScheduleKindStartup})
			if err != nil {
				t.Fatal(err)
			}
			good, err := svc.Create(ScheduleInput{Name: "startup-good", Kind: ScheduleKindStartup})
			if err != nil {
				t.Fatal(err)
			}
			if missingScript {
				if err := os.Remove(filepath.Join(svc.commands.scriptDir, "windows", "startup-broken.ps1")); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.Start(); err != nil {
				t.Fatal(err)
			}
			if err := svc.RunStartupTasks(); err != nil {
				t.Fatal(err)
			}
			if got := waitScheduleFinished(t, svc, good.ID); got.LastStatus != ScheduleStatusOK || got.LastOutput != "output" {
				t.Fatalf("healthy task failed: %#v", got)
			}
			if !missingScript {
				if got := waitScheduleFinished(t, svc, broken.ID); got.LastStatus != ScheduleStatusError || got.LastOutput != "output" {
					t.Fatalf("failed task lost output: %#v", got)
				}
			}
			before := calls.Load()
			if err := svc.RunStartupTasks(); err != nil {
				t.Fatal(err)
			}
			if calls.Load() != before {
				t.Fatal("failed startup task was retried")
			}
		})
	}
}

func TestStartupDispatchRechecksCurrentTaskKindAndEnabledState(t *testing.T) {
	var calls atomic.Int32
	svc, row, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) { calls.Add(1); return "", nil })
	if got, err := svc.startExecutionForKind(row.ID, true, ScheduleKindStartup); err != nil || got != nil {
		t.Fatalf("changed kind was dispatched: %#v %v", got, err)
	}
	disabled := false
	row, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, Enabled: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.startExecutionForKind(row.ID, true, ScheduleKindStartup); err != nil || got != nil || calls.Load() != 0 {
		t.Fatalf("disabled task was dispatched: %#v %v", got, err)
	}
}

func TestStartupScheduleNewAndReenabledTasksWaitForNextStart(t *testing.T) {
	var calls atomic.Int32
	svc, _, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
		calls.Add(1)
		return "output", nil
	})
	disabled := false
	inactive, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup, Enabled: &disabled})
	if err != nil || inactive.Enabled {
		t.Fatalf("disabled create: %#v %v", inactive, err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	enabled := true
	if _, err := svc.Update(inactive.ID, ScheduleInput{Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	newTask, err := svc.Create(ScheduleInput{Name: "shutdown", Kind: ScheduleKindStartup})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("new or reenabled startup task ran during the current startup")
	}
	svc.Stop()
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunStartupTasks(); err != nil {
		t.Fatal(err)
	}
	waitScheduleFinished(t, svc, inactive.ID)
	waitScheduleFinished(t, svc, newTask.ID)
	if calls.Load() != 2 {
		t.Fatalf("next startup should execute both tasks: %d", calls.Load())
	}
}
