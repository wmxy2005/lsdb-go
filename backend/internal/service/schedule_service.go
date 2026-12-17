package service

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

var (
	ErrScheduleNotFound        = errors.New("schedule not found")
	ErrScheduleRunning         = errors.New("schedule is running")
	ErrInvalidScheduleKind     = errors.New("kind must be once, cron or startup")
	ErrMissingRunAt            = errors.New("runAt is required for once schedules")
	ErrInvalidRunAt            = errors.New("runAt must be a valid RFC3339 timestamp")
	ErrMissingCronExpr         = errors.New("cronExpr is required for cron schedules")
	ErrInvalidCronExpr         = errors.New("cronExpr is invalid")
	ErrInvalidScheduleInterval = errors.New("intervalHours must be an integer between 0 and 24")
)

const (
	ScheduleKindOnce    = "once"
	ScheduleKindCron    = "cron"
	ScheduleKindStartup = "startup"

	ScheduleStatusRunning = "running"
	ScheduleStatusOK      = "ok"
	ScheduleStatusError   = "error"
)

type ScheduleInput struct {
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Enabled       *bool      `json:"enabled"`
	NotifyEnabled *bool      `json:"notifyEnabled"`
	IntervalHours *int       `json:"intervalHours"`
	Kind          string     `json:"kind"`
	RunAt         string     `json:"runAt"`
	CronExpr      string     `json:"cronExpr"`
	Path          string     `json:"path"`
	Base          string     `json:"base"`
	Category      string     `json:"category"`
	Item          string     `json:"item"`
	ExtraArgs     []ExtraArg `json:"extraArgs"`
}

type ScheduleRunStartResult struct {
	ProcessID string `json:"processId"`
	Name      string `json:"name"`
}

type ScheduleExecutionResult struct {
	ProcessID  string `json:"processId"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`
	Output     string `json:"output"`
	Message    string `json:"message"`
}

type ScheduleService struct {
	repo                *repository.CmdScheduleRepository
	commands            *CommandService
	now                 func() time.Time
	notifier            ScheduleNotifier
	notificationTimeout time.Duration

	mu               sync.Mutex
	cron             *cron.Cron
	cronEntries      map[int64]cron.EntryID
	onceTimers       map[int64]*time.Timer
	started          bool
	startupTriggered bool
	startupIDs       []int64
	executionLocks   sync.Map // schedule ID -> *sync.Mutex
	running          sync.Map // schedule ID -> *commandTask
}

func NewScheduleService(repo *repository.CmdScheduleRepository, commands *CommandService, notifiers ...ScheduleNotifier) *ScheduleService {
	notifier := newScheduleNotifier()
	if len(notifiers) > 0 && notifiers[0] != nil {
		notifier = notifiers[0]
	}
	return &ScheduleService{
		repo:                repo,
		commands:            commands,
		now:                 time.Now,
		notifier:            notifier,
		notificationTimeout: 5 * time.Second,
		cronEntries:         make(map[int64]cron.EntryID),
		onceTimers:          make(map[int64]*time.Timer),
	}
}

func (s *ScheduleService) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	if err := s.repo.ClearActiveExecutions(); err != nil {
		return err
	}
	rows, err := s.repo.ListEnabled()
	if err != nil {
		return err
	}
	s.cron = cron.New()
	s.cron.Start()
	s.started = true
	s.startupTriggered = false
	s.startupIDs = nil
	for i := range rows {
		row := rows[i]
		if row.Kind == ScheduleKindStartup {
			s.startupIDs = append(s.startupIDs, row.ID)
		}
		if err := s.registerLocked(&row); err != nil {
			log.Printf("schedule register id=%d: %v", row.ID, err)
		}
	}
	return nil
}

// RunStartupTasks is called once HTTP is listening, independently of timer
// registration. Only tasks enabled during Start belong to this lifecycle;
// resyncing, enabling, or creating a task never adds to that startup snapshot.
func (s *ScheduleService) RunStartupTasks() error {
	s.mu.Lock()
	if !s.started || s.startupTriggered {
		s.mu.Unlock()
		return nil
	}
	ids := append([]int64(nil), s.startupIDs...)
	s.startupTriggered = true
	s.mu.Unlock()
	for _, id := range ids {
		if _, err := s.startExecutionForKind(id, true, ScheduleKindStartup); err != nil {
			log.Printf("startup schedule id=%d: %v", id, err)
		}
	}
	return nil
}

func (s *ScheduleService) Stop() {
	s.mu.Lock()
	s.clearAllLocked()
	scheduler := s.cron
	s.cron = nil
	s.started = false
	s.mu.Unlock()
	if scheduler != nil {
		<-scheduler.Stop().Done()
	}
}

