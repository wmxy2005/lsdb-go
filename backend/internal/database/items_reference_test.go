package database

import (
	"slices"
	"testing"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/repository"
)

func openReferenceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO items(id,name) VALUES (1,'first'),(2,'primary'),(3,'third'),(4,'fourth')`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func assertReferencePrimaryKey(t *testing.T, db *gorm.DB) {
	t.Helper()
	var columns []string
	if err := db.Raw(`SELECT name FROM pragma_table_info('items_reference') WHERE pk > 0 ORDER BY pk`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(columns, []string{"item_id"}) {
		t.Fatalf("items_reference primary key = %v, want [item_id]", columns)
	}
	if !db.Migrator().HasIndex("items_reference", "idx_items_reference_reference_id") {
		t.Fatal("reference_id index is missing")
	}
	var foreignKeys []string
	if err := db.Raw(`SELECT "from" FROM pragma_foreign_key_list('items_reference') WHERE "table" = 'items' AND "to" = 'id' ORDER BY "from"`).Scan(&foreignKeys).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(foreignKeys, []string{"item_id", "reference_id"}) {
		t.Fatalf("items_reference foreign keys = %v, want both endpoints referencing items.id", foreignKeys)
	}
}

func TestMigrateCreatesItemsReferenceWithUniqueItemPrimaryKey(t *testing.T) {
	db := openReferenceTestDB(t)
	assertReferencePrimaryKey(t, db)
	if err := db.Exec(`INSERT INTO items_reference(item_id,reference_id) VALUES (1,2),(3,2)`).Error; err != nil {
		t.Fatalf("different items must be able to share a reference: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO items_reference(item_id,reference_id) VALUES (1,4)`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES (999,2)`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES (4,999)`,
	} {
		if err := db.Exec(stmt).Error; err == nil {
			t.Fatalf("expected primary-key or foreign-key violation: %s", stmt)
		}
	}
	if err := db.Exec(`UPDATE items_reference SET reference_id=4 WHERE item_id=1`).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	item, err := repository.NewItemRepository(db).Get("1", 0)
	if err != nil || item.IsPrimary != 0 || item.PrimaryID != 4 {
		t.Fatalf("updated reference after repeated migration: item=%+v err=%v", item, err)
	}
}

func TestMigrateUpgradesLegacyItemsReferenceAndKeepsMinimumReference(t *testing.T) {
	for _, legacyKey := range []string{", PRIMARY KEY(item_id,reference_id)", ""} {
		t.Run(legacyKey, func(t *testing.T) {
			db := openReferenceTestDB(t)
			for _, stmt := range []string{
				`DROP TABLE items_reference`,
				`CREATE TABLE items_reference (
					item_id INTEGER NOT NULL REFERENCES items(id),
					reference_id INTEGER NOT NULL REFERENCES items(id)` + legacyKey + `)`,
				`CREATE INDEX idx_items_reference_reference_id ON items_reference(reference_id)`,
				`INSERT INTO items_reference VALUES (1,4),(1,2),(2,2),(3,2)`,
				`PRAGMA user_version = 11`,
			} {
				if err := db.Exec(stmt).Error; err != nil {
					t.Fatal(err)
				}
			}
			repo := repository.NewItemRepository(db)
			before, err := repo.Get("1", 0)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := Migrate(db); err != nil {
					t.Fatal(err)
				}
			}
			assertReferencePrimaryKey(t, db)
			var links []struct {
				ItemID      int64 `gorm:"column:item_id"`
				ReferenceID int64 `gorm:"column:reference_id"`
			}
			if err := db.Raw(`SELECT item_id,reference_id FROM items_reference ORDER BY item_id`).Scan(&links).Error; err != nil {
				t.Fatal(err)
			}
			if len(links) != 3 {
				t.Fatalf("migrated links=%v, want 3 unique item_ids", links)
			}
			for i, link := range links {
				if link.ItemID != int64(i+1) || link.ReferenceID != 2 {
					t.Fatalf("migrated links=%v, want [(1,2),(2,2),(3,2)]", links)
				}
			}
			after, err := repo.Get("1", 0)
			if err != nil || after.IsPrimary != before.IsPrimary || after.PrimaryID != before.PrimaryID {
				t.Fatalf("API behavior changed during migration: before=%+v after=%+v err=%v", before, after, err)
			}
			if err := db.Exec(`INSERT INTO items_reference VALUES (1,4)`).Error; err == nil {
				t.Fatal("migrated table accepted a duplicate item_id")
			}
			if version, err := userVersion(db); err != nil || version != schemaVersion {
				t.Fatalf("schema version=%d err=%v, want %d", version, err, schemaVersion)
			}
		})
	}
}

func TestItemsReferenceMigrationFailureRollsBack(t *testing.T) {
	db := openReferenceTestDB(t)
	for _, stmt := range []string{
		`DROP TABLE items_reference`,
		`CREATE TABLE items_reference (item_id INTEGER NOT NULL, reference_id INTEGER NOT NULL, PRIMARY KEY(item_id,reference_id))`,
		`CREATE INDEX idx_items_reference_reference_id ON items_reference(reference_id)`,
		`INSERT INTO items_reference VALUES (1,999),(3,2)`,
		`PRAGMA user_version = 11`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err == nil {
		t.Fatal("expected invalid reference to fail migration")
	}
	var columns []string
	if err := db.Raw(`SELECT name FROM pragma_table_info('items_reference') WHERE pk > 0 ORDER BY pk`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(columns, []string{"item_id", "reference_id"}) {
		t.Fatalf("failed migration changed the original primary key: %v", columns)
	}
	var count int64
	if err := db.Raw(`SELECT COUNT(*) FROM items_reference WHERE (item_id=1 AND reference_id=999) OR (item_id=3 AND reference_id=2)`).Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("failed migration changed the original links: count=%d err=%v", count, err)
	}
	if db.Migrator().HasTable("items_reference_v13") {
		t.Fatal("failed migration left a temporary table")
	}
	if !db.Migrator().HasIndex("items_reference", "idx_items_reference_reference_id") {
		t.Fatal("failed migration removed the original index")
	}
	if version, err := userVersion(db); err != nil || version != 11 {
		t.Fatalf("failed migration advanced schema version: version=%d err=%v", version, err)
	}
}
