package service

import (
	"context"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
	"time"

	"lsdb-go/backend/internal/model"
)

type scheduleNotifierFunc func(context.Context, ScheduleNotification) error

func (f scheduleNotifierFunc) Notify(ctx context.Context, notification ScheduleNotification) error {
	return f(ctx, notification)
}

func receiveScheduleNotification(t *testing.T, notifications <-chan ScheduleNotification) ScheduleNotification {
	t.Helper()
	select {
	case notification := <-notifications:
		return notification
	case <-time.After(2 * time.Second):
		t.Fatal("notification was not sent")
		return ScheduleNotification{}
	}
}

func enableScheduleNotifications(t *testing.T, svc *ScheduleService, row *model.CmdSchedule) {
	t.Helper()
	enabled := true
	updated, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, RunAt: row.RunAt, CronExpr: row.CronExpr, NotifyEnabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	*row = *updated
}

func TestScheduleNotificationConfigurationCompatibility(t *testing.T) {
	svc, row, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "", nil })
	if row.NotifyEnabled {
		t.Fatal("new schedules must default to no notifications")
	}
	enableScheduleNotifications(t, svc, row)
	for _, input := range []ScheduleInput{
		{Name: row.Name, Kind: row.Kind, RunAt: row.RunAt, Description: "old client"},
		{Enabled: new(false)},
	} {
		updated, err := svc.Update(row.ID, input)
		if err != nil || !updated.NotifyEnabled {
			t.Fatalf("omitted notification setting changed: %#v %v", updated, err)
		}
	}
	updated, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, RunAt: row.RunAt, NotifyEnabled: new(false)})
	if err != nil || updated.NotifyEnabled {
		t.Fatalf("explicitly disabling notifications: %#v %v", updated, err)
	}
	enabled, err := svc.Create(ScheduleInput{Name: row.Name, Kind: ScheduleKindStartup, NotifyEnabled: new(true)})
	if err != nil || !enabled.NotifyEnabled {
		t.Fatalf("creating with notifications: %#v %v", enabled, err)
	}
	rows, err := svc.List()
	if err != nil || len(rows) != 2 || rows[0].NotifyEnabled || !rows[1].NotifyEnabled {
		t.Fatalf("list notification configuration: %#v %v", rows, err)
	}
}

func TestScheduleNotificationAllExecutionKindsAndSavedResult(t *testing.T) {
	for _, trigger := range []string{"manual", ScheduleKindOnce, ScheduleKindCron, ScheduleKindStartup} {
		t.Run(trigger, func(t *testing.T) {
			svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
				return "private command output", nil
			})
			kind := trigger
			if trigger == "manual" {
				kind = ScheduleKindOnce
			}
			row := createIntervalSchedule(t, svc, kind, 0)
			enableScheduleNotifications(t, svc, row)
			notifications := make(chan ScheduleNotification, 4)
			svc.notifier = scheduleNotifierFunc(func(ctx context.Context, notification ScheduleNotification) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("notification has no timeout")
				}
				if strings.Contains(notification.Title, "成功") {
					saved, err := svc.repo.Get(row.ID)
					if err != nil || saved.LastStatus != ScheduleStatusOK || saved.LastProcessID != notification.ProcessID || saved.LastOutput != "private command output" {
						t.Errorf("end notification preceded result persistence: %#v %v", saved, err)
					}
				}
				notifications <- notification
				return nil
			})
			if trigger == ScheduleKindStartup {
				if err := svc.Start(); err != nil {
					t.Fatal(err)
				}
				if err := svc.RunStartupTasks(); err != nil {
					t.Fatal(err)
				}
				if err := svc.RunStartupTasks(); err != nil {
					t.Fatal(err)
				}
			} else if _, err := svc.startExecution(row.ID, trigger != "manual"); err != nil {
				t.Fatal(err)
			}
			waitScheduleFinished(t, svc, row.ID)
			start := receiveScheduleNotification(t, notifications)
			end := receiveScheduleNotification(t, notifications)
			if !strings.Contains(start.Title, "开始") || !strings.Contains(end.Title, "成功") || start.ProcessID == "" || start.ProcessID != end.ProcessID || start.ScheduleID != row.ID || strings.Contains(end.Body, "private command output") {
				t.Fatalf("notification pair: %#v %#v", start, end)
			}
			if len(notifications) != 0 {
				t.Fatal("execution produced extra notifications")
			}
		})
	}
}

