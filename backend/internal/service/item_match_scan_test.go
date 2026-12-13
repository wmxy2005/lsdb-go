package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
