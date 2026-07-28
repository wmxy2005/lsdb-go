package service

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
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

	mu          sync.Mutex
	status      commandTaskStatus
	events      []commandTaskEvent
	subscribers map[chan commandTaskEvent]struct{}
	updatedAt   time.Time
	finishedAt  time.Time
}

func (s *CommandService) StartCommandTask(name, path string, syncArgs SyncArgs) (*CommandTaskStartResult, error) {
	inv, err := s.prepareInvocation(name, path, syncArgs)
	if err != nil {
		return nil, err
	}

	s.cleanupExpiredTasks()
	processID := s.newProcessID()
	task := &commandTask{
		processID:   processID,
		name:        strings.ToLower(strings.TrimSpace(name)),
		inv:         inv,
		status:      commandTaskRunning,
		subscribers: make(map[chan commandTaskEvent]struct{}),
		updatedAt:   s.now(),
	}

	s.tasksMu.Lock()
	s.tasks[processID] = task
	s.tasksMu.Unlock()

	go s.runCommandTask(task)

	return &CommandTaskStartResult{ProcessID: processID}, nil
}

// StartSyncTask keeps the previous sync-only entry point as a thin wrapper.
func (s *CommandService) StartSyncTask(args SyncArgs) (*SyncTaskStartResult, error) {
	return s.StartCommandTask("sync", "", args)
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

// SubscribeSyncTask is an alias for SubscribeCommandTask.
func (s *CommandService) SubscribeSyncTask(processID string) ([]commandTaskEvent, <-chan commandTaskEvent, func(), error) {
	return s.SubscribeCommandTask(processID)
}

func (s *CommandService) runCommandTask(task *commandTask) {
	finalOutput, err := s.streamRunner.Run(task.inv.Exe, task.inv.Args, func(line string) {
		text := strings.TrimSpace(line)
		if text == "" {
			return
		}
		s.publishCommandTaskEvent(task, "log", SyncStreamEvent{
			Time: s.now().Format("15:04:05"),
			Text: text,
		})
	})

	if err != nil {
		message := strings.TrimSpace(finalOutput)
		if message == "" {
			message = err.Error()
		}
		s.finishCommandTask(task, commandTaskError, "error", SyncStreamEvent{
			Time:    s.now().Format("15:04:05"),
			Message: message,
		})
		return
	}

	doneMessage := "Command complete"
	if text := strings.TrimSpace(finalOutput); text != "" {
		doneMessage = text
	}
	s.finishCommandTask(task, commandTaskDone, "done", SyncStreamEvent{
		Time:    s.now().Format("15:04:05"),
		Message: doneMessage,
	})
}

func (s *CommandService) publishCommandTaskEvent(task *commandTask, eventType string, data SyncStreamEvent) {
	event := commandTaskEvent{
		Event: eventType,
		Data:  data,
	}.withID(task.nextEventID())

	task.mu.Lock()
	task.events = append(task.events, event)
	if len(task.events) > s.taskBufferLimit {
		task.events = append([]commandTaskEvent(nil), task.events[len(task.events)-s.taskBufferLimit:]...)
	}
	task.updatedAt = s.now()
	subscribers := taskSubscriberList(task.subscribers)
	task.mu.Unlock()

	for _, ch := range subscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

func (s *CommandService) finishCommandTask(task *commandTask, status commandTaskStatus, eventType string, data SyncStreamEvent) {
	event := commandTaskEvent{
		Event: eventType,
		Data:  data,
	}.withID(task.nextEventID())

	task.mu.Lock()
	task.status = status
	task.finishedAt = s.now()
	task.updatedAt = task.finishedAt
	task.events = append(task.events, event)
	if len(task.events) > s.taskBufferLimit {
		task.events = append([]commandTaskEvent(nil), task.events[len(task.events)-s.taskBufferLimit:]...)
	}
	subscribers := taskSubscriberList(task.subscribers)
	task.subscribers = make(map[chan commandTaskEvent]struct{})
	task.mu.Unlock()

	for _, ch := range subscribers {
		select {
		case ch <- event:
		default:
		}
		close(ch)
	}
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

func taskSubscriberList(subscribers map[chan commandTaskEvent]struct{}) []chan commandTaskEvent {
	result := make([]chan commandTaskEvent, 0, len(subscribers))
	for ch := range subscribers {
		result = append(result, ch)
	}
	return result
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

func runCommandStreaming(exe string, args []string, emit func(string)) (string, error) {
	cmd := exec.Command(exe, args...)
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
		outMu.Unlock()
		emit(line)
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

	waitErr := cmd.Wait()
	wg.Wait()

	outMu.Lock()
	output := strings.TrimSpace(allOutput.String())
	outMu.Unlock()

	if waitErr != nil {
		if output != "" {
			return output, &CommandOutputError{Output: output, Err: waitErr}
		}
		return "", waitErr
	}
	return output, nil
}
