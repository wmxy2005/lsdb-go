package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"lsdb-go/backend/internal/repository"
)

func TestItemMatchScanModificationTime(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	svc := NewItemMatchService(repository.NewItemMatchRepository(db), videoService.config, nil)
	rootA, rootB := t.TempDir(), t.TempDir()
	older := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	newer := older.Add(24 * time.Hour)
	for _, directory := range []string{filepath.Join(rootA, "shared", "child"), filepath.Join(rootB, "shared"), filepath.Join(rootA, "only-a")} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeMatchedTestFile(t, rootA, "shared/video.mp4")
	writeMatchedTestFile(t, rootA, "only-a/video.mp4")
	for path, modifiedAt := range map[string]time.Time{
		filepath.Join(rootA, "shared"):          older,
		filepath.Join(rootB, "shared"):          newer,
		filepath.Join(rootA, "shared", "child"): newer.Add(24 * time.Hour),
		filepath.Join(rootA, "only-a"):          older,
	} {
		if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
			t.Fatal(err)
		}
	}
	for _, roots := range [][]string{{rootA, rootB}, {rootB, rootA}} {
		setMatchedTestRoots(t, settings, append(roots, filepath.Join(rootA, "offline"))...)
		result, err := svc.Scan(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Folders) != 2 || len(result.Warnings) != 1 {
			t.Fatalf("unexpected scan: %#v", result)
		}
		for _, folder := range result.Folders {
			expectedRoot, expectedTime, expectedSources := rootA, older, 1
			if folder.Folder == "shared" {
				expectedRoot, expectedTime, expectedSources = rootB, newer, 2
			}
			info, err := os.Stat(filepath.Join(expectedRoot, folder.Folder))
			if err != nil {
				t.Fatal(err)
			}
			if !folder.ModifiedAt.Equal(info.ModTime()) || !folder.ModifiedAt.Equal(expectedTime) || len(folder.Sources) != expectedSources || len(folder.Candidates) != 0 {
				t.Fatalf("unexpected folder: %#v", folder)
			}
			encoded, err := json.Marshal(folder)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				ModifiedAt string `json:"modifiedAt"`
			}
			if err := json.Unmarshal(encoded, &wire); err != nil {
				t.Fatal(err)
			}
			parsed, err := time.Parse(time.RFC3339Nano, wire.ModifiedAt)
			if err != nil || !parsed.Equal(expectedTime) {
				t.Fatalf("invalid wire timestamp %q: %v", wire.ModifiedAt, err)
			}
		}
	}
}

