package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func TestOpenMatchFolderUsesConfiguredRoots(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	scriptDir := t.TempDir()
	writeOSScripts(t, scriptDir, "windows", "opendir")
	runner := &fakeCommandRunner{}
	commands := NewCommandServiceWithRunner(t.TempDir(), scriptDir, "windows", runner)
	svc := NewItemMatchService(repository.NewItemMatchRepository(db), videoService.config, commands)
	rootA, rootB := t.TempDir(), t.TempDir()
	folder := "子目录/片名 ' with spaces..and-dots"
	for _, root := range []string{rootA, rootB} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(folder)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// No items_match records are required: scan candidates may be opened before import.
	for _, roots := range [][]string{{filepath.Join(rootA, "offline"), rootA, rootB}, {rootB, rootA}} {
		setMatchedTestRoots(t, settings, roots...)
		path, err := svc.OpenFolder(context.Background(), folder)
		if err != nil {
			t.Fatal(err)
		}
		expectedRoot := rootA
		if roots[0] == rootB {
			expectedRoot = rootB
		}
		expected, err := filepath.EvalSymlinks(filepath.Join(expectedRoot, filepath.FromSlash(folder)))
		if err != nil {
			t.Fatal(err)
		}
		if path != expected {
			t.Fatalf("opened %q, want first available root %q", path, expected)
		}
		assertCommandCall(t, runner, "powershell", powershellUTF8Args(filepath.Join(scriptDir, "windows", "opendir.ps1"), "-Path", expected))
		runner.calls = nil
	}
	setMatchedTestRoots(t, settings, rootA)
	// A valid folder still cannot be passed to the original resource-root endpoint.
	if err := commands.Run("opendir", filepath.Join(rootA, filepath.FromSlash(folder))); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("resource-root opening must still reject absolute paths: %v", err)
	}
	assertNoCommandCalls(t, runner)

	for _, folder := range []string{"", "../outside", "nested/../outside", rootB, "C:\\outside", "bad\x00name"} {
		if _, err := svc.OpenFolder(context.Background(), folder); !errors.Is(err, model.ErrInvalidMatchFolders) {
			t.Fatalf("invalid folder %q: %v", folder, err)
		}
		assertNoCommandCalls(t, runner)
	}
	for _, roots := range [][]string{{}, {filepath.Join(rootA, "offline")}, {rootA}} {
		setMatchedTestRoots(t, settings, roots...)
		if _, err := svc.OpenFolder(context.Background(), "missing-folder"); !errors.Is(err, ErrMatchFolderUnavailable) {
			t.Fatalf("offline/missing folder: %v", err)
		}
		assertNoCommandCalls(t, runner)
	}
	setMatchedTestRoots(t, settings, rootA)
	if err := os.WriteFile(filepath.Join(rootA, "regular-file"), []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenFolder(context.Background(), "regular-file"); !errors.Is(err, ErrMatchFolderUnavailable) {
		t.Fatalf("regular file should not be opened: %v", err)
	}
	assertNoCommandCalls(t, runner)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.OpenFolder(ctx, folder); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request: %v", err)
	}
	assertNoCommandCalls(t, runner)
	runner.err, runner.output = errors.New("launcher failed"), "folder launcher failed"
	if _, err := svc.OpenFolder(context.Background(), folder); err == nil || err.Error() != runner.output {
		t.Fatalf("launcher failure should be reported: %v", err)
	}
}

func TestOpenMatchFolderRejectsEscapingSymlink(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	setMatchedTestRoots(t, settings, root)
	runner := &fakeCommandRunner{}
	commands := NewCommandServiceWithRunner(t.TempDir(), t.TempDir(), "windows", runner)
	svc := NewItemMatchService(repository.NewItemMatchRepository(db), videoService.config, commands)
	if _, err := svc.OpenFolder(context.Background(), "escape"); !errors.Is(err, ErrMatchFolderUnavailable) {
		t.Fatalf("escaping symlink must not be opened: %v", err)
	}
	assertNoCommandCalls(t, runner)
}