func (s *ScheduleService) List() ([]model.CmdSchedule, error) {
	rows, err := s.repo.List()
	for i := range rows {
		s.decorateSchedule(&rows[i])
	}
	return rows, err
}

func (s *ScheduleService) decorateSchedule(row *model.CmdSchedule) {
	row.Running = false
	row.ProcessID = ""
	if value, ok := s.running.Load(row.ID); ok {
		task := value.(*commandTask)
		task.mu.Lock()
		row.Running = task.status == commandTaskRunning
		task.mu.Unlock()
		if row.Running {
			row.ProcessID = task.processID
		}
	}
	row.LastMessage = scheduleSummary(row.LastMessage)
}

func scheduleSummary(message string) string {
	text := []rune(strings.TrimSpace(message))
	if len(text) > 200 {
		return string(text[:200]) + "…"
	}
	return string(text)
}

func (s *ScheduleService) executionLock(id int64) *sync.Mutex {
	lock, _ := s.executionLocks.LoadOrStore(id, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (s *ScheduleService) Result(id int64) (*ScheduleExecutionResult, error) {
	return s.getResult(id, false)
}

func (s *ScheduleService) CompletedResult(id int64) (*ScheduleExecutionResult, error) {
	return s.getResult(id, true)
}

func (s *ScheduleService) getResult(id int64, completedOnly bool) (*ScheduleExecutionResult, error) {
	lock := s.executionLock(id)
	lock.Lock()
	defer lock.Unlock()
	row, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrScheduleNotFound
	}
	if !completedOnly && row.ActiveProcessID != "" {
		if value, ok := s.running.Load(id); ok {
			task := value.(*commandTask)
			task.mu.Lock()
			active := task.status == commandTaskRunning
			task.mu.Unlock()
			if active && task.processID == row.ActiveProcessID {
				return &ScheduleExecutionResult{
					ProcessID: task.processID, Name: task.name, Status: ScheduleStatusRunning,
					StartedAt: row.LastAttemptStartedAt, Output: commandTaskOutput(task, ""),
				}, nil
			}
		}
	}
	if row.LastStatus == "" {
		return nil, nil
	}
	result := &ScheduleExecutionResult{
		ProcessID: row.LastProcessID, Name: row.Name, Status: row.LastStatus,
		StartedAt: row.LastStartedAt, FinishedAt: row.LastRunAt,
		Output: row.LastOutput, Message: row.LastMessage,
	}
	return result, nil
}

func (s *ScheduleService) Create(input ScheduleInput) (*model.CmdSchedule, error) {
	row, err := s.buildRow(0, input, true)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC().Format(time.RFC3339)
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := s.repo.Create(row); err != nil {
		return nil, err
	}
	s.resync(row.ID)
	return row, nil
}

func (s *ScheduleService) Update(id int64, input ScheduleInput) (*model.CmdSchedule, error) {
	lock := s.executionLock(id)
	lock.Lock()
	defer lock.Unlock()
	existing, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrScheduleNotFound
	}
	if input.Enabled != nil && input.IntervalHours == nil && input.NotifyEnabled == nil &&
		input.Name == "" && input.Description == "" && input.Kind == "" &&
		input.RunAt == "" && input.CronExpr == "" && input.Path == "" &&
		input.Base == "" && input.Category == "" && input.Item == "" && len(input.ExtraArgs) == 0 {
		existing.Enabled = *input.Enabled
		existing.UpdatedAt = s.now().UTC().Format(time.RFC3339)
		if err := s.repo.UpdateExecution(id, "", map[string]any{
			"enabled": existing.Enabled, "updated_at": existing.UpdatedAt,
		}); err != nil {
			return nil, err
		}
		s.resync(id)
		s.decorateSchedule(existing)
		return existing, nil
	}
	if strings.TrimSpace(input.Name) == "" {
		input.Name = existing.Name
	}
	if strings.TrimSpace(input.Kind) == "" {
		input.Kind = existing.Kind
	}
	if input.Enabled == nil {
		enabled := existing.Enabled
		input.Enabled = &enabled
	}
	if input.IntervalHours == nil {
		interval := existing.IntervalHours
		input.IntervalHours = &interval
	}
	if input.NotifyEnabled == nil {
		notifyEnabled := existing.NotifyEnabled
		input.NotifyEnabled = &notifyEnabled
	}
	if input.Kind == ScheduleKindOnce && strings.TrimSpace(input.RunAt) == "" {
		input.RunAt = existing.RunAt
	}
	if input.Kind == ScheduleKindCron && strings.TrimSpace(input.CronExpr) == "" {
		input.CronExpr = existing.CronExpr
	}
	if _, running := s.running.Load(id); running && !sameScheduleConfiguration(scheduleConfiguration(input), existing) {
		return nil, ErrScheduleRunning
	}
	row, err := s.buildRow(id, input, false)
	if err != nil {
		return nil, err
	}
	row.CreatedAt = existing.CreatedAt
	row.OnceDone = existing.OnceDone
	row.LastRunAt = existing.LastRunAt
	row.LastStatus = existing.LastStatus
	row.LastMessage = existing.LastMessage
	row.LastProcessID = existing.LastProcessID
	row.LastStartedAt = existing.LastStartedAt
	row.LastOutput = existing.LastOutput
	row.ActiveProcessID = existing.ActiveProcessID
	row.LastAttemptStartedAt = existing.LastAttemptStartedAt
	// Reset once_done when runAt changes on a once schedule.
	if row.Kind == ScheduleKindOnce && row.RunAt != existing.RunAt {
		row.OnceDone = false
	}
	row.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.repo.Update(row); err != nil {
		return nil, err
	}
	s.resync(row.ID)
	s.decorateSchedule(row)
	return row, nil
}

