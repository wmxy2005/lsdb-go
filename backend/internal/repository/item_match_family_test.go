package repository

import (
	"errors"
	"reflect"
	"testing"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
)

func openMatchFamilyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := openItemTestDB(t)
	raw, _ := db.DB()
	t.Cleanup(func() { raw.Close() })
	for _, sql := range []string{
		`INSERT INTO items(id,name) VALUES(4,'sibling'),(5,'other primary'),(6,'other child'),(7,'unrelated')`,
		`UPDATE items SET updated_at='2000-01-01 00:00:00'`,
		`CREATE TABLE items_reference(item_id INTEGER PRIMARY KEY,reference_id INTEGER NOT NULL)`,
		`INSERT INTO items_reference VALUES(2,1),(3,2),(4,1),(6,5)`,
		`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,folder_modified_at TEXT)`,
		`INSERT INTO items_match(item_id,folder,files_inside,folder_modified_at) VALUES
		 (1,'one',1,'2020-01-01T00:00:00Z'),
		 (2,'one',2,'2020-02-01T00:00:00Z'),(2,'extra',20,'2020-02-02T00:00:00Z'),
		 (3,'one',3,'2020-03-01T00:00:00Z'),(4,'sibling-only',4,'2020-04-01T00:00:00Z'),
		 (5,'target',50,'2020-05-01T00:00:00Z'),(6,'target',60,'2020-06-01T00:00:00Z'),
		 (7,'unrelated',70,'2020-07-01T00:00:00Z')`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func familyTestMetadata(count int64, modified string) model.MatchFolderMetadata {
	return model.MatchFolderMetadata{FilesInside: &count, ModifiedAt: &modified}
}

func familyTestMatch(t *testing.T, db *gorm.DB, itemID int64, folder string) MatchRecord {
	t.Helper()
	var id int64
	if err := db.Table("items_match").Select("rowid").Where("item_id=? AND folder=?", itemID, folder).Order("rowid").Limit(1).Scan(&id).Error; err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatalf("missing item %d folder %q", itemID, folder)
	}
	record, err := NewItemMatchRepository(db).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func assertFamilyTestFolders(t *testing.T, db *gorm.DB, itemIDs []int64, expected map[string]model.MatchFolderMetadata) {
	t.Helper()
	want := familyFolders{}
	for folder, stats := range expected {
		want[MatchFolderKey(folder)] = familyFolder{folder, stats}
	}
	for _, id := range itemIDs {
		got, err := readFamilyFolders(db, id)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("item %d folders = %+v, want %+v", id, got, want)
		}
		var unchanged int64
		if err := db.Table("items").Where("id=? AND updated_at='2000-01-01 00:00:00'", id).Count(&unchanged).Error; err != nil {
			t.Fatal(err)
		}
		if unchanged != 0 {
			t.Fatalf("item %d timestamp was not updated", id)
		}
	}
}

func familyTestSnapshot(t *testing.T, db *gorm.DB) []map[string]any {
	t.Helper()
	var matches, items, references []map[string]any
	for _, query := range []struct {
		table, fields, order string
		out                  *[]map[string]any
	}{
		{"items_match", "rowid AS id,*", "rowid", &matches},
		{"items", "id,updated_at,title", "id", &items},
		{"items_reference", "*", "item_id", &references},
	} {
		if err := db.Table(query.table).Select(query.fields).Order(query.order).Find(query.out).Error; err != nil {
			t.Fatal(err)
		}
	}
	return append(append(matches, items...), references...)
}

