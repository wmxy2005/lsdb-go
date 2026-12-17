//go:build windows

package service

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

func TestWindowsScheduleToastCommandIsHiddenAndKeepsTextOutOfScript(t *testing.T) {
	payload := scheduleToastXML(ScheduleNotification{Title: "中文提醒", Body: "'$(Get-Process)' <xml> & text"})
	cmd := scheduleToastCommand(context.Background(), payload)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&0x08000000 == 0 || !strings.Contains(cmd.Path, `System32\WindowsPowerShell\v1.0\powershell.exe`) {
		t.Fatalf("notification would launch a visible or non-system helper: %#v", cmd)
	}
	data, err := io.ReadAll(cmd.Stdin)
	if err != nil || string(data) != payload {
		t.Fatalf("payload is not passed on stdin: %s %v", data, err)
	}
	encoded := cmd.Args[len(cmd.Args)-1]
	encodedData, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(encodedData)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(encodedData[i*2:])
	}
	if decoded := string(utf16.Decode(units)); decoded != scheduleToastScript || strings.Contains(decoded, "Get-Process") || !strings.Contains(decoded, scheduleToastAppID) {
		t.Fatal("helper script contains user-controlled text or wrong notification identity")
	}
}

func TestWindowsScheduleNotifierRegistersOnceAndPropagatesErrors(t *testing.T) {
	var registrations, sends atomic.Int32
	notifier := &windowsScheduleNotifier{
		register: func() error { registrations.Add(1); return nil },
		run: func(_ context.Context, payload string) error {
			sends.Add(1)
			if !strings.Contains(payload, "&lt;task&gt;") {
				t.Error("display text was not escaped")
			}
			return errors.New("fake send failure")
		},
	}
	for range 2 {
		if err := notifier.Notify(context.Background(), ScheduleNotification{Title: "<task>"}); err == nil {
			t.Fatal("send failure was hidden")
		}
	}
	if registrations.Load() != 1 || sends.Load() != 2 {
		t.Fatalf("registration and send counts: %d %d", registrations.Load(), sends.Load())
	}
	notifier = &windowsScheduleNotifier{
		register: func() error { return errors.New("fake registry failure") },
		run:      func(context.Context, string) error { t.Error("sent after registration failure"); return nil },
	}
	if err := notifier.Notify(context.Background(), ScheduleNotification{}); err == nil {
		t.Fatal("registration failure was hidden")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := notifier.Notify(ctx, ScheduleNotification{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled notification: %v", err)
	}
}

// Opt-in because this writes the current user's LSDB notification identity and
// sends two real Windows notifications. Ordinary tests never show popups.
func TestWindowsScheduleNotificationIntegration(t *testing.T) {
	if os.Getenv("LSDB_TEST_WINDOWS_NOTIFICATIONS") != "1" {
		t.Skip("set LSDB_TEST_WINDOWS_NOTIFICATIONS=1 to test native Windows notifications")
	}
	notifier := newScheduleNotifier()
	for _, title := range []string{"LSDB · 系统提醒测试开始", "LSDB · 系统提醒测试结束"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := notifier.Notify(ctx, ScheduleNotification{Title: title, Body: "验证 Windows 后端原生通知。中文、&、<文字> 和 '引号'。"})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
	}
}