func sameScheduleConfiguration(a, b *model.CmdSchedule) bool {
	return a.Name == b.Name && a.Description == b.Description && a.Kind == b.Kind &&
		a.IntervalHours == b.IntervalHours && a.NotifyEnabled == b.NotifyEnabled &&
		a.RunAt == b.RunAt && a.CronExpr == b.CronExpr && a.Path == b.Path &&
		a.Base == b.Base && a.Category == b.Category && a.Item == b.Item &&
		reflect.DeepEqual(a.ExtraArgs, b.ExtraArgs)
}

func (s *ScheduleService) Delete(id int64) error {
	lock := s.executionLock(id)
	lock.Lock()
	defer lock.Unlock()
	existing, err := s.repo.Get(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrScheduleNotFound
	}
	if _, running := s.running.Load(id); running {
		return ErrScheduleRunning
	}
	s.unregister(id)
	if err := s.repo.Delete(id); err != nil {
		return err
	}
	s.commands.forgetCommandTask(existing.LastProcessID)
	return nil
}

func (s *ScheduleService) RunNow(id int64) (*ScheduleRunStartResult, error) {
	return s.startExecution(id, false)
}

func (s *ScheduleService) startExecution(id int64, automatic bool) (*ScheduleRunStartResult, error) {
	return s.startExecutionForKind(id, automatic, "")
}

func (s *ScheduleService) startExecutionForKind(id int64, automatic bool, expectedKind string) (*ScheduleRunStartResult, error) {
	lock := s.executionLock(id)
	lock.Lock()
	defer lock.Unlock()
	row, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrScheduleNotFound
	}
	if expectedKind != "" && row.Kind != expectedKind {
		return nil, nil
	}
	if automatic && (!row.Enabled || (row.Kind == ScheduleKindOnce && row.OnceDone)) {
		return nil, nil
	}
	if value, ok := s.running.Load(id); ok {
		task := value.(*commandTask)
		task.mu.Lock()
		active := task.status == commandTaskRunning
		task.mu.Unlock()
		if active {
			if automatic && row.Kind == ScheduleKindOnce {
				if err := s.repo.UpdateExecution(id, row.LastProcessID, map[string]any{"once_done": true}); err != nil {
					return nil, err
				}
				s.unregister(id)
			}
			return &ScheduleRunStartResult{ProcessID: task.processID, Name: task.name}, nil
		}
		s.running.CompareAndDelete(id, task)
	}

	if automatic && scheduleIntervalPending(row, s.now()) {
		if row.Kind == ScheduleKindOnce {
			if err := s.repo.UpdateExecution(id, row.LastProcessID, map[string]any{
				"once_done": true, "updated_at": s.now().UTC().Format(time.RFC3339),
			}); err != nil {
				return nil, err
			}
			s.unregister(id)
		}
		log.Printf("schedule skipped id=%d reason=interval intervalHours=%d", id, row.IntervalHours)
		return nil, nil
	}

	task, err := s.commands.prepareCommandTask(row.Name, row.Path, SyncArgs{
		Base: row.Base, Category: row.Category, Item: row.Item,
		Extra: fromModelExtraArgs(row.ExtraArgs),
	})
	if err != nil {
		return nil, err
	}
	task.keepAll = true
	startedAt := s.now()
	now := startedAt.UTC().Format(time.RFC3339)
	values := map[string]any{
		"active_process_id": task.processID, "last_attempt_started_at": now, "updated_at": now,
	}
	if automatic && row.Kind == ScheduleKindOnce {
		values["once_done"] = true
	}
	if err := s.repo.UpdateExecution(id, "", values); err != nil {
		task.cancelFn()
		return nil, err
	}
	var completionErr error
	notifyFinished := func(error, string, error) {}
	task.onFinish = func(output string, runErr error, message string) {
		completionErr = s.recordExecution(id, task, now, output, runErr)
		if completionErr != nil {
			log.Printf("schedule update result id=%d: %v", id, completionErr)
		} else {
			s.commands.forgetCommandTask(row.LastProcessID)
		}
		notifyFinished(runErr, message, completionErr)
	}
	task.onSettled = func() {
		lock.Lock()
		if completionErr != nil {
			if err := s.repo.ClearActiveExecution(id, task.processID); err != nil {
				log.Printf("schedule clear execution id=%d: %v", id, err)
			}
		}
		s.running.CompareAndDelete(id, task)
		lock.Unlock()
	}
	s.running.Store(id, task)
	if automatic && row.Kind == ScheduleKindOnce {
		s.unregister(id)
	}
	notifyFinished = s.beginExecutionNotifications(row, task.processID, startedAt)
	s.commands.launchCommandTask(task)
	return &ScheduleRunStartResult{ProcessID: task.processID, Name: task.name}, nil
}