func TestFolderEditAndRemovalSynchronizeUltimatePrimary(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	before := familyTestMatch(t, db, 2, "one")
	stats := familyTestMetadata(9, "2026-12-13T10:00:00Z")
	updated, err := NewItemMatchRepository(db).Update(before.ID, 2, "renamed", MatchSnapshot{before.ItemID, before.Folder}, stats)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != before.ID || *updated.Folder != "renamed" {
		t.Fatalf("edited record identity lost: %+v", updated)
	}
	expected := map[string]model.MatchFolderMetadata{"renamed": stats, "extra": familyTestMetadata(20, "2020-02-02T00:00:00Z")}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, expected)
	unrelated := familyTestMatch(t, db, 7, "unrelated")
	if *unrelated.FilesInside != 70 {
		t.Fatal("unrelated family changed")
	}
	grandchild := familyTestMatch(t, db, 3, "extra")
	if err := NewItemMatchRepository(db).Delete(grandchild.ID, MatchSnapshot{grandchild.ItemID, grandchild.Folder}); err != nil {
		t.Fatal(err)
	}
	delete(expected, "extra")
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, expected)
}

func TestFolderMoveSynchronizesBothFamilies(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	record := familyTestMatch(t, db, 2, "one")
	stats := familyTestMetadata(8, "2026-12-13T11:00:00Z")
	updated, err := NewItemMatchRepository(db).Update(record.ID, 6, "moved", MatchSnapshot{record.ItemID, record.Folder}, stats)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != record.ID || *updated.ItemID != 6 {
		t.Fatalf("unexpected moved record: %+v", updated)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{"extra": familyTestMetadata(20, "2020-02-02T00:00:00Z")})
	assertFamilyTestFolders(t, db, []int64{5, 6}, map[string]model.MatchFolderMetadata{"moved": stats, "target": familyTestMetadata(60, "2020-06-01T00:00:00Z")})
	conflictSource := familyTestMatch(t, db, 2, "extra")
	snapshot := familyTestSnapshot(t, db)
	_, err = NewItemMatchRepository(db).Update(conflictSource.ID, 5, "target", MatchSnapshot{conflictSource.ItemID, conflictSource.Folder}, stats)
	if !errors.Is(err, ErrMatchConflict) {
		t.Fatalf("cross-family conflict = %v", err)
	}
	if !reflect.DeepEqual(snapshot, familyTestSnapshot(t, db)) {
		t.Fatal("conflict changed either family")
	}
}

func TestFolderSwitchWithinFamilyMergesCopyAndPreservesIdentity(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	if err := db.Transaction(func(tx *gorm.DB) error { return syncItemFolders(tx, 1) }); err != nil {
		t.Fatal(err)
	}
	record := familyTestMatch(t, db, 3, "one")
	sibling := familyTestMatch(t, db, 4, "one")
	stats := familyTestMetadata(12, "2026-12-13T12:00:00Z")
	updated, err := NewItemMatchRepository(db).Update(record.ID, 2, "one", MatchSnapshot{record.ItemID, record.Folder}, stats)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != record.ID || *updated.ItemID != 2 {
		t.Fatalf("identity changed: %+v", updated)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{"one": stats})
	if after := familyTestMatch(t, db, 4, "one"); after.ID != sibling.ID {
		t.Fatal("unchanged sibling record ID changed")
	}
	var copies int64
	if err := db.Table("items_match").Where("item_id=2 AND folder='one'").Count(&copies).Error; err != nil || copies != 1 {
		t.Fatalf("target copy not merged: %d %v", copies, err)
	}
}

func TestFolderStatisticsRemainUsableOffline(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	record := familyTestMatch(t, db, 2, "one")
	_, err := NewItemMatchRepository(db).Update(record.ID, 2, "one", MatchSnapshot{record.ItemID, record.Folder}, model.MatchFolderMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]model.MatchFolderMetadata{"one": familyTestMetadata(2, "2020-02-01T00:00:00Z"), "extra": familyTestMetadata(20, "2020-02-02T00:00:00Z")}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, expected)
	record = familyTestMatch(t, db, 2, "one")
	_, err = NewItemMatchRepository(db).Update(record.ID, 2, "unknown", MatchSnapshot{record.ItemID, record.Folder}, model.MatchFolderMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	delete(expected, "one")
	expected["unknown"] = model.MatchFolderMetadata{}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, expected)
}

