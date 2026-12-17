package service

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type SyncStreamEvent struct {
	ID      string `json:"id,omitempty"`
	Time    string `json:"time"`
	Text    string `json:"text,omitempty"`
	Message string `json:"message,omitempty"`
}

type SyncTaskStartResult struct {
	ProcessID string `json:"processId"`
}

type CommandTaskStartResult = SyncTaskStartResult

type commandTaskStatus string

const (
	commandTaskRunning commandTaskStatus = "running"
	commandTaskDone    commandTaskStatus = "done"
	commandTaskError   commandTaskStatus = "error"
)

const commandTaskCancelledMessage = "cancelled"
const commandTaskCompleteMessage = "Command complete"

type commandTaskEvent struct {
	Event string
	Data  SyncStreamEvent
}

type SyncTaskEvent = commandTaskEvent
type CommandTaskEvent = commandTaskEvent

type commandTask struct {
	processID string
	name      string
	inv       scriptInvocation
	nextEvent uint64
	ctx       context.Context
	cancelFn  context.CancelFunc
	keepAll   bool
	onFinish  func(string, error, string)
	onSettled func()

	mu          sync.Mutex
	status      commandTaskStatus
	events      []commandTaskEvent
	subscribers map[chan commandTaskEvent]struct{}
	updatedAt   time.Time
	finishedAt  time.Time
}

func (s *CommandService) StartCommandTask(name, path string, syncArgs SyncArgs) (*CommandTaskStartResult, error) {
	task, err := s.prepareCommandTask(name, path, syncArgs)
	if err != nil {
		return nil, err
	}
	s.launchCommandTask(task)
	return &CommandTaskStartResult{ProcessID: task.processID}, nil
}

func (s *CommandService) prepareCommandTask(name, path string, syncArgs SyncArgs) (*commandTask, error) {
	inv, err := s.prepareInvocation(name, path, syncArgs)
	if err != nil {
		return nil, err
	}

	s.cleanupExpiredTasks()
	processID := s.newProcessID()
	ctx, cancel := context.WithCancel(context.Background())
	task := &commandTask{
		processID:   processID,
		name:        strings.ToLower(strings.TrimSpace(name)),
		inv:         inv,
		ctx:         ctx,
		cancelFn:    cancel,
		status:      commandTaskRunning,
		subscribers: make(map[chan commandTaskEvent]struct{}),
		updatedAt:   s.now(),
	}

	return task, nil
}

func (s *CommandService) launchCommandTask(task *commandTask) {
	s.tasksMu.Lock()
	s.tasks[task.processID] = task
	s.tasksMu.Unlock()
	go s.runCommandTask(task)
}

func (s *CommandService) forgetCommandTask(processID string) {
	s.tasksMu.Lock()
	delete(s.tasks, processID)
	s.tasksMu.Unlock()
}

// StartSyncTask keeps the previous sync-only entry point as a thin wrapper.
func (s *CommandService) StartSyncTask(args SyncArgs) (*SyncTaskStartResult, error) {
	return s.StartCommandTask("sync", "", args)
}

func (s *CommandService) CancelCommandTask(processID string) error {
	processID = strings.TrimSpace(processID)
	if processID == "" {
		return ErrMissingProcessID
	}

	s.cleanupExpiredTasks()

	s.tasksMu.Lock()
	task := s.tasks[processID]
	s.tasksMu.Unlock()
	if task == nil {
		return ErrCommandTaskNotFound
	}

	task.mu.Lock()
	defer task.mu.Unlock()
	if task.status != commandTaskRunning {
		return nil
	}
	if task.cancelFn != nil {
		task.cancelFn()
	}
	return nil
}

func (s *CommandService) SubscribeCommandTask(processID string) ([]commandTaskEvent, <-chan commandTaskEvent, func(), error) {
	processID = strings.TrimSpace(processID)
	if processID == "" {
		return nil, nil, nil, ErrMissingProcessID
	}

	s.cleanupExpiredTasks()

	s.tasksMu.Lock()
	task := s.tasks[processID]
	s.tasksMu.Unlock()
	if task == nil {
		return nil, nil, nil, ErrCommandTaskNotFound
	}

	return subscribeCommandTask(task)
}