func scheduleIntervalPending(row *model.CmdSchedule, now time.Time) bool {
	if row.IntervalHours <= 0 {
		return false
	}
	for _, timestamp := range []string{row.LastAttemptStartedAt, row.LastStartedAt, row.LastRunAt} {
		if last, err := time.Parse(time.RFC3339, timestamp); err == nil {
			return now.Sub(last) < time.Duration(row.IntervalHours)*time.Hour
		}
	}
	return false
}

func commandTaskOutput(task *commandTask, finalOutput string) string {
	task.mu.Lock()
	var lines []string
	for _, event := range task.events {
		if event.Event == "log" {
			lines = append(lines, event.Data.Text)
		}
	}
	task.mu.Unlock()
	logs := strings.Join(lines, "\n")
	// The event store is the output already shown by the live console. A runner's
	// final buffer may format or order it differently; never append it as a replay.
	if logs != "" {
		return logs
	}
	return strings.TrimSpace(finalOutput)
}

func (s *ScheduleService) recordExecution(id int64, task *commandTask, startedAt, output string, runErr error) error {
	lock := s.executionLock(id)
	lock.Lock()
	defer lock.Unlock()
	status := ScheduleStatusOK
	message := commandTaskCompleteMessage
	if runErr != nil {
		status = ScheduleStatusError
		var outputErr *CommandOutputError
		if isCommandTaskCancelled(task.ctx, runErr) {
			message = commandTaskCancelledMessage
		} else if errors.As(runErr, &outputErr) && outputErr.Err != nil {
			message = outputErr.Err.Error()
		} else {
			message = runErr.Error()
		}
	}
	now := s.now().UTC().Format(time.RFC3339)
	return s.repo.FinishExecution(id, task.processID, map[string]any{
		"last_process_id": task.processID, "last_started_at": startedAt, "active_process_id": "",
		"last_status": status, "last_output": commandTaskOutput(task, output),
		"last_message": scheduleSummary(message), "last_run_at": now, "updated_at": now,
	})
}

func (s *ScheduleService) buildRow(id int64, input ScheduleInput, isCreate bool) (*model.CmdSchedule, error) {
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	} else if !isCreate {
		enabled = true
	}

	row := scheduleConfiguration(input)
	row.ID = id
	row.Enabled = enabled
	if row.IntervalHours < 0 || row.IntervalHours > 24 {
		return nil, ErrInvalidScheduleInterval
	}

	switch kind {
	case ScheduleKindStartup:
		row.RunAt = ""
		row.CronExpr = ""
	case ScheduleKindOnce:
		row.CronExpr = ""
		if row.RunAt == "" {
			return nil, ErrMissingRunAt
		}
		if _, err := time.Parse(time.RFC3339, row.RunAt); err != nil {
			return nil, ErrInvalidRunAt
		}
	case ScheduleKindCron:
		row.RunAt = ""
		if row.CronExpr == "" {
			return nil, ErrMissingCronExpr
		}
		if _, err := cron.ParseStandard(row.CronExpr); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidCronExpr, err)
		}
	default:
		return nil, ErrInvalidScheduleKind
	}

	if err := s.commands.ValidateInvocation(row.Name, row.Path, SyncArgs{
		Base:     row.Base,
		Category: row.Category,
		Item:     row.Item,
		Extra:    fromModelExtraArgs(row.ExtraArgs),
	}); err != nil {
		return nil, err
	}
	return row, nil
}

