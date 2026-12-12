package database

import (
	"strings"
	"testing"
)

func TestV14RenamesLegacyAssociationColumnsAndPreservesRows(t *testing.T) {
	db := openReferenceTestDB(t)
	for _, stmt := range []string{
		`DROP TABLE items_reference`,
		`CREATE TABLE items_reference(itemId INTEGER PRIMARY KEY REFERENCES items(id),referenceId INTEGER NOT NULL REFERENCES items(id))`,
		`CREATE INDEX idx_items_reference_referenceId ON items_reference(referenceId)`,
		`INSERT INTO items_reference VALUES(1,2),(3,2)`,
		`CREATE TABLE items_match(itemId INTEGER,folder TEXT,files_inside INTEGER,isPrimary INTEGER)`,
		`CREATE INDEX idx_folder_match_itemId ON items_match(itemId)`,
		`INSERT INTO items_match VALUES(1,'first',3,1),(1,'second',0,0),(999,'orphan',1,1)`,
		`PRAGMA user_version=12`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	assertReferencePrimaryKey(t, db)
	var count int64
	if err := db.Raw(`SELECT count(*) FROM items_match WHERE (item_id=1 AND folder='first' AND files_inside=3) OR (item_id=1 AND folder='second' AND files_inside=0) OR (item_id=999 AND folder='orphan' AND files_inside=1)`).Scan(&count).Error; err != nil || count != 3 {
		t.Fatalf("match rows changed: count=%d err=%v", count, err)
	}
	if err := db.Raw(`SELECT count(*) FROM items_reference WHERE reference_id=2`).Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("shared reference changed: count=%d err=%v", count, err)
	}
	if db.Migrator().HasIndex("items_match", "idx_folder_match_itemId") || !db.Migrator().HasIndex("items_match", "idx_items_match_item_id") {
		t.Fatal("match index was not normalized")
	}
	for _, column := range []string{"isPrimary", "is_primary"} {
		if exists, err := hasColumn(db, "items_match", column); err != nil || exists {
			t.Fatalf("obsolete match flag %s remains: exists=%v err=%v", column, exists, err)
		}
	}
	if version, err := userVersion(db); err != nil || version != schemaVersion {
		t.Fatalf("version=%d err=%v", version, err)
	}
}

func TestV14ColumnConflictRollsBackBothTablesAndVersion(t *testing.T) {
	db := openReferenceTestDB(t)
	for _, stmt := range []string{
		`DROP TABLE items_reference`,
		`CREATE TABLE items_reference(itemId INTEGER PRIMARY KEY REFERENCES items(id),referenceId INTEGER REFERENCES items(id))`,
		`INSERT INTO items_reference VALUES(1,2)`,
		`CREATE TABLE items_match(itemId INTEGER,item_id INTEGER,isPrimary INTEGER)`,
		`INSERT INTO items_match VALUES(1,3,1)`,
		`PRAGMA user_version=12`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err == nil || !strings.Contains(err.Error(), "contains both") {
		t.Fatalf("expected column conflict, got %v", err)
	}
	if exists, err := hasColumn(db, "items_reference", "itemId"); err != nil || !exists {
		t.Fatal("reference table changed after failure")
	}
	if version, err := userVersion(db); err != nil || version != 12 {
		t.Fatalf("version changed after failure: %d %v", version, err)
	}
}

func TestCurrentSchemaNormalizesReimportedMatchTable(t *testing.T) {
	db := openReferenceTestDB(t)
	if db.Migrator().HasTable("items_match") {
		t.Fatal("fresh database should not create an external match table")
	}
	if err := db.Exec(`CREATE TABLE items_match(itemId INTEGER,folder TEXT,isPrimary INTEGER)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO items_match VALUES(1,'imported',1)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Raw(`SELECT count(*) FROM items_match WHERE item_id=1 AND folder='imported'`).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("reimport failed: %d %v", count, err)
	}
}

func TestV14DropsMatchFlagsOnV13AndCurrentSchemas(t *testing.T) {
	for _, version := range []int{13, schemaVersion} {
		db := openReferenceTestDB(t)
		for _, stmt := range []string{
			`CREATE TABLE items_match(item_id INTEGER,folder TEXT,files_inside INTEGER,is_primary INTEGER,isPrimary INTEGER)`,
			`CREATE INDEX idx_items_match_item_id ON items_match(item_id)`,
			`INSERT INTO items_match VALUES(1,'duplicate',3,1,0),(1,'duplicate',7,0,1),(999,'orphan',NULL,0,0)`,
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
		for _, column := range []string{"isPrimary", "is_primary"} {
			if exists, err := hasColumn(db, "items_match", column); err != nil || exists {
				t.Fatalf("version %d: obsolete %s exists=%v err=%v", version, column, exists, err)
			}
		}
		var count int64
		if err := db.Raw(`SELECT count(*) FROM items_match WHERE (item_id=1 AND folder='duplicate' AND files_inside IN (3,7)) OR (item_id=999 AND folder='orphan' AND files_inside IS NULL)`).Scan(&count).Error; err != nil || count != 3 {
			t.Fatalf("version %d: rows changed, count=%d err=%v", version, count, err)
		}
		if !db.Migrator().HasIndex("items_match", "idx_items_match_item_id") {
			t.Fatal("item index was removed")
		}
	}
}

func TestV14FailedDropRollsBackRenamesAndVersion(t *testing.T) {
	db := openReferenceTestDB(t)
	for _, stmt := range []string{
		`CREATE TABLE items_match(itemId INTEGER,folder TEXT,is_primary INTEGER)`,
		`CREATE INDEX match_flag_index ON items_match(is_primary)`,
		`INSERT INTO items_match VALUES (1,'folder',1)`,
		`PRAGMA user_version=13`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err == nil {
		t.Fatal("expected indexed column drop to fail")
	}
	if exists, err := hasColumn(db, "items_match", "itemId"); err != nil || !exists {
		t.Fatal("rename was not rolled back")
	}
	if version, err := userVersion(db); err != nil || version != 13 {
		t.Fatalf("version changed: %d err=%v", version, err)
	}
}
