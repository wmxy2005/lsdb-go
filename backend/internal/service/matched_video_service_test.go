package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/config"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func newMatchedVideoTestService(t *testing.T) (*MatchedVideoService, *gorm.DB, *repository.SettingRepository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&model.Setting{}, &model.Item{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO items(id) VALUES (1), (2)").Error; err != nil {
		t.Fatal(err)
	}
	settings := repository.NewSettingRepository(db)
	svc := NewMatchedVideoService(repository.NewItemRepository(db), NewConfigService(settings, config.Config{}))
	return svc, db, settings
}

func seedVideoMatches(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Exec(`CREATE TABLE items_match(item_id INTEGER, folder TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id     int
		folder string
	}{
		{1, "folder-a"}, {1, "folder-a"}, {1, "folder-b"}, {1, "missing"},
		{1, "../outside"}, {1, "/absolute"}, {1, "C:\\absolute"}, {999, "folder-a"},
	} {
		if err := db.Exec("INSERT INTO items_match VALUES (?, ?)", row.id, row.folder).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func writeMatchedTestFile(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func setMatchedTestRoots(t *testing.T, settings *repository.SettingRepository, roots ...string) {
	t.Helper()
	value, err := json.Marshal(roots)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(settingKeyItemsMatch, string(value)); err != nil {
		t.Fatal(err)
	}
}

func TestMatchedVideosScanEveryRootAndFolder(t *testing.T) {
	svc, db, settings := newMatchedVideoTestService(t)
	seedVideoMatches(t, db)
	rootA, rootB := t.TempDir(), t.TempDir()
	for _, name := range []string{"folder-a/z.MP4", "folder-a/a.webm", "folder-a/sub/中文 #+.mkv", "folder-b/clip.TS", "folder-a/picture.jpg", "folder-a/notes.txt", "unmatched/hidden.mp4"} {
		writeMatchedTestFile(t, rootA, name)
	}
	writeMatchedTestFile(t, rootB, "folder-a/a.webm")
	writeMatchedTestFile(t, rootB, "folder-b/demo.wmv")
	// Empty, nonexistent, non-directory and repeated roots are harmless. Preserve
	// their original indices so the returned URL identifies the correct source.
	nonDirectory := writeMatchedTestFile(t, rootB, "not-a-directory")
	setMatchedTestRoots(t, settings, "", filepath.Join(rootB, "missing"), rootA, rootA, nonDirectory, rootB)
	videos, err := svc.List(1)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, video := range videos {
		names = append(names, video.Name)
		u, err := url.Parse(video.URL)
		if err != nil {
			t.Fatal(err)
		}
		query := u.Query()
		rootIndex := 2
		if query.Get("root") == "5" {
			rootIndex = 5
		}
		resolved, err := svc.Resolve(1, rootIndex, query.Get("folder"), query.Get("filename"))
		if err != nil {
			t.Fatalf("URL %s cannot be played: %v", video.URL, err)
		}
		if !FileExists(resolved) || query.Get("itemId") != "1" {
			t.Fatalf("invalid video: %#v", video)
		}
	}
	want := []string{"folder-a/a.webm", "folder-a/sub/中文 #+.mkv", "folder-a/z.MP4", "folder-b/clip.TS", "folder-a/a.webm", "folder-b/demo.wmv"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names=%v, want=%v", names, want)
	}
	// Edits to config and filesystem are visible without restarting or caching.
	setMatchedTestRoots(t, settings, rootB)
	writeMatchedTestFile(t, rootB, "folder-a/new.flv")
	videos, err = svc.List(1)
	if err != nil || len(videos) != 3 {
		t.Fatalf("updated list=%v, err=%v", videos, err)
	}
}

func TestMatchedVideosMissingConfigAndOptionalTable(t *testing.T) {
	svc, db, settings := newMatchedVideoTestService(t)
	assertEmpty := func(id int64) {
		t.Helper()
		videos, err := svc.List(id)
		if err != nil || videos == nil || len(videos) != 0 {
			t.Fatalf("id=%d: videos=%v err=%v", id, videos, err)
		}
	}
	assertEmpty(1)
	seedVideoMatches(t, db)
	assertEmpty(1)
	for _, config := range []string{"[]", "null", "invalid JSON", `["valid",2]`, `{}`} {
		if err := settings.Set(settingKeyItemsMatch, config); err != nil {
			t.Fatal(err)
		}
		assertEmpty(1)
	}
	root := t.TempDir()
	writeMatchedTestFile(t, root, "folder-a/clip.mp4")
	setMatchedTestRoots(t, settings, root)
	assertEmpty(2)
	assertEmpty(999)
	if err := db.Exec("DROP TABLE settings").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.List(1); err == nil {
		t.Fatal("database errors must not be swallowed")
	}
}

func TestMatchedVideoResolveRejectsUnrelatedAndUnsafePaths(t *testing.T) {
	svc, db, settings := newMatchedVideoTestService(t)
	seedVideoMatches(t, db)
	root := t.TempDir()
	path := writeMatchedTestFile(t, root, "folder-a/sub/clip.mp4")
	setMatchedTestRoots(t, settings, root)
	for _, tc := range []struct {
		id           int64
		root         int
		folder, file string
		want         error
	}{
		{1, 0, "folder-a", "../clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 0, "folder-a", "sub\\..\\clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 0, "folder-a", "C:\\clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 0, "folder-a", "/clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 0, "folder-a", "notes.txt", ErrInvalidMatchedVideoPath},
		{1, -1, "folder-a", "clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 0, "../outside", "clip.mp4", ErrInvalidMatchedVideoPath},
		{1, 9, "folder-a", "clip.mp4", os.ErrNotExist},
		{1, 0, "unmatched", "clip.mp4", os.ErrNotExist},
		{2, 0, "folder-a", "clip.mp4", os.ErrNotExist},
		{999, 0, "folder-a", "clip.mp4", os.ErrNotExist},
	} {
		if _, err := svc.Resolve(tc.id, tc.root, tc.folder, tc.file); !errors.Is(err, tc.want) {
			t.Errorf("%+v: err=%v", tc, err)
		}
	}
	if _, err := svc.Resolve(1, 0, "folder-a", "sub/clip.mp4"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(1, 0, "folder-a", "sub/clip.mp4"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted video: %v", err)
	}
}

func TestMatchedVideosRejectSymlinkEscape(t *testing.T) {
	svc, db, settings := newMatchedVideoTestService(t)
	seedVideoMatches(t, db)
	root, outside := t.TempDir(), t.TempDir()
	inside := writeMatchedTestFile(t, root, "folder-a/inside.mp4")
	outFile := writeMatchedTestFile(t, outside, "outside.mp4")
	link := filepath.Join(root, "folder-a", "escape.mp4")
	if err := os.Symlink(outFile, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if err := os.Symlink(inside, filepath.Join(root, "folder-a", "alias.mp4")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "folder-a", "outside-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "folder-b")); err != nil {
		t.Fatal(err)
	}
	setMatchedTestRoots(t, settings, root)
	videos, err := svc.List(1)
	if err != nil || len(videos) != 1 {
		t.Fatalf("list=%v err=%v", videos, err)
	}
	for _, file := range []string{"escape.mp4", "outside-dir/outside.mp4"} {
		if _, err := svc.Resolve(1, 0, "folder-a", file); !errors.Is(err, ErrInvalidMatchedVideoPath) {
			t.Fatalf("file=%s err=%v", file, err)
		}
	}
	if _, err := svc.Resolve(1, 0, "folder-b", "outside.mp4"); !errors.Is(err, ErrInvalidMatchedVideoPath) {
		t.Fatalf("escaping folder: %v", err)
	}
}
