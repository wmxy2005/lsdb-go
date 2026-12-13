package service

import (
	"context"
	"errors"
	"log"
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
	ErrInvalidExtraArg     = errors.New("extra argument name is invalid")
	ErrMissingProcessID    = errors.New("processId is required")
	ErrSyncTaskNotFound    = errors.New("sync task not found")
	ErrCommandTaskNotFound = ErrSyncTaskNotFound
)

var commandNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
var extraArgNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

type CommandRunner interface {
	Start(name string, args ...string) error
	Run(name string, args ...string) (string, error)
}

type CommandStreamRunner interface {
	Run(ctx context.Context, exe string, args []string, emit func(string)) (string, error)
}

type ExecCommandRunner struct{}
type ExecCommandStreamRunner struct{}

func (ExecCommandRunner) Start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = utf8CommandEnv()
	return cmd.Start()
}

func (ExecCommandRunner) Run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = utf8CommandEnv()
	output, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func utf8CommandEnv() []string {
	env := os.Environ()
	return append(env,
		"PYTHONIOENCODING=utf-8",
		"PYTHONUTF8=1",
	)
}

func (ExecCommandStreamRunner) Run(ctx context.Context, exe string, args []string, emit func(string)) (string, error) {
	return runCommandStreaming(ctx, exe, args, emit)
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

type ExtraArg struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SyncArgs struct {
	Base     string
	Category string
	Item     string
	Extra    []ExtraArg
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
	name := strings.ToLower(strings.TrimSpace(typ))
	log.Printf("cmd run start name=%s", name)
	inv, err := s.prepareInvocation(typ, path, syncArgs)
	if err != nil {
		log.Printf("cmd run error name=%s err=%v output=%q", name, err, "")
		return "", err
	}
	return s.runPreparedInvocation(name, inv)
}

// openMatchedDirectory receives only paths resolved within the saved match roots.
func (s *CommandService) openMatchedDirectory(path string) (string, error) {
	script, err := s.resolveScript("opendir")
	if err != nil {
		return "", err
	}
	inv, err := s.buildInvoke(script, s.formatFlag("Path", "path", path))
	if err != nil {
		return "", err
	}
	log.Printf("cmd run start name=opendir")
	return s.runPreparedInvocation("opendir", inv)
}

func (s *CommandService) systemPlayerSupported() bool {
	_, err := s.resolveScript("playvideo")
	return err == nil
}

// Paths are resolved and authorized by SystemPlayerService before invocation.
func (s *CommandService) playSystemVideo(path string) error {
	script, err := s.resolveScript("playvideo")
	if err != nil {
		return err
	}
	inv, err := s.buildInvoke(script, s.formatFlag("Path", "path", path))
	if err != nil {
		return err
	}
	_, err = s.runPreparedInvocation("playvideo", inv)
	return err
}

func (s *CommandService) runPreparedInvocation(name string, inv scriptInvocation) (string, error) {
	output, err := s.runner.Run(inv.Exe, inv.Args...)
	if err != nil {
		log.Printf("cmd run error name=%s err=%v output=%q", name, err, output)
		return output, &CommandOutputError{Output: output, Err: err}
	}
	log.Printf("cmd run ok name=%s output=%q", name, output)
	return output, nil
}

// ValidateInvocation checks that name/args resolve to a runnable script without executing it.
func (s *CommandService) ValidateInvocation(typ, path string, syncArgs SyncArgs) error {
	_, err := s.prepareInvocation(typ, path, syncArgs)
	return err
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
	var args []string
	switch name {
	case "playvideo":
		// Native playback must go through the authenticated, same-host endpoint.
		return nil, ErrUnsupportedCommand
	case "shutdown", "restart":
		// no built-in args
	case "opendir":
		abs, err := s.resolveOpenDirPath(path)
		if err != nil {
			return nil, err
		}
		args = s.formatFlag("Path", "path", abs)
	case "sync":
		normalized, err := sanitizeSyncArgs(syncArgs)
		if err != nil {
			return nil, err
		}
		args = s.formatFlag("Base", "base", normalized.Base)
		if normalized.Category != "" {
			args = append(args, s.formatFlag("Category", "category", normalized.Category)...)
		}
		args = append(args, s.formatFlag("Item", "item", normalized.Item)...)
	default:
		// custom scripts: only extra args
	}
	extra, err := s.formatExtraArgs(syncArgs.Extra)
	if err != nil {
		return nil, err
	}
	return append(args, extra...), nil
}

func (s *CommandService) formatExtraArgs(extra []ExtraArg) ([]string, error) {
	if len(extra) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(extra)*2)
	for _, arg := range extra {
		name := strings.TrimSpace(arg.Name)
		value := strings.TrimSpace(arg.Value)
		if name == "" {
			if value == "" {
				continue
			}
			if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
				return nil, ErrUnsafeValue
			}
			out = append(out, value)
			continue
		}
		if !extraArgNamePattern.MatchString(name) {
			return nil, ErrInvalidExtraArg
		}
		if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
			return nil, ErrUnsafeValue
		}
		winName := name
		unixName := strings.ToLower(strings.ReplaceAll(name, "_", "-"))
		out = append(out, s.formatFlag(winName, unixName, value)...)
	}
	return out, nil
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
		// Use -Command so we can force UTF-8 console/output encoding before the script runs.
		// -File alone inherits the system code page (often GBK on Chinese Windows).
		return scriptInvocation{
			Exe:  "powershell",
			Args: []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", buildPowerShellUTF8Command(scriptPath, scriptArgs)},
		}, nil
	case "linux", "darwin":
		args := append([]string{scriptPath}, scriptArgs...)
		return scriptInvocation{Exe: "/bin/sh", Args: args}, nil
	default:
		return scriptInvocation{}, ErrUnsupportedPlatform
	}
}

// powerShellFlagPattern matches parameter-name tokens produced by formatFlag
// (e.g. "-Path"). Quoting them would make PowerShell bind them positionally as
// plain strings instead of as parameter names.
var powerShellFlagPattern = regexp.MustCompile(`^-[A-Za-z][A-Za-z0-9_-]*$`)

func buildPowerShellUTF8Command(scriptPath string, scriptArgs []string) string {
	var b strings.Builder
	b.WriteString("chcp 65001 > $null; ")
	b.WriteString("$OutputEncoding = [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false); ")
	b.WriteString("& ")
	b.WriteString(quotePowerShellArg(scriptPath))
	for _, arg := range scriptArgs {
		b.WriteByte(' ')
		if powerShellFlagPattern.MatchString(arg) {
			b.WriteString(arg)
		} else {
			b.WriteString(quotePowerShellArg(arg))
		}
	}
	return b.String()
}

func quotePowerShellArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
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