func subscribeCommandTask(task *commandTask) ([]commandTaskEvent, <-chan commandTaskEvent, func(), error) {
	task.mu.Lock()
	defer task.mu.Unlock()

	replay := append([]commandTaskEvent(nil), task.events...)
	if task.status != commandTaskRunning {
		return replay, nil, func() {}, nil
	}

	ch := make(chan commandTaskEvent, 64)
	task.subscribers[ch] = struct{}{}
	cancel := func() {
		task.mu.Lock()
		if _, ok := task.subscribers[ch]; ok {
			delete(task.subscribers, ch)
			close(ch)
		}
		task.mu.Unlock()
	}

	return replay, ch, cancel, nil
}

// Notifications wake the reader; the task's event store is the source of truth.
// Capturing the task keeps an existing stream usable when a later run evicts it.
func (s *CommandService) SubscribeCommandTaskStream(processID string) (func(string) []CommandTaskEvent, <-chan CommandTaskEvent, func(), error) {
	processID = strings.TrimSpace(processID)
	if processID == "" {
		return nil, nil, nil, ErrMissingProcessID
	}
	s.cleanupExpiredTasks()
	s.tasksMu.Lock()
	task := s.tasks[processID]
	s.tasksMu.Unlock()
	if task == nil {
		return nil, nil, nil, ErrCommandTaskNotFound
	}
	_, ch, cancel, err := subscribeCommandTask(task)
	read := func(afterID string) []CommandTaskEvent {
		task.mu.Lock()
		defer task.mu.Unlock()
		var sequence uint64
		prefix := task.processID + "-"
		if strings.HasPrefix(afterID, prefix) {
			sequence, _ = strconv.ParseUint(strings.TrimPrefix(afterID, prefix), 10, 64)
		}
		first := 0
		for first < len(task.events) {
			id, _ := strconv.ParseUint(strings.TrimPrefix(task.events[first].ID(), prefix), 10, 64)
			if id > sequence {
				break
			}
			first++
		}
		return append([]CommandTaskEvent(nil), task.events[first:]...)
	}
	return read, ch, cancel, err
}

// SubscribeSyncTask is an alias for SubscribeCommandTask.
func (s *CommandService) SubscribeSyncTask(processID string) ([]commandTaskEvent, <-chan commandTaskEvent, func(), error) {
	return s.SubscribeCommandTask(processID)
}

func (s *CommandService) runCommandTask(task *commandTask) {
	if task.onSettled != nil {
		defer task.onSettled()
	}
	defer func() {
		task.mu.Lock()
		if task.cancelFn != nil {
			task.cancelFn()
			task.cancelFn = nil
		}
		task.mu.Unlock()
	}()

	log.Printf("cmd task start processId=%s name=%s", task.processID, task.name)

	finalOutput, err := s.streamRunner.Run(task.ctx, task.inv.Exe, task.inv.Args, func(line string) {
		text := strings.TrimSpace(line)
		if text == "" {
			return
		}
		log.Printf("cmd task[%s] %s", task.processID, text)
		s.publishCommandTaskEvent(task, "log", SyncStreamEvent{
			Time: s.now().Format("15:04:05"),
			Text: text,
		})
	})

	if err != nil {
		message := strings.TrimSpace(finalOutput)
		if isCommandTaskCancelled(task.ctx, err) {
			message = commandTaskCancelledMessage
		} else if message == "" {
			message = err.Error()
		}
		statusLabel := "error"
		if message == commandTaskCancelledMessage {
			statusLabel = "cancelled"
		}
		log.Printf("cmd task %s processId=%s name=%s message=%s", statusLabel, task.processID, task.name, message)
		if task.onFinish != nil {
			task.onFinish(finalOutput, err, message)
		}
		s.finishCommandTask(task, commandTaskError, "error", SyncStreamEvent{
			Time:    s.now().Format("15:04:05"),
			Message: message,
		})
		return
	}

	doneMessage := commandTaskCompleteMessage
	if text := strings.TrimSpace(finalOutput); text != "" {
		doneMessage = text
	}
	log.Printf("cmd task done processId=%s name=%s message=%s", task.processID, task.name, doneMessage)
	if task.onFinish != nil {
		task.onFinish(finalOutput, nil, doneMessage)
	}
	s.finishCommandTask(task, commandTaskDone, "done", SyncStreamEvent{
		Time:    s.now().Format("15:04:05"),
		Message: doneMessage,
	})
}

