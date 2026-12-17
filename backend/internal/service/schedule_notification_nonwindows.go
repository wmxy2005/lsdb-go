//go:build !windows

package service

import (
	"context"
	"log"
	"sync"
)

var unsupportedScheduleNotification sync.Once

type unsupportedScheduleNotifier struct{}

func newScheduleNotifier() ScheduleNotifier { return unsupportedScheduleNotifier{} }

func (unsupportedScheduleNotifier) Notify(ctx context.Context, _ ScheduleNotification) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	unsupportedScheduleNotification.Do(func() {
		log.Print("schedule notifications are supported only on Windows; task execution is unaffected")
	})
	return nil
}