func TestFamilySynchronizationNormalizesLegacyPathsWithoutLosingRecordIDs(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	if err := db.Exec("UPDATE items_match SET folder='one//./nested/' WHERE folder='one'").Error; err != nil {
		t.Fatal(err)
	}
	before := familyTestMatch(t, db, 3, "one//./nested/")
	record := familyTestMatch(t, db, 2, "one//./nested/")
	if _, err := NewItemMatchRepository(db).Update(record.ID, 2, "one/nested", MatchSnapshot{record.ItemID, record.Folder}, model.MatchFolderMetadata{}); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{
		"one/nested": familyTestMetadata(2, "2020-02-01T00:00:00Z"), "extra": familyTestMetadata(20, "2020-02-02T00:00:00Z"),
	})
	if after := familyTestMatch(t, db, 3, "one/nested"); after.ID != before.ID {
		t.Fatal("normalization replaced the retained row")
	}
	if err := db.Exec(`UPDATE items_match SET folder=' one\nested\ ' WHERE item_id=3 AND folder='one/nested'`).Error; err != nil {
		t.Fatal(err)
	}
	selected := []MatchDeleteRecord{}
	for _, value := range []struct {
		id     int64
		folder string
	}{{2, "one/nested"}, {3, ` one\nested\ `}} {
		record := familyTestMatch(t, db, value.id, value.folder)
		selected = append(selected, MatchDeleteRecord{record.ID, MatchSnapshot{record.ItemID, record.Folder}})
	}
	if err := NewItemMatchRepository(db).DeleteBatch(selected); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{"extra": familyTestMetadata(20, "2020-02-02T00:00:00Z")})
}

func TestFolderBatchChecksAllSnapshotsAndCombinesFamilyRemovals(t *testing.T) {
	t.Run("selected copies do not invalidate each other", func(t *testing.T) {
		db := openMatchFamilyTestDB(t)
		if err := db.Transaction(func(tx *gorm.DB) error { return syncItemFolders(tx, 2) }); err != nil {
			t.Fatal(err)
		}
		records := []MatchDeleteRecord{}
		for _, selected := range []struct {
			id     int64
			folder string
		}{{2, "one"}, {3, "one"}, {4, "extra"}} {
			record := familyTestMatch(t, db, selected.id, selected.folder)
			records = append(records, MatchDeleteRecord{record.ID, MatchSnapshot{record.ItemID, record.Folder}})
		}
		before := familyTestSnapshot(t, db)
		stale := append([]MatchDeleteRecord{}, records...)
		wrong := "changed"
		stale[2].Original.Folder = &wrong
		if err := NewItemMatchRepository(db).DeleteBatch(stale); !errors.Is(err, ErrMatchChanged) {
			t.Fatalf("stale batch = %v", err)
		}
		if !reflect.DeepEqual(before, familyTestSnapshot(t, db)) {
			t.Fatal("stale batch changed state")
		}
		if err := NewItemMatchRepository(db).DeleteBatch(records); err != nil {
			t.Fatal(err)
		}
		assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{})
	})
	t.Run("inconsistent sources leave everything intact", func(t *testing.T) {
		db := openMatchFamilyTestDB(t)
		records := []MatchDeleteRecord{}
		for _, id := range []int64{1, 2} {
			record := familyTestMatch(t, db, id, "one")
			records = append(records, MatchDeleteRecord{record.ID, MatchSnapshot{record.ItemID, record.Folder}})
		}
		before := familyTestSnapshot(t, db)
		if err := NewItemMatchRepository(db).DeleteBatch(records); !errors.Is(err, ErrMatchFamilyConflict) {
			t.Fatalf("inconsistent batch = %v", err)
		}
		if !reflect.DeepEqual(before, familyTestSnapshot(t, db)) {
			t.Fatal("inconsistent batch changed state")
		}
	})
}