func isCommandTaskCancelled(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	var outErr *CommandOutputError
	if errors.As(err, &outErr) && outErr.Err != nil {
		return errors.Is(outErr.Err, context.Canceled)
	}
	return false
}

func (s *CommandService) publishCommandTaskEvent(task *commandTask, eventType string, data SyncStreamEvent) {
	task.mu.Lock()
	defer task.mu.Unlock()
	event := commandTaskEvent{
		Event: eventType,
		Data:  data,
	}.withID(task.nextEventID())

	task.events = append(task.events, event)
	if !task.keepAll && len(task.events) > s.taskBufferLimit {
		task.events = append([]commandTaskEvent(nil), task.events[len(task.events)-s.taskBufferLimit:]...)
	}
	task.updatedAt = s.now()
	for ch := range task.subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

func (s *CommandService) finishCommandTask(task *commandTask, status commandTaskStatus, eventType string, data SyncStreamEvent) {
	task.mu.Lock()
	defer task.mu.Unlock()
	event := commandTaskEvent{
		Event: eventType,
		Data:  data,
	}.withID(task.nextEventID())

	task.status = status
	task.finishedAt = s.now()
	task.updatedAt = task.finishedAt
	task.events = append(task.events, event)
	if !task.keepAll && len(task.events) > s.taskBufferLimit {
		task.events = append([]commandTaskEvent(nil), task.events[len(task.events)-s.taskBufferLimit:]...)
	}
	for ch := range task.subscribers {
		select {
		case ch <- event:
		default:
		}
		close(ch)
	}
	task.subscribers = make(map[chan commandTaskEvent]struct{})
}

func (s *CommandService) cleanupExpiredTasks() {
	now := s.now()
	s.tasksMu.Lock()
	for id, task := range s.tasks {
		task.mu.Lock()
		expired := task.status != commandTaskRunning && !task.updatedAt.IsZero() && now.Sub(task.updatedAt) > s.taskTTL
		task.mu.Unlock()
		if expired {
			delete(s.tasks, id)
		}
	}
	s.tasksMu.Unlock()
}

func (s *CommandService) newProcessID() string {
	id := atomic.AddUint64(&s.nextTaskID, 1)
	return fmt.Sprintf("cmd-%d-%d", s.now().UnixNano(), id)
}

func (e commandTaskEvent) ID() string {
	switch {
	case e.Data.ID != "":
		return e.Data.ID
	case e.Data.Time != "":
		return e.Data.Time
	default:
		return ""
	}
}

func (e commandTaskEvent) withID(id string) commandTaskEvent {
	e.Data.ID = id
	return e
}

func (t *commandTask) nextEventID() string {
	t.nextEvent++
	return fmt.Sprintf("%s-%d", t.processID, t.nextEvent)
}

func runCommandStreaming(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = utf8CommandEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}

	var outMu sync.Mutex
	var allOutput bytes.Buffer
	appendLine := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		outMu.Lock()
		if allOutput.Len() > 0 {
			allOutput.WriteByte('\n')
		}
		allOutput.WriteString(line)
		emit(line)
		outMu.Unlock()
	}

	var wg sync.WaitGroup
	readPipe := func(r io.Reader) {
		defer wg.Done()
		scanner := bufio.NewScanner(r)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 1024*1024)
		for scanner.Scan() {
			appendLine(scanner.Text())
		}
		if err := scanner.Err(); err != nil {
			appendLine(err.Error())
		}
	}

	wg.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)

	wg.Wait()
	waitErr := cmd.Wait()

	outMu.Lock()
	output := strings.TrimSpace(allOutput.String())
	outMu.Unlock()

	if waitErr != nil {
		if ctx.Err() != nil {
			if output != "" {
				return output, &CommandOutputError{Output: output, Err: context.Canceled}
			}
			return "", context.Canceled
		}
		if output != "" {
			return output, &CommandOutputError{Output: output, Err: waitErr}
		}
		return "", waitErr
	}
	return output, nil
}
