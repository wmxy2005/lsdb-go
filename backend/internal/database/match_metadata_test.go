package database

import (
	"testing"
)

func TestMatchMetadataMigrationPreservesRows(t *testing.T) {
	for _, version := range []int{14, schemaVersion} {
		db := openReferenceTestDB(t)
		for _, stmt := range []string{
			`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER)`,
			`CREATE INDEX custom_match_folder ON items_match(folder)`,
			`INSERT INTO items_match(rowid,item_id,folder,files_inside) VALUES (10,1,'duplicate',7),(20,1,'duplicate',9),(30,999,'orphan',NULL)`,
		} {
			if err := db.Exec(stmt).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := setUserVersion(db, version); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
		}
		var count int64
		if err := db.Raw(`SELECT count(*) FROM items_match WHERE folder_modified_at IS NULL AND ((rowid=10 AND item_id=1 AND folder='duplicate' AND files_inside=7) OR (rowid=20 AND item_id=1 AND folder='duplicate' AND files_inside=9) OR (rowid=30 AND item_id=999 AND files_inside IS NULL))`).Scan(&count).Error; err != nil || count != 3 {
			t.Fatalf("migration lost row metadata: %d %v", count, err)
		}
		if !db.Migrator().HasIndex("items_match", "custom_match_folder") {
			t.Fatal("custom index lost")
		}
		if err := db.Exec(`UPDATE items_match SET folder_modified_at='2025-01-02T03:04:05Z' WHERE rowid=10`).Error; err != nil {
			t.Fatal(err)
		}
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
		var timestamp string
		if err := db.Raw(`SELECT folder_modified_at FROM items_match WHERE rowid=10`).Scan(&timestamp).Error; err != nil || timestamp != "2025-01-02T03:04:05Z" {
			t.Fatalf("timestamp changed: %q %v", timestamp, err)
		}
	}
}

func TestReimportedMatchTableAddsUnknownMetadata(t *testing.T) {
	db := openReferenceTestDB(t)
	for _, stmt := range []string{`CREATE TABLE items_match(itemId INTEGER,folder TEXT)`, `INSERT INTO items_match VALUES (1,'imported')`} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Raw(`SELECT count(*) FROM items_match WHERE item_id=1 AND folder='imported' AND files_inside IS NULL AND folder_modified_at IS NULL`).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("unexpected imported metadata: %d %v", count, err)
	}
}