func scheduleConfiguration(input ScheduleInput) *model.CmdSchedule {
	row := &model.CmdSchedule{
		Name: strings.ToLower(strings.TrimSpace(input.Name)), Description: strings.TrimSpace(input.Description),
		Kind: strings.ToLower(strings.TrimSpace(input.Kind)), RunAt: strings.TrimSpace(input.RunAt),
		CronExpr: strings.TrimSpace(input.CronExpr), Path: strings.TrimSpace(input.Path),
		Base: strings.TrimSpace(input.Base), Category: strings.TrimSpace(input.Category),
		Item: strings.TrimSpace(input.Item), ExtraArgs: toModelExtraArgs(input.ExtraArgs),
	}
	if input.IntervalHours != nil {
		row.IntervalHours = *input.IntervalHours
	}
	if input.NotifyEnabled != nil {
		row.NotifyEnabled = *input.NotifyEnabled
	}
	if row.Kind == ScheduleKindOnce {
		row.CronExpr = ""
	}
	if row.Kind == ScheduleKindCron {
		row.RunAt = ""
	}
	if row.Kind == ScheduleKindStartup {
		row.RunAt = ""
		row.CronExpr = ""
	}
	return row
}

func (s *ScheduleService) resync(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return
	}
	s.unregisterLocked(id)
	row, err := s.repo.Get(id)
	if err != nil || row == nil || !row.Enabled {
		return
	}
	if err := s.registerLocked(row); err != nil {
		log.Printf("schedule register id=%d: %v", id, err)
	}
}

func (s *ScheduleService) unregister(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unregisterLocked(id)
}

func (s *ScheduleService) clearAllLocked() {
	for id := range s.cronEntries {
		s.unregisterLocked(id)
	}
	for id := range s.onceTimers {
		s.unregisterLocked(id)
	}
}

func (s *ScheduleService) unregisterLocked(id int64) {
	if entryID, ok := s.cronEntries[id]; ok && s.cron != nil {
		s.cron.Remove(entryID)
		delete(s.cronEntries, id)
	}
	if timer, ok := s.onceTimers[id]; ok {
		timer.Stop()
		delete(s.onceTimers, id)
	}
}

func (s *ScheduleService) registerLocked(row *model.CmdSchedule) error {
	if row == nil || !row.Enabled {
		return nil
	}
	id := row.ID
	switch row.Kind {
	case ScheduleKindStartup:
		return nil
	case ScheduleKindCron:
		entryID, err := s.cron.AddFunc(row.CronExpr, func() {
			s.execute(id, true)
		})
		if err != nil {
			return err
		}
		s.cronEntries[id] = entryID
		return nil
	case ScheduleKindOnce:
		if row.OnceDone {
			return nil
		}
		runAt, err := time.Parse(time.RFC3339, row.RunAt)
		if err != nil {
			return ErrInvalidRunAt
		}
		delay := runAt.Sub(s.now())
		if delay < 0 {
			delay = 0
		}
		s.onceTimers[id] = time.AfterFunc(delay, func() {
			s.execute(id, true)
		})
		return nil
	default:
		return ErrInvalidScheduleKind
	}
}

func (s *ScheduleService) execute(id int64, markOnceDone bool) {
	if _, err := s.startExecution(id, markOnceDone); err != nil {
		log.Printf("schedule start id=%d: %v", id, err)
	}
}

func toModelExtraArgs(args []ExtraArg) []model.CmdExtraArg {
	if len(args) == 0 {
		return []model.CmdExtraArg{}
	}
	out := make([]model.CmdExtraArg, 0, len(args))
	for _, a := range args {
		name := strings.TrimSpace(a.Name)
		value := strings.TrimSpace(a.Value)
		if name == "" && value == "" {
			continue
		}
		out = append(out, model.CmdExtraArg{Name: name, Value: value})
	}
	return out
}

func fromModelExtraArgs(args []model.CmdExtraArg) []ExtraArg {
	if len(args) == 0 {
		return nil
	}
	out := make([]ExtraArg, 0, len(args))
	for _, a := range args {
		out = append(out, ExtraArg{Name: a.Name, Value: a.Value})
	}
	return out
}