func TestScanImportSynchronizesFamilyAndCountsRequestedCandidates(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	if err := db.Transaction(func(tx *gorm.DB) error { return syncItemFolders(tx, 2) }); err != nil {
		t.Fatal(err)
	}
	stats := familyTestMetadata(8, "2026-12-13T13:00:00Z")
	result, err := NewItemMatchRepository(db).Import([]MatchPair{
		{ItemID: 2, Folder: "new", Metadata: stats}, {ItemID: 3, Folder: "new", Metadata: stats},
		{ItemID: 3, Folder: "new", Metadata: stats}, {ItemID: 2, Folder: "one", Metadata: stats},
	}, func(MatchPair, MatchItem) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 2 || result.Skipped != 2 {
		t.Fatalf("counts include synchronized copies: %+v", result)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{
		"new": stats, "one": familyTestMetadata(2, "2020-02-01T00:00:00Z"), "extra": familyTestMetadata(20, "2020-02-02T00:00:00Z"),
	})
}

func TestReferenceChangesAdoptPrimaryFoldersAndDetachWithSnapshot(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	references := NewItemReferenceRepository(db)
	if _, err := references.Update(2, 6, 1); err != nil {
		t.Fatal(err)
	}
	target := map[string]model.MatchFolderMetadata{"target": familyTestMetadata(50, "2020-05-01T00:00:00Z")}
	assertFamilyTestFolders(t, db, []int64{2, 3, 5, 6}, target)
	assertFamilyTestFolders(t, db, []int64{1, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
	// An inconsistent child must still inherit its former primary on detach.
	if err := db.Exec("DELETE FROM items_match WHERE item_id=2").Error; err != nil {
		t.Fatal(err)
	}
	if err := references.Delete(2, 6); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2, 3}, target)
	if _, err := references.Create(7, 4); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{1, 4, 7}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
}

func TestReferenceBatchSplitsEveryLevelUsingOriginalPrimary(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	if err := NewItemReferenceRepository(db).DeleteBatch([]ReferenceDeleteRecord{{2, 1}, {3, 2}}); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
	stats := familyTestMetadata(4, "2026-12-13T14:00:00Z")
	if err := NewItemRepository(db).Update("2", model.ItemWrite{MatchFolders: model.MatchFoldersField{Present: true, Values: []string{"independent"}}, MatchFolderStats: map[string]model.MatchFolderMetadata{"independent": stats}}); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2}, map[string]model.MatchFolderMetadata{"independent": stats})
	assertFamilyTestFolders(t, db, []int64{1, 3, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
}

func TestArchiveSaveAppliesExplicitFoldersAfterReferenceChange(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	target := int64(5)
	stats := familyTestMetadata(6, "2026-12-13T15:00:00Z")
	if err := NewItemRepository(db).Update("2", model.ItemWrite{
		ReferenceID:      model.ReferenceField{Present: true, Value: &target},
		MatchFolders:     model.MatchFoldersField{Present: true, Values: []string{"explicit"}},
		MatchFolderStats: map[string]model.MatchFolderMetadata{"explicit": stats},
	}); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2, 3, 5, 6}, map[string]model.MatchFolderMetadata{"explicit": stats})
	assertFamilyTestFolders(t, db, []int64{1, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
	if err := NewItemRepository(db).Update("3", model.ItemWrite{MatchFolders: model.MatchFoldersField{Present: true}}); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2, 3, 5, 6}, map[string]model.MatchFolderMetadata{})
}

