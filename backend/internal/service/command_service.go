package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnsupportedCommand  = errors.New("unsupported command")
	ErrUnsupportedPlatform = errors.New("unsupported platform")
	ErrMissingPath         = errors.New("path is required")
	ErrInvalidPath         = errors.New("path must be an existing directory")
	ErrUnsafePath          = errors.New("path must be relative to file root")
	ErrMissingBase         = errors.New("base is required")
	ErrMissingItem         = errors.New("item is required")
	ErrUnsafeValue         = errors.New("command arguments contain unsafe path characters")
	ErrMissingProcessID    = errors.New("processId is required")
	ErrSyncTaskNotFound    = errors.New("sync task not found")
	ErrCommandTaskNotFound = ErrSyncTaskNotFound
)

var commandNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type CommandRunner interface {
	Start(name string, args ...string) error
	Run(name string, args ...string) (string, error)
}

type CommandStreamRunner interface {
	Run(exe string, args []string, emit func(string)) (string, error)
}

type ExecCommandRunner struct{}
type ExecCommandStreamRunner struct{}

func (ExecCommandRunner) Start(name string, args ...string) error {
	return exec.Command(name, args...).Start()
}

func (ExecCommandRunner) Run(name string, args ...string) (string, error) {
	output, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func (ExecCommandStreamRunner) Run(exe string, args []string, emit func(string)) (string, error) {
	return runCommandStreaming(exe, args, emit)
}

type scriptInvocation struct {
	Exe  string
	Args []string
}

type CommandService struct {
	fileRoot        string
	scriptDir       string
	osName          string
	runner          CommandRunner
	streamRunner    CommandStreamRunner
	taskTTL         time.Duration
	taskBufferLimit int
	now             func() time.Time
	tasksMu         sync.Mutex
	tasks           map[string]*commandTask
	nextTaskID      uint64
}

type SyncArgs struct {
	Base     string
	Category string
	Item     string
}

type CommandOutputError struct {
	Output string
	Err    error
}

func (e *CommandOutputError) Error() string {
	if text := strings.TrimSpace(e.Output); text != "" {
		return text
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return ""
}

func (e *CommandOutputError) Unwrap() error {
	return e.Err
}

func NewCommandService(fileRoot, scriptDir string) *CommandService {
	return NewCommandServiceWithDependencies(
		fileRoot,
		scriptDir,
		runtime.GOOS,
		ExecCommandRunner{},
		ExecCommandStreamRunner{},
		time.Now,
		5*time.Minute,
		500,
	)
}

func NewCommandServiceWithRunner(fileRoot, scriptDir, osName string, runner CommandRunner) *CommandService {
	return NewCommandServiceWithDependencies(
		fileRoot,
		scriptDir,
		osName,
		runner,
		ExecCommandStreamRunner{},
		time.Now,
		5*time.Minute,
		500,
	)
}

func NewCommandServiceWithDependencies(
	fileRoot, scriptDir, osName string,
	runner CommandRunner,
	streamRunner CommandStreamRunner,
	now func() time.Time,
	taskTTL time.Duration,
	taskBufferLimit int,
) *CommandService {
	if streamRunner == nil {
		streamRunner = ExecCommandStreamRunner{}
	}
	if now == nil {
		now = time.Now
	}
	if taskTTL <= 0 {
		taskTTL = 5 * time.Minute
	}
	if taskBufferLimit <= 0 {
		taskBufferLimit = 500
	}
	if strings.TrimSpace(scriptDir) == "" {
		scriptDir = "./scripts"
	}
	return &CommandService{
		fileRoot:        fileRoot,
		scriptDir:       scriptDir,
		osName:          osName,
		runner:          runner,
		streamRunner:    streamRunner,
		taskTTL:         taskTTL,
		taskBufferLimit: taskBufferLimit,
		now:             now,
		tasks:           make(map[string]*commandTask),
	}
}

func (s *CommandService) Run(typ, path string) error {
	_, err := s.RunWithArgs(typ, path, SyncArgs{})
	return err
}

func (s *CommandService) RunWithArgs(typ, path string, syncArgs SyncArgs) (string, error) {
	inv, err := s.prepareInvocation(typ, path, syncArgs)
	if err != nil {
		return "", err
	}
	output, err := s.runner.Run(inv.Exe, inv.Args...)
	if err != nil {
		return output, &CommandOutputError{Output: output, Err: err}
	}
	return output, nil
}

func (s *CommandService) prepareInvocation(typ, path string, syncArgs SyncArgs) (scriptInvocation, error) {
	name := strings.ToLower(strings.TrimSpace(typ))
	if name == "" || !commandNamePattern.MatchString(name) {
		return scriptInvocation{}, ErrUnsupportedCommand
	}

	scriptArgs, err := s.prepareScriptArgs(name, path, syncArgs)
	if err != nil {
		return scriptInvocation{}, err
	}
	scriptPath, err := s.resolveScript(name)
	if err != nil {
		return scriptInvocation{}, err
	}
	return s.buildInvoke(scriptPath, scriptArgs)
}

func (s *CommandService) prepareScriptArgs(name, path string, syncArgs SyncArgs) ([]string, error) {
	switch name {
	case "shutdown", "restart":
		return nil, nil
	case "opendir":
		abs, err := s.resolveOpenDirPath(path)
		if err != nil {
			return nil, err
		}
		return s.formatFlag("Path", "path", abs), nil
	case "sync":
		normalized, err := sanitizeSyncArgs(syncArgs)
		if err != nil {
			return nil, err
		}
		args := s.formatFlag("Base", "base", normalized.Base)
		if normalized.Category != "" {
			args = append(args, s.formatFlag("Category", "category", normalized.Category)...)
		}
		args = append(args, s.formatFlag("Item", "item", normalized.Item)...)
		return args, nil
	default:
		return nil, nil
	}
}

func (s *CommandService) formatFlag(windowsName, unixName, value string) []string {
	if s.osName == "windows" {
		return []string{"-" + windowsName, value}
	}
	return []string{"--" + unixName, value}
}

func (s *CommandService) resolveScript(name string) (string, error) {
	ext, err := scriptExtension(s.osName)
	if err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(s.scriptDir)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(rootAbs, s.osName, name+ext)
	abs, err = filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", ErrUnsupportedCommand
	}
	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		return "", ErrUnsupportedCommand
	}
	return abs, nil
}

