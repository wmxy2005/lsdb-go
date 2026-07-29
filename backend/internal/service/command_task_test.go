package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeCommandStreamRunner struct {
	run func(ctx context.Context, exe string, args []string, emit func(string)) (string, error)
}

func (r fakeCommandStreamRunner) Run(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
	return r.run(ctx, exe, args, emit)
}

func TestStartCommandTaskAndReplay(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	runner := &fakeCommandRunner{}
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			emit("line one")
			emit("line two")
			return "", nil
		},
	}
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "sync")
	svc := NewCommandServiceWithDependencies(t.TempDir(), scriptDir, "windows", runner, streamRunner, func() time.Time { return now }, 5*time.Minute, 16)

	result, err := svc.StartCommandTask("sync", "", SyncArgs{Base: "base", Category: "cat", Item: "item"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ProcessID == "" {
		t.Fatal("expected process id")
	}

	time.Sleep(50 * time.Millisecond)

	replay, ch, cancel, err := svc.SubscribeCommandTask(result.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if ch != nil {
		t.Fatal("expected completed task to replay without live channel")
	}
	if len(replay) != 3 {
		t.Fatalf("replay len = %d", len(replay))
	}
	if replay[0].Event != "log" || replay[0].Data.Text != "line one" {
		t.Fatalf("first replay = %#v", replay[0])
	}
	if replay[1].Event != "log" || replay[1].Data.Text != "line two" {
		t.Fatalf("second replay = %#v", replay[1])
	}
	if replay[2].Event != "done" {
		t.Fatalf("done replay = %#v", replay[2])
	}
}

func TestStartCommandTaskLiveSubscriberReceivesEvents(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			emit("hello")
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
				return "", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
	}
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown")
	svc := NewCommandServiceWithDependencies(t.TempDir(), scriptDir, "windows", &fakeCommandRunner{}, streamRunner, func() time.Time { return now }, 5*time.Minute, 16)

	result, err := svc.StartCommandTask("shutdown", "", SyncArgs{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}

	replay, ch, cancel, err := svc.SubscribeCommandTask(result.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if ch == nil {
		t.Fatal("expected live channel")
	}
	if len(replay) == 0 || replay[0].Event != "log" || replay[0].Data.Text != "hello" {
		t.Fatalf("unexpected replay = %#v", replay)
	}

	release <- struct{}{}
	var doneEvent commandTaskEvent
	select {
	case doneEvent = <-ch:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for done event")
	}
	if doneEvent.Event != "done" {
		t.Fatalf("doneEvent = %#v", doneEvent)
	}
}

func TestCancelCommandTask(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	started := make(chan struct{}, 1)
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			emit("working")
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return "", ctx.Err()
		},
	}
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "shutdown")
	svc := NewCommandServiceWithDependencies(t.TempDir(), scriptDir, "windows", &fakeCommandRunner{}, streamRunner, func() time.Time { return now }, 5*time.Minute, 16)

	result, err := svc.StartCommandTask("shutdown", "", SyncArgs{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}

	_, ch, unsub, err := svc.SubscribeCommandTask(result.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer unsub()
	if ch == nil {
		t.Fatal("expected live channel")
	}

	if err := svc.CancelCommandTask(result.ProcessID); err != nil {
		t.Fatal(err)
	}
	// Idempotent after request.
	if err := svc.CancelCommandTask(result.ProcessID); err != nil {
		t.Fatal(err)
	}

	var final commandTaskEvent
	select {
	case final = <-ch:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for cancel event")
	}
	if final.Event != "error" || final.Data.Message != commandTaskCancelledMessage {
		t.Fatalf("final = %#v", final)
	}

	if err := svc.CancelCommandTask(result.ProcessID); err != nil {
		t.Fatalf("cancel finished task: %v", err)
	}
	if err := svc.CancelCommandTask(""); !errors.Is(err, ErrMissingProcessID) {
		t.Fatalf("err = %v", err)
	}
	if err := svc.CancelCommandTask("missing"); !errors.Is(err, ErrCommandTaskNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestStartCommandTaskFailure(t *testing.T) {
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			emit("warn line")
			return "fatal line", errors.New("exit status 1")
		},
	}
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "sync")
	svc := NewCommandServiceWithDependencies(t.TempDir(), scriptDir, "windows", &fakeCommandRunner{}, streamRunner, func() time.Time { return now }, 5*time.Minute, 16)

	result, err := svc.StartSyncTask(SyncArgs{Base: "base", Category: "cat", Item: "item"})
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(50 * time.Millisecond)

	replay, ch, cancel, err := svc.SubscribeSyncTask(result.ProcessID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if ch != nil {
		t.Fatal("expected completed failed task")
	}
	if replay[len(replay)-1].Event != "error" || replay[len(replay)-1].Data.Message != "fatal line" {
		t.Fatalf("replay tail = %#v", replay[len(replay)-1])
	}
}

func TestSubscribeCommandTaskValidationAndExpiry(t *testing.T) {
	current := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	streamRunner := fakeCommandStreamRunner{
		run: func(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
			return "", nil
		},
	}
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "sync")
	svc := NewCommandServiceWithDependencies(t.TempDir(), scriptDir, "windows", &fakeCommandRunner{}, streamRunner, func() time.Time { return current }, time.Minute, 16)

	if _, _, _, err := svc.SubscribeCommandTask(""); !errors.Is(err, ErrMissingProcessID) {
		t.Fatalf("err = %v", err)
	}
	if _, _, _, err := svc.SubscribeCommandTask("missing"); !errors.Is(err, ErrSyncTaskNotFound) {
		t.Fatalf("err = %v", err)
	}

	result, err := svc.StartCommandTask("sync", "", SyncArgs{Base: "base", Category: "cat", Item: "item"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)

	current = current.Add(2 * time.Minute)
	if _, _, _, err := svc.SubscribeCommandTask(result.ProcessID); !errors.Is(err, ErrSyncTaskNotFound) {
		t.Fatalf("err = %v", err)
	}
}
