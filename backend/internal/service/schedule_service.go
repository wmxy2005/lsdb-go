package service

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

var (
	ErrScheduleNotFound    = errors.New("schedule not found")
	ErrInvalidScheduleKind = errors.New("kind must be once or cron")
	ErrMissingRunAt        = errors.New("runAt is required for once schedules")
	ErrInvalidRunAt        = errors.New("runAt must be a valid RFC3339 timestamp")
	ErrMissingCronExpr     = errors.New("cronExpr is required for cron schedules")
	ErrInvalidCronExpr     = errors.New("cronExpr is invalid")
)

const (
	ScheduleKindOnce = "once"
	ScheduleKindCron = "cron"

	ScheduleStatusOK    = "ok"
	ScheduleStatusError = "error"
)

type ScheduleInput struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Enabled     *bool      `json:"enabled"`
	Kind        string     `json:"kind"`
	RunAt       string     `json:"runAt"`
	CronExpr    string     `json:"cronExpr"`
	Path        string     `json:"path"`
	Base        string     `json:"base"`
	Category    string     `json:"category"`
	Item        string     `json:"item"`
	ExtraArgs   []ExtraArg `json:"extraArgs"`
}

type ScheduleRunStartResult struct {
	ProcessID string `json:"processId"`
	Name      string `json:"name"`
}

type ScheduleService struct {
	repo     *repository.CmdScheduleRepository
	commands *CommandService
	now      func() time.Time

	mu          sync.Mutex
	cron        *cron.Cron
	cronEntries map[int64]cron.EntryID
	onceTimers  map[int64]*time.Timer
	started     bool
}

func NewScheduleService(repo *repository.CmdScheduleRepository, commands *CommandService) *ScheduleService {
	return &ScheduleService{
		repo:        repo,
		commands:    commands,
		now:         time.Now,
		cronEntries: make(map[int64]cron.EntryID),
		onceTimers:  make(map[int64]*time.Timer),
	}
}

func (s *ScheduleService) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	s.cron = cron.New()
	s.cron.Start()
	s.started = true

	rows, err := s.repo.ListEnabled()
	if err != nil {
		return err
	}
	for i := range rows {
		row := rows[i]
		if err := s.registerLocked(&row); err != nil {
			log.Printf("schedule register id=%d: %v", row.ID, err)
		}
	}
	return nil
}

func (s *ScheduleService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearAllLocked()
	if s.cron != nil {
		ctx := s.cron.Stop()
		<-ctx.Done()
		s.cron = nil
	}
	s.started = false
}

func (s *ScheduleService) List() ([]model.CmdSchedule, error) {
	return s.repo.List()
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
	existing, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrScheduleNotFound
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
	if input.Kind == ScheduleKindOnce && strings.TrimSpace(input.RunAt) == "" {
		input.RunAt = existing.RunAt
	}
	if input.Kind == ScheduleKindCron && strings.TrimSpace(input.CronExpr) == "" {
		input.CronExpr = existing.CronExpr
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
	// Reset once_done when runAt changes on a once schedule.
	if row.Kind == ScheduleKindOnce && row.RunAt != existing.RunAt {
		row.OnceDone = false
	}
	row.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.repo.Update(row); err != nil {
		return nil, err
	}
	s.resync(row.ID)
	return row, nil
}

func (s *ScheduleService) Delete(id int64) error {
	existing, err := s.repo.Get(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrScheduleNotFound
	}
	s.unregister(id)
	return s.repo.Delete(id)
}

func (s *ScheduleService) RunNow(id int64) (*ScheduleRunStartResult, error) {
	row, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrScheduleNotFound
	}
	result, err := s.commands.StartCommandTask(row.Name, row.Path, SyncArgs{
		Base:     row.Base,
		Category: row.Category,
		Item:     row.Item,
		Extra:    fromModelExtraArgs(row.ExtraArgs),
	})
	if err != nil {
		return nil, err
	}
	go s.watchTaskAndRecord(id, result.ProcessID)
	return &ScheduleRunStartResult{
		ProcessID: result.ProcessID,
		Name:      row.Name,
	}, nil
}

func (s *ScheduleService) watchTaskAndRecord(id int64, processID string) {
	replay, ch, cancel, err := s.commands.SubscribeCommandTask(processID)
	if err != nil {
		log.Printf("schedule watch task id=%d: %v", id, err)
		return
	}
	defer cancel()

	var final *commandTaskEvent
	for i := range replay {
		if replay[i].Event == "done" || replay[i].Event == "error" {
			final = &replay[i]
		}
	}
	if final == nil && ch != nil {
		for event := range ch {
			if event.Event == "done" || event.Event == "error" {
				e := event
				final = &e
				break
			}
		}
	}
	if final == nil {
		return
	}

	row, err := s.repo.Get(id)
	if err != nil || row == nil {
		return
	}
	now := s.now().UTC().Format(time.RFC3339)
	row.LastRunAt = now
	row.UpdatedAt = now
	msg := strings.TrimSpace(final.Data.Message)
	if msg == "" {
		msg = strings.TrimSpace(final.Data.Text)
	}
	if final.Event == "error" {
		row.LastStatus = ScheduleStatusError
	} else {
		row.LastStatus = ScheduleStatusOK
	}
	row.LastMessage = msg
	if err := s.repo.Update(row); err != nil {
		log.Printf("schedule update result id=%d: %v", id, err)
	}
}

func (s *ScheduleService) buildRow(id int64, input ScheduleInput, isCreate bool) (*model.CmdSchedule, error) {
	name := strings.ToLower(strings.TrimSpace(input.Name))
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	} else if !isCreate {
		enabled = true
	}

	row := &model.CmdSchedule{
		ID:          id,
		Name:        name,
		Description: strings.TrimSpace(input.Description),
		Enabled:     enabled,
		Kind:        kind,
		RunAt:       strings.TrimSpace(input.RunAt),
		CronExpr:    strings.TrimSpace(input.CronExpr),
		Path:        strings.TrimSpace(input.Path),
		Base:        strings.TrimSpace(input.Base),
		Category:    strings.TrimSpace(input.Category),
		Item:        strings.TrimSpace(input.Item),
		ExtraArgs:   toModelExtraArgs(input.ExtraArgs),
	}

	switch kind {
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
	row, err := s.repo.Get(id)
	if err != nil || row == nil {
		return
	}
	if markOnceDone && row.Kind == ScheduleKindOnce && row.OnceDone {
		return
	}
	if !row.Enabled && markOnceDone {
		return
	}

	output, runErr := s.commands.RunWithArgs(row.Name, row.Path, SyncArgs{
		Base:     row.Base,
		Category: row.Category,
		Item:     row.Item,
		Extra:    fromModelExtraArgs(row.ExtraArgs),
	})

	now := s.now().UTC().Format(time.RFC3339)
	row.LastRunAt = now
	row.UpdatedAt = now
	if runErr != nil {
		row.LastStatus = ScheduleStatusError
		msg := strings.TrimSpace(output)
		if msg == "" {
			msg = runErr.Error()
		}
		row.LastMessage = msg
	} else {
		row.LastStatus = ScheduleStatusOK
		row.LastMessage = strings.TrimSpace(output)
	}
	if markOnceDone && row.Kind == ScheduleKindOnce {
		row.OnceDone = true
		s.unregister(id)
	}
	if err := s.repo.Update(row); err != nil {
		log.Printf("schedule update result id=%d: %v", id, err)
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