func (s *CommandService) buildInvoke(scriptPath string, scriptArgs []string) (scriptInvocation, error) {
	switch s.osName {
	case "windows":
		args := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath}
		args = append(args, scriptArgs...)
		return scriptInvocation{Exe: "powershell", Args: args}, nil
	case "linux", "darwin":
		args := append([]string{scriptPath}, scriptArgs...)
		return scriptInvocation{Exe: "/bin/sh", Args: args}, nil
	default:
		return scriptInvocation{}, ErrUnsupportedPlatform
	}
}

func scriptExtension(osName string) (string, error) {
	switch osName {
	case "windows":
		return ".ps1", nil
	case "linux", "darwin":
		return ".sh", nil
	default:
		return "", ErrUnsupportedPlatform
	}
}

func (s *CommandService) resolveOpenDirPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", ErrMissingPath
	}
	path = strings.ReplaceAll(path, "\\", "/")
	if strings.Contains(path, "..") || strings.HasPrefix(path, "/") || filepath.IsAbs(path) {
		return "", ErrUnsafePath
	}
	rootAbs, err := filepath.Abs(s.fileRoot)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(rootAbs, filepath.FromSlash(path)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", ErrUnsafePath
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", ErrInvalidPath
	}
	return abs, nil
}

func sanitizeSyncArgs(args SyncArgs) (SyncArgs, error) {
	base, err := sanitizeSyncValue(args.Base, ErrMissingBase)
	if err != nil {
		return SyncArgs{}, err
	}
	category, err := sanitizeOptionalSyncValue(args.Category)
	if err != nil {
		return SyncArgs{}, err
	}
	item, err := sanitizeSyncValue(args.Item, ErrMissingItem)
	if err != nil {
		return SyncArgs{}, err
	}
	return SyncArgs{
		Base:     base,
		Category: category,
		Item:     item,
	}, nil
}

func sanitizeSyncValue(value string, missingErr error) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", missingErr
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return "", ErrUnsafeValue
	}
	return value, nil
}

func sanitizeOptionalSyncValue(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return "", ErrUnsafeValue
	}
	return value, nil
}
