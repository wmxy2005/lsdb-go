package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"lsdb-go/backend/internal/model"
)

// ScheduleNotification contains display text only, never command arguments or output.
type ScheduleNotification struct {
	ScheduleID int64
	ProcessID  string
	Title      string
	Body       string
}

// ScheduleNotifier sends a notification on the backend host. Implementations must
// honor the context deadline; errors must not affect the command's lifecycle.
type ScheduleNotifier interface {
	Notify(context.Context, ScheduleNotification) error
}

func (s *ScheduleService) beginExecutionNotifications(row *model.CmdSchedule, processID string, startedAt time.Time) func(error, string, error) {
	if !row.NotifyEnabled || s.notifier == nil {
		return func(error, string, error) {}
	}
	// Snapshot configuration so later enabled changes cannot suppress the end alert.
	notifier := s.notifier
	timeout := s.notificationTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	body := fmt.Sprintf("任务：%s (#%d)", notificationText(row.Name, 100), row.ID)
	if description := notificationText(row.Description, 160); description != "" {
		body += "\n说明：" + description
	}
	start := ScheduleNotification{
		ScheduleID: row.ID, ProcessID: processID, Title: "LSDB · 任务开始执行",
		Body: body + "\n开始时间：" + startedAt.Local().Format("2006-01-02 15:04:05"),
	}
	finished := make(chan ScheduleNotification, 1)
	go func() {
		// One worker per execution preserves the order even when the command ends
		// before the first notification is sent. Neither send blocks the command.
		sendScheduleNotification(notifier, timeout, start)
		sendScheduleNotification(notifier, timeout, <-finished)
	}()
	var once sync.Once
	return func(runErr error, message string, saveErr error) {
		once.Do(func() {
			title := "LSDB · 任务执行成功"
			if message == commandTaskCancelledMessage {
				title = "LSDB · 任务已取消"
			} else if runErr != nil {
				title = "LSDB · 任务执行失败"
			}
			endedAt := s.now()
			endBody := body + "\n结束时间：" + endedAt.Local().Format("2006-01-02 15:04:05")
			if saveErr != nil {
				endBody += "\n执行结果保存失败，请查看后端日志。"
			}
			finished <- ScheduleNotification{ScheduleID: row.ID, ProcessID: processID, Title: title, Body: endBody}
		})
	}
}

func sendScheduleNotification(notifier ScheduleNotifier, timeout time.Duration, notification ScheduleNotification) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := notifier.Notify(ctx, notification); err != nil {
		log.Printf("schedule notification id=%d processId=%s: %v", notification.ScheduleID, notification.ProcessID, err)
	}
}

func notificationText(value string, limit int) string {
	text := []rune(strings.Join(strings.Fields(value), " "))
	if len(text) > limit {
		return string(text[:limit]) + "…"
	}
	return string(text)
}

// Build the payload as XML data rather than interpolating user text into a script.
func scheduleToastXML(notification ScheduleNotification) string {
	var payload bytes.Buffer
	payload.WriteString(`<toast duration="short"><visual><binding template="ToastGeneric"><text>`)
	xml.EscapeText(&payload, []byte(notification.Title))
	payload.WriteString(`</text><text>`)
	xml.EscapeText(&payload, []byte(notification.Body))
	payload.WriteString(`</text></binding></visual></toast>`)
	return payload.String()
}