func TestScheduleNotificationDuplicateExecutionAndEnabledToggle(t *testing.T) {
	svc, row, _ := scheduleExecutionFixture(t, func(ctx context.Context, _ string, _ []string, _ func(string)) (string, error) {
		<-ctx.Done()
		return "cancelled output", ctx.Err()
	})
	enableScheduleNotifications(t, svc, row)
	notifications := make(chan ScheduleNotification, 8)
	svc.notifier = scheduleNotifierFunc(func(_ context.Context, notification ScheduleNotification) error {
		notifications <- notification
		return nil
	})
	first, err := svc.RunNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := receiveScheduleNotification(t, notifications)
	for range 5 {
		if result, err := svc.RunNow(row.ID); err != nil || result.ProcessID != first.ProcessID {
			t.Fatalf("duplicate run: %#v %v", result, err)
		}
	}
	if _, err := svc.startExecution(row.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(row.ID, ScheduleInput{Name: row.Name, Kind: row.Kind, RunAt: row.RunAt, NotifyEnabled: new(false)}); !errors.Is(err, ErrScheduleRunning) {
		t.Fatalf("changing running notification configuration: %v", err)
	}
	if updated, err := svc.Update(row.ID, ScheduleInput{Enabled: new(false)}); err != nil || !updated.NotifyEnabled {
		t.Fatalf("enabled toggle changed notifications: %#v %v", updated, err)
	}
	if err := svc.commands.CancelCommandTask(first.ProcessID); err != nil {
		t.Fatal(err)
	}
	finished := waitScheduleFinished(t, svc, row.ID)
	end := receiveScheduleNotification(t, notifications)
	if !strings.Contains(end.Title, "取消") || end.ProcessID != start.ProcessID || finished.LastStatus != ScheduleStatusError || len(notifications) != 0 {
		t.Fatalf("cancelled notification: %#v, remaining=%d", end, len(notifications))
	}
}

func TestScheduleNotificationSkipsAndRestartDoNotNotify(t *testing.T) {
	svc, _ := newScheduleIntervalFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "", nil })
	notifications := make(chan ScheduleNotification, 8)
	svc.notifier = scheduleNotifierFunc(func(_ context.Context, notification ScheduleNotification) error {
		notifications <- notification
		return nil
	})
	for _, kind := range []string{ScheduleKindOnce, ScheduleKindCron, ScheduleKindStartup} {
		row := createIntervalSchedule(t, svc, kind, 24)
		enableScheduleNotifications(t, svc, row)
		seedScheduleIntervalResult(t, svc, row.ID, time.Now().UTC().Format(time.RFC3339), "")
		if result, err := svc.startExecution(row.ID, true); err != nil || result != nil {
			t.Fatalf("interval skip: %#v %v", result, err)
		}
		if kind == ScheduleKindOnce {
			stored, _ := svc.repo.Get(row.ID)
			if !stored.OnceDone {
				t.Fatal("skipped once trigger was not consumed")
			}
		}
	}
	row := createIntervalSchedule(t, svc, ScheduleKindStartup, 0)
	enableScheduleNotifications(t, svc, row)
	if _, err := svc.Update(row.ID, ScheduleInput{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if result, err := svc.startExecution(row.ID, true); err != nil || result != nil {
		t.Fatalf("disabled skip: %#v %v", result, err)
	}
	if err := svc.repo.UpdateExecution(row.ID, "", map[string]any{"active_process_id": "old-process"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	stored, _ := svc.repo.Get(row.ID)
	if stored.ActiveProcessID != "" || len(notifications) != 0 {
		t.Fatal("restart or skipped execution generated notifications")
	}
}

func TestScheduleNotificationFailureAndTimeoutDoNotBlockCompletion(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "send error", true: "timeout"}[timeout], func(t *testing.T) {
			svc, row, _ := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) {
				return "failed output", errors.New("command failed")
			})
			enableScheduleNotifications(t, svc, row)
			notifications := make(chan ScheduleNotification, 4)
			release := make(chan struct{})
			defer close(release)
			svc.notificationTimeout = time.Second
			svc.notifier = scheduleNotifierFunc(func(ctx context.Context, notification ScheduleNotification) error {
				notifications <- notification
				if timeout && strings.Contains(notification.Title, "开始") {
					<-ctx.Done()
					<-release
					return ctx.Err()
				}
				return errors.New("toast unavailable")
			})
			if _, err := svc.RunNow(row.ID); err != nil {
				t.Fatal(err)
			}
			start := receiveScheduleNotification(t, notifications)
			finished := waitScheduleFinished(t, svc, row.ID)
			if finished.LastStatus != ScheduleStatusError || finished.LastOutput != "failed output" {
				t.Fatalf("notification changed command result: %#v", finished)
			}
			if timeout {
				// Release after verifying the command completed while notification delivery was blocked.
				release <- struct{}{}
			}
			end := receiveScheduleNotification(t, notifications)
			if !strings.Contains(end.Title, "失败") || end.ProcessID != start.ProcessID {
				t.Fatalf("failed execution notification: %#v", end)
			}
		})
	}
}

