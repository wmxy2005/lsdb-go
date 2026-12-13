package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func TestMatchFolderStatsCountsAllFilesAcrossSources(t *testing.T) {
	rootA, rootB := t.TempDir(), t.TempDir()
	for _, file := range []struct{ root, name string }{{rootA, "shared/video.mp4"}, {rootA, "shared/nested/.notes.txt"}, {rootB, "shared/video.mp4"}} {
		writeMatchedTestFile(t, file.root, file.name)
	}
	older := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	newer := older.Add(time.Hour)
	for directory, modifiedAt := range map[string]time.Time{filepath.Join(rootA, "shared"): older, filepath.Join(rootB, "shared"): newer, filepath.Join(rootA, "shared/nested"): newer.Add(time.Hour)} {
		if err := os.Chtimes(directory, modifiedAt, modifiedAt); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := collectMatchFolderStats(context.Background(), []string{rootA, rootB, rootA, filepath.Join(rootA, "offline")}, "shared")
	if err != nil || !stats.Valid() || *stats.FilesInside != 3 || *stats.ModifiedAt != newer.Format(time.RFC3339Nano) || len(stats.Sources) != 2 {
		t.Fatalf("unexpected stats: %#v %v", stats, err)
	}
	if err := os.Mkdir(filepath.Join(rootA, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	stats, err = collectMatchFolderStats(context.Background(), []string{rootA}, "empty")
	if err != nil || !stats.Valid() || *stats.FilesInside != 0 {
		t.Fatalf("empty directory stats: %#v %v", stats, err)
	}
	stats, err = collectMatchFolderStats(context.Background(), []string{rootA}, "missing")
	if err != nil || stats.Valid() || stats.FilesInside != nil || stats.ModifiedAt != nil || len(stats.Warnings) == 0 {
		t.Fatalf("missing directory stats: %#v %v", stats, err)
	}
	if _, err := collectMatchFolderStats(context.Background(), []string{rootA}, "../outside"); err == nil {
		t.Fatal("unsafe path accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := collectMatchFolderStats(ctx, []string{rootA}, "shared"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestMatchFolderStatsSkipsSymlinksAndRejectsEscapingSources(t *testing.T) {
	root, other, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeMatchedTestFile(t, root, "shared/real.txt")
	writeMatchedTestFile(t, outside, "hidden.txt")
	if err := os.Symlink(outside, filepath.Join(root, "shared", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	stats, err := collectMatchFolderStats(context.Background(), []string{root}, "shared")
	if err != nil || !stats.Valid() || *stats.FilesInside != 1 {
		t.Fatalf("followed a directory symlink: %#v %v", stats, err)
	}
	if err := os.Symlink(outside, filepath.Join(other, "shared")); err != nil {
		t.Fatal(err)
	}
	stats, err = collectMatchFolderStats(context.Background(), []string{root, other}, "shared")
	if err != nil || stats.Valid() || stats.FilesInside != nil || len(stats.Warnings) == 0 {
		t.Fatalf("incomplete snapshot accepted: %#v %v", stats, err)
	}
}

func TestMatchMetadataRefreshIsAtomicAndChecksFolderSnapshot(t *testing.T) {
	_, db, _ := newMatchedVideoTestService(t)
	for _, stmt := range []string{
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,folder_modified_at TEXT)`,
		`INSERT INTO items_match(rowid,item_id,folder,files_inside) VALUES (1,1,'original',99),(2,2,'original',99)`,
		`CREATE TRIGGER reject_metadata BEFORE UPDATE ON items_match WHEN OLD.rowid=2 BEGIN SELECT RAISE(ABORT,'blocked'); END`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewItemMatchRepository(db)
	refs, err := repo.FolderRefs()
	if err != nil {
		t.Fatal(err)
	}
	count, timestamp := int64(1), "2025-01-02T03:04:05Z"
	metadata := map[string]model.MatchFolderMetadata{"original": {FilesInside: &count, ModifiedAt: &timestamp}}
	if err := repo.RefreshMetadata(context.Background(), refs, metadata); err == nil {
		t.Fatal("expected failed metadata update")
	}
	for _, id := range []int64{1, 2} {
		record, err := repo.Get(id)
		if err != nil || *record.FilesInside != 99 || record.ModifiedAt != nil {
			t.Fatalf("partial update committed: %#v %v", record, err)
		}
	}
	if err := db.Exec(`DROP TRIGGER reject_metadata`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE items_match SET folder='moved' WHERE rowid=1`).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.RefreshMetadata(context.Background(), refs, metadata); err != nil {
		t.Fatal(err)
	}
	first, err := repo.Get(1)
	if err != nil || *first.FilesInside != 99 || first.ModifiedAt != nil {
		t.Fatalf("updated a changed folder: %#v %v", first, err)
	}
	second, err := repo.Get(2)
	if err != nil || *second.FilesInside != 1 || *second.ModifiedAt != timestamp {
		t.Fatalf("unchanged folder was not refreshed: %#v %v", second, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := repo.RefreshMetadata(ctx, refs, metadata); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh: %v", err)
	}
}
