package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCommandTaskOutputPreservesStreamOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		final string
		want  string
	}{
		{"same output", []string{"first", "last"}, "first\nlast", "first\nlast"},
		{"reordered final output", []string{"first", "middle", "last"}, "last\nfirst\nmiddle", "first\nmiddle\nlast"},
		{"different line endings", []string{"first", "last"}, "first\r\nlast", "first\nlast"},
		{"final output has extra prefix", []string{"first", "last"}, "prefix\nfirst\nlast", "first\nlast"},
		{"intentional repeated lines", []string{"first", "repeat", "repeat", "last"}, "first\nrepeat\nlast", "first\nrepeat\nrepeat\nlast"},
		{"no final output", []string{"first", "last"}, "", "first\nlast"},
		{"no streamed logs", nil, " first\r\nlast \n", "first\r\nlast"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &commandTask{}
			for _, line := range tc.lines {
				task.events = append(task.events, commandTaskEvent{Event: "log", Data: SyncStreamEvent{Text: line}})
			}
			task.events = append(task.events, commandTaskEvent{Event: "done", Data: SyncStreamEvent{Message: "summary"}})
			if got := commandTaskOutput(task, tc.final); got != tc.want {
				t.Fatalf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestScheduleExecutionResultOrderAndSummary(t *testing.T) {
	lines := []string{"12:00:00 first", "12:00:01 repeat", "12:00:01 repeat", "12:00:02 last"}
	for _, tc := range []struct {
		name    string
		runErr  error
		status  string
		message string
	}{
		{"success", nil, ScheduleStatusOK, "Command complete"},
		{"failure", errors.New("command failed"), ScheduleStatusError, "command failed"},
		{"wrapped output error", &CommandOutputError{Output: "captured output", Err: errors.New("exit status 1")}, ScheduleStatusError, "exit status 1"},
		{"cancellation", context.Canceled, ScheduleStatusError, commandTaskCancelledMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, row, _ := scheduleExecutionFixture(t, func(_ context.Context, _ string, _ []string, emit func(string)) (string, error) {
				for _, line := range lines {
					emit(line)
				}
				return "12:00:02 last\r\n12:00:00 first", tc.runErr
			})
			started, err := svc.RunNow(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			waitScheduleFinished(t, svc, row.ID)
			for _, completedOnly := range []bool{false, true} {
				result, err := svc.getResult(row.ID, completedOnly)
				if err != nil || result == nil {
					t.Fatalf("result: %#v %v", result, err)
				}
				if result.ProcessID != started.ProcessID || result.Output != strings.Join(lines, "\n") || result.Status != tc.status || result.Message != tc.message {
					t.Fatalf("result changed order or replayed output as summary: %#v", result)
				}
			}
		})
	}
}