func TestFamilyFailuresRollBackOriginalWritesAndReferences(t *testing.T) {
	for _, operation := range []string{"edit", "import", "reference", "archive", "delete"} {
		t.Run(operation, func(t *testing.T) {
			db := openMatchFamilyTestDB(t)
			before := familyTestSnapshot(t, db)
			if err := db.Exec(`CREATE TRIGGER reject_family BEFORE INSERT ON items_match WHEN NEW.item_id=4 BEGIN SELECT RAISE(ABORT,'blocked descendant'); END`).Error; err != nil {
				t.Fatal(err)
			}
			var err error
			switch operation {
			case "edit":
				r := familyTestMatch(t, db, 2, "one")
				_, err = NewItemMatchRepository(db).Update(r.ID, 2, "new", MatchSnapshot{r.ItemID, r.Folder}, familyTestMetadata(4, "2026-01-01T00:00:00Z"))
			case "import":
				_, err = NewItemMatchRepository(db).Import([]MatchPair{{ItemID: 2, Folder: "new"}}, func(MatchPair, MatchItem) bool { return true })
			case "reference":
				_, err = NewItemReferenceRepository(db).Create(7, 1)
			case "archive":
				err = NewItemRepository(db).Update("2", model.ItemWrite{MatchFolders: model.MatchFoldersField{Present: true, Values: []string{"new"}}})
			case "delete":
				r := familyTestMatch(t, db, 2, "one")
				err = NewItemMatchRepository(db).Delete(r.ID, MatchSnapshot{r.ItemID, r.Folder})
			}
			if err == nil {
				t.Fatal("expected descendant write failure")
			}
			if !reflect.DeepEqual(before, familyTestSnapshot(t, db)) {
				t.Fatal("failed synchronization changed matches, timestamps or references")
			}
		})
	}
}

func TestCyclesAreRejectedAndLegacyReferencesCanBeRepaired(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	before := familyTestSnapshot(t, db)
	if _, err := NewItemReferenceRepository(db).Create(1, 3); !errors.Is(err, ErrReferenceCycle) {
		t.Fatalf("cycle create = %v", err)
	}
	if _, err := NewItemReferenceRepository(db).Update(2, 3, 1); !errors.Is(err, ErrReferenceCycle) {
		t.Fatalf("cycle update = %v", err)
	}
	if !reflect.DeepEqual(before, familyTestSnapshot(t, db)) {
		t.Fatal("cycle rejection changed state")
	}
	if err := db.Exec("INSERT INTO items_reference VALUES(1,3),(999,1)").Error; err != nil {
		t.Fatal(err)
	}
	r := familyTestMatch(t, db, 2, "one")
	if err := NewItemMatchRepository(db).Delete(r.ID, MatchSnapshot{r.ItemID, r.Folder}); !errors.Is(err, ErrMatchFamilyInvalid) {
		t.Fatalf("cyclic folder delete = %v", err)
	}
	if err := NewItemReferenceRepository(db).Delete(1, 3); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{1, 2, 3, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
	if err := NewItemReferenceRepository(db).Delete(999, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE items_reference SET reference_id=998 WHERE item_id=2").Error; err != nil {
		t.Fatal(err)
	}
	r = familyTestMatch(t, db, 3, "one")
	if err := NewItemMatchRepository(db).Delete(r.ID, MatchSnapshot{r.ItemID, r.Folder}); !errors.Is(err, ErrMatchFamilyInvalid) {
		t.Fatalf("missing primary delete = %v", err)
	}
	if _, err := NewItemReferenceRepository(db).Update(2, 5, 998); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2, 3, 5, 6}, map[string]model.MatchFolderMetadata{"target": familyTestMetadata(50, "2020-05-01T00:00:00Z")})
}

func TestDeletingPrimaryRetainsFolderSnapshotForDetachedChildren(t *testing.T) {
	db := openMatchFamilyTestDB(t)
	if err := NewItemRepository(db).Delete("1"); err != nil {
		t.Fatal(err)
	}
	assertFamilyTestFolders(t, db, []int64{2, 3, 4}, map[string]model.MatchFolderMetadata{"one": familyTestMetadata(1, "2020-01-01T00:00:00Z")})
}
