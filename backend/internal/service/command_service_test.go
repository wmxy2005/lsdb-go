package service

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type commandCall struct {
	name string
	args []string
}

type fakeCommandRunner struct {
	calls  []commandCall
	err    error
	output string
}

func (r *fakeCommandRunner) Start(name string, args ...string) error {
	r.calls = append(r.calls, commandCall{name: name, args: append([]string{}, args...)})
	return r.err
}

func (r *fakeCommandRunner) Run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, commandCall{name: name, args: append([]string{}, args...)})
	return r.output, r.err
}

func writeOSScripts(t *testing.T, scriptDir, osName string, names ...string) {
	t.Helper()
	ext := ".ps1"
	if osName != "windows" {
		ext = ".sh"
	}
	dir := filepath.Join(scriptDir, osName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		path := filepath.Join(dir, name+ext)
		if err := os.WriteFile(path, []byte("# test script\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommandServiceRun(t *testing.T) {
	t.Run("shutdown", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("shutdown", ""); err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "shutdown.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath))
	})

	t.Run("restart", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "restart")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("restart", ""); err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "restart.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath))
	})

	t.Run("opendir", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		fileRoot := t.TempDir()
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "opendir")
		svc := NewCommandServiceWithRunner(fileRoot, scriptDir, "windows", runner)
		dir := filepath.Join(fileRoot, "wallpaper", "4k")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := svc.Run("opendir", "wallpaper/4k"); err != nil {
			t.Fatal(err)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "opendir.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath, "-Path", abs))
	})

	t.Run("opendir missing path", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "opendir")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("opendir", " "); !errors.Is(err, ErrMissingPath) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("opendir invalid path", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "opendir")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("opendir", "missing"); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("opendir file path", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		fileRoot := t.TempDir()
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "opendir")
		svc := NewCommandServiceWithRunner(fileRoot, scriptDir, "windows", runner)
		path := filepath.Join(fileRoot, "file.txt")
		if err := os.WriteFile(path, []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.Run("opendir", "file.txt"); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("opendir unsafe path", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "opendir")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("opendir", "../outside"); !errors.Is(err, ErrUnsafePath) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("sync", func(t *testing.T) {
		runner := &fakeCommandRunner{output: "sync ok"}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		output, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base:     "base",
			Category: "category",
			Item:     "item-001",
		})
		if err != nil {
			t.Fatal(err)
		}
		if output != "sync ok" {
			t.Fatalf("output = %q", output)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "sync.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath,
			"-Base", "base", "-Category", "category", "-Item", "item-001",
		))
	})

	t.Run("sync missing base", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("sync", "", SyncArgs{
			Category: "category",
			Item:     "item-001",
		})
		if !errors.Is(err, ErrMissingBase) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("sync optional category", func(t *testing.T) {
		runner := &fakeCommandRunner{output: "sync ok"}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		output, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base: "base",
			Item: "item-001",
		})
		if err != nil {
			t.Fatal(err)
		}
		if output != "sync ok" {
			t.Fatalf("output = %q", output)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "sync.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath,
			"-Base", "base", "-Item", "item-001",
		))
	})

	t.Run("sync missing item", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base:     "base",
			Category: "category",
		})
		if !errors.Is(err, ErrMissingItem) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("sync unsafe value", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base:     "base",
			Category: "../actress",
			Item:     "item-001",
		})
		if !errors.Is(err, ErrUnsafeValue) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("sync runner error exposes output", func(t *testing.T) {
		runErr := errors.New("exit status 1")
		runner := &fakeCommandRunner{output: "boom", err: runErr}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		output, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base:     "base",
			Category: "category",
			Item:     "item-001",
		})
		if output != "boom" {
			t.Fatalf("output = %q", output)
		}
		var outputErr *CommandOutputError
		if !errors.As(err, &outputErr) {
			t.Fatalf("err = %T %v", err, err)
		}
		if outputErr.Output != "boom" {
			t.Fatalf("outputErr.Output = %q", outputErr.Output)
		}
		if !errors.Is(err, runErr) {
			t.Fatalf("err = %v", err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "sync.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath,
			"-Base", "base", "-Category", "category", "-Item", "item-001",
		))
	})

	t.Run("unsupported command", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		svc := NewCommandServiceWithRunner(t.TempDir(), t.TempDir(), "windows", runner)
		if err := svc.Run("unknown", ""); !errors.Is(err, ErrUnsupportedCommand) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("linux uses sh", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "linux", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "linux", runner)
		if err := svc.Run("shutdown", ""); err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "linux", "shutdown.sh"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "/bin/sh", []string{scriptPath})
	})

	t.Run("missing script on linux", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		svc := NewCommandServiceWithRunner(t.TempDir(), t.TempDir(), "linux", runner)
		if err := svc.Run("shutdown", ""); !errors.Is(err, ErrUnsupportedCommand) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("illegal name", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		svc := NewCommandServiceWithRunner(t.TempDir(), t.TempDir(), "windows", runner)
		if err := svc.Run("../shutdown", ""); !errors.Is(err, ErrUnsupportedCommand) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("runner error", func(t *testing.T) {
		startErr := errors.New("start failed")
		runner := &fakeCommandRunner{err: startErr}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		if err := svc.Run("shutdown", ""); !errors.Is(err, startErr) {
			t.Fatalf("err = %v", err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "shutdown.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath))
	})

	t.Run("unsupported platform", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		svc := NewCommandServiceWithRunner(t.TempDir(), t.TempDir(), "freebsd", runner)
		if err := svc.Run("shutdown", ""); !errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})
}

func TestCommandServiceExtraArgs(t *testing.T) {
	t.Run("custom script with extra args windows", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "my-job")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("my-job", "", SyncArgs{
			Extra: []ExtraArg{{Name: "Foo", Value: "bar"}, {Name: "Baz_Qux", Value: "1"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "my-job.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath,
			"-Foo", "bar", "-Baz_Qux", "1",
		))
	})

	t.Run("sync appends extra after built-in", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "linux", "sync")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "linux", runner)
		_, err := svc.RunWithArgs("sync", "", SyncArgs{
			Base: "b", Item: "i",
			Extra: []ExtraArg{{Name: "Mode", Value: "fast"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "linux", "sync.sh"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "/bin/sh", []string{
			scriptPath, "--base", "b", "--item", "i", "--mode", "fast",
		})
	})

	t.Run("invalid extra name", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("shutdown", "", SyncArgs{
			Extra: []ExtraArg{{Name: "bad name", Value: "x"}},
		})
		if !errors.Is(err, ErrInvalidExtraArg) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("unsafe extra value", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("shutdown", "", SyncArgs{
			Extra: []ExtraArg{{Name: "Path", Value: "../etc"}},
		})
		if !errors.Is(err, ErrUnsafeValue) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})

	t.Run("positional only", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "my-job")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("my-job", "", SyncArgs{
			Extra: []ExtraArg{{Name: "", Value: "alpha"}, {Name: "", Value: "beta"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "windows", "my-job.ps1"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(scriptPath, "alpha", "beta"))
	})

	t.Run("flag and positional mixed", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "linux", "my-job")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "linux", runner)
		_, err := svc.RunWithArgs("my-job", "", SyncArgs{
			Extra: []ExtraArg{
				{Name: "Mode", Value: "fast"},
				{Name: "", Value: "payload"},
				{Name: "", Value: ""},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		scriptPath, err := filepath.Abs(filepath.Join(scriptDir, "linux", "my-job.sh"))
		if err != nil {
			t.Fatal(err)
		}
		assertCommandCall(t, runner, "/bin/sh", []string{
			scriptPath, "--mode", "fast", "payload",
		})
	})

	t.Run("positional unsafe value", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		scriptDir := t.TempDir()
		writeOSScripts(t, scriptDir, "windows", "shutdown")
		svc := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
		_, err := svc.RunWithArgs("shutdown", "", SyncArgs{
			Extra: []ExtraArg{{Name: "", Value: "a/b"}},
		})
		if !errors.Is(err, ErrUnsafeValue) {
			t.Fatalf("err = %v", err)
		}
		assertNoCommandCalls(t, runner)
	})
}

// Flag names must stay unquoted: PowerShell treats a quoted '-Path' as a
// positional string argument instead of a parameter name, which fails with
// "A positional parameter cannot be found that accepts argument".
func TestBuildPowerShellUTF8CommandKeepsFlagNamesUnquoted(t *testing.T) {
	got := buildPowerShellUTF8Command(`C:\scripts\sync.ps1`, []string{
		"-Base", "movies", "-Item", "it's", "alpha",
	})
	want := "chcp 65001 > $null; " +
		"$OutputEncoding = [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false); " +
		`& 'C:\scripts\sync.ps1' -Base 'movies' -Item 'it''s' 'alpha'`
	if got != want {
		t.Fatalf("command = %q, want %q", got, want)
	}
}

func powershellUTF8Args(scriptPath string, scriptArgs ...string) []string {
	return []string{
		"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
		buildPowerShellUTF8Command(scriptPath, scriptArgs),
	}
}

func assertCommandCall(t *testing.T, runner *fakeCommandRunner, name string, args []string) {
	t.Helper()
	if len(runner.calls) != 1 {
		t.Fatalf("calls = %#v", runner.calls)
	}
	call := runner.calls[0]
	if call.name != name || !reflect.DeepEqual(call.args, args) {
		t.Fatalf("call = %#v, want name=%q args=%#v", call, name, args)
	}
}

func assertNoCommandCalls(t *testing.T, runner *fakeCommandRunner) {
	t.Helper()
	if len(runner.calls) != 0 {
		t.Fatalf("calls = %#v", runner.calls)
	}
}