func TestScheduleNotificationReportsPersistenceFailure(t *testing.T) {
	svc, row, db := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "new output", nil })
	enableScheduleNotifications(t, svc, row)
	seedScheduleIntervalResult(t, svc, row.ID, "2026-12-16T12:00:00Z", "2026-12-16T13:00:00Z")
	if err := db.Exec(`CREATE TRIGGER reject_schedule_result BEFORE UPDATE OF last_status ON cmd_schedules BEGIN SELECT RAISE(ABORT, 'test save failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	notifications := make(chan ScheduleNotification, 4)
	svc.notifier = scheduleNotifierFunc(func(_ context.Context, notification ScheduleNotification) error {
		notifications <- notification
		return nil
	})
	if _, err := svc.RunNow(row.ID); err != nil {
		t.Fatal(err)
	}
	finished := waitScheduleFinished(t, svc, row.ID)
	receiveScheduleNotification(t, notifications)
	end := receiveScheduleNotification(t, notifications)
	if !strings.Contains(end.Title, "成功") || !strings.Contains(end.Body, "保存失败") || finished.LastOutput != "previous complete output" || finished.ActiveProcessID != "" {
		t.Fatalf("save failure lost previous result or notification: %#v %#v", finished, end)
	}
}

func TestScheduleNotificationOffAndFailedStartDoNotNotify(t *testing.T) {
	svc, row, db := scheduleExecutionFixture(t, func(context.Context, string, []string, func(string)) (string, error) { return "", nil })
	notifications := make(chan ScheduleNotification, 4)
	svc.notifier = scheduleNotifierFunc(func(_ context.Context, notification ScheduleNotification) error {
		notifications <- notification
		return nil
	})
	if _, err := svc.RunNow(row.ID); err != nil {
		t.Fatal(err)
	}
	waitScheduleFinished(t, svc, row.ID)
	enableScheduleNotifications(t, svc, row)
	if err := db.Exec(`CREATE TRIGGER reject_schedule_start BEFORE UPDATE OF active_process_id ON cmd_schedules BEGIN SELECT RAISE(ABORT, 'test start failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunNow(row.ID); err == nil {
		t.Fatal("failed start was accepted")
	}
	if len(notifications) != 0 {
		t.Fatal("disabled notifications or failed start generated notifications")
	}
}

func TestScheduleToastPayloadPreservesUnicodeAndEscapesText(t *testing.T) {
	notification := ScheduleNotification{Title: `中文 <test> & "quotes"`, Body: "说明：'$(Invoke-Expression)' `code`\n第二行 & <tag>"}
	payload := scheduleToastXML(notification)
	var parsed struct {
		Duration string `xml:"duration,attr"`
		Binding  struct {
			Template string   `xml:"template,attr"`
			Text     []string `xml:"text"`
		} `xml:"visual>binding"`
	}
	if err := xml.Unmarshal([]byte(payload), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Duration != "short" || parsed.Binding.Template != "ToastGeneric" || len(parsed.Binding.Text) != 2 || parsed.Binding.Text[0] != notification.Title || parsed.Binding.Text[1] != notification.Body {
		t.Fatalf("notification text changed: %#v", parsed)
	}
}