func TestItemMatchScanRecursiveVideoFolders(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	for _, stmt := range []string{
		`UPDATE items SET name='ABC-123' WHERE id=1`,
		`UPDATE items SET name='XYZ-456' WHERE id=2`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
		`INSERT INTO items_match VALUES (1,'existing',99)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rootA, rootB := t.TempDir(), t.TempDir()
	for _, name := range []string{
		"root.mp4", "container/ABC-123/video.MP4", "container/ABC-123/child/clip.mkv",
		"container/ABC-123/child/notes.txt", "ABC-123/XYZ-456/clip.webm",
		"different/ABC-123/film.avi", "existing/old.mp4", "existing/nested/XYZ-456/clip.mov",
		"nonvideo/readme.txt",
	} {
		writeMatchedTestFile(t, rootA, name)
	}
	for _, name := range []string{"empty", "fake.mp4"} {
		if err := os.Mkdir(filepath.Join(rootA, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeMatchedTestFile(t, rootB, "container/ABC-123/readme.txt")
	setMatchedTestRoots(t, settings, rootA, rootA, rootB, filepath.Join(rootA, "offline"))
	repo := repository.NewItemMatchRepository(db)
	svc := NewItemMatchService(repo, videoService.config, nil)
	result, err := svc.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int64{
		"container/ABC-123": {1}, "container/ABC-123/child": {},
		"ABC-123/XYZ-456": {2}, "different/ABC-123": {1}, "existing/nested/XYZ-456": {2},
	}
	if len(result.Folders) != len(want) || result.Skipped != 1 || len(result.Warnings) != 1 {
		t.Fatalf("unexpected scan: %#v", result)
	}
	for i, folder := range result.Folders {
		expected, found := want[folder.Folder]
		if !found || (i > 0 && !videoNameLess(result.Folders[i-1].Folder, folder.Folder)) {
			t.Fatalf("unexpected folder or order: %#v", result.Folders)
		}
		ids := []int64{}
		for _, candidate := range folder.Candidates {
			ids = append(ids, candidate.ID)
		}
		if !reflect.DeepEqual(ids, expected) {
			t.Fatalf("%s matched %v, want %v", folder.Folder, ids, expected)
		}
		if folder.Folder == "container/ABC-123" && (folder.FilesInside != 4 || !reflect.DeepEqual(folder.Sources, []string{rootA, rootB})) {
			t.Fatalf("sources without direct video were lost or counted twice: %#v", folder)
		}
	}
	record, err := repo.Get(1)
	if err != nil || record.FilesInside == nil || *record.FilesInside != 2 {
		t.Fatalf("existing parent statistics: %#v %v", record, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.Scan(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestItemMatchScanSkipsSymlinks(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	root, outside := t.TempDir(), t.TempDir()
	video := writeMatchedTestFile(t, outside, "hidden/video.mp4")
	writeMatchedTestFile(t, root, "visible/video.mp4")
	if err := os.Mkdir(filepath.Join(root, "links-only"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(root, "linked"):                  outside,
		filepath.Join(root, "visible", "linked"):       outside,
		filepath.Join(root, "links-only", "video.mp4"): video,
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	setMatchedTestRoots(t, settings, root)
	svc := NewItemMatchService(repository.NewItemMatchRepository(db), videoService.config, nil)
	result, err := svc.Scan(context.Background())
	if err != nil || len(result.Folders) != 1 || len(result.Warnings) != 0 || result.Folders[0].Folder != "visible" || result.Folders[0].FilesInside != 1 {
		t.Fatalf("symlinks were scanned: %#v %v", result, err)
	}
}

func TestScanOnlyRefreshesDiscoveredFolders(t *testing.T) {
	videoService, db, settings := newMatchedVideoTestService(t)
	root := t.TempDir()
	offline := filepath.Join(root, "offline-root")
	writeMatchedTestFile(t, root, "visible/one.txt")
	writeMatchedTestFile(t, root, "parent/nested/two.jpg")
	for _, stmt := range []string{
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,folder_modified_at TEXT)`,
		`INSERT INTO items_match(rowid,item_id,folder,files_inside,folder_modified_at) VALUES
		 (1,1,'visible',99,'2025-01-01T00:00:00Z'),
		 (2,2,'visible',21,'2025-01-01T00:00:00Z'),
		 (3,1,'parent/nested',99,'2025-01-01T00:00:00Z'),
		 (4,1,'missing',7,'2025-01-01T00:00:00Z'),
		 (5,1,'parent/missing',8,'2025-01-01T00:00:00Z'),
		 (6,1,'offline/child/grandchild',9,'2025-01-01T00:00:00Z')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	setMatchedTestRoots(t, settings, root, offline)
	repo := repository.NewItemMatchRepository(db)
	svc := NewItemMatchService(repo, videoService.config, nil)
	result, err := svc.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 1 || result.Warnings[0].Path != offline {
		t.Fatalf("unavailable historical folders were probed: %#v", result.Warnings)
	}
	for id, expected := range map[int64]int64{1: 1, 2: 1, 3: 1, 4: 7, 5: 8, 6: 9} {
		record, err := repo.Get(id)
		if err != nil || record.FilesInside == nil || *record.FilesInside != expected {
			t.Fatalf("record %d: %#v %v", id, record, err)
		}
		if id >= 4 && (record.ModifiedAt == nil || *record.ModifiedAt != "2025-01-01T00:00:00Z") {
			t.Fatalf("unavailable record %d lost its timestamp: %#v", id, record)
		}
	}
	for _, folder := range result.Folders {
		if folder.Folder == "visible" {
			t.Fatal("existing folder became a candidate")
		}
	}
}
