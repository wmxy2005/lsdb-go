package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func TestMigrateCreatesAllTablesOnEmptyDB(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	m := db.Migrator()
	for _, table := range []string{"user", "items", "role", "itemfavi", "items_reference"} {
		if !m.HasTable(table) {
			t.Fatalf("expected table %q to exist", table)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateCreatesItemfaviUniqueIndex(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasIndex(&model.Itemfavi{}, "idx_itemfavi_user_item") {
		t.Fatal("expected idx_itemfavi_user_item unique index on itemfavi")
	}
}

func TestMigrateCreatesTimestampColumnDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "defaults.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	assertTimestampDefault(t, db, "items", "created_at")
	assertTimestampDefault(t, db, "items", "updated_at")
	assertTimestampDefault(t, db, "itemfavi", "created_at")
	assertTimestampDefault(t, db, "itemfavi", "updated_at")

	if err := db.Exec(`INSERT INTO items(id,name,title,content,tag,tag2,tag3)
		VALUES (1,'name','title','content','','','')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO itemfavi(user_id,item_id,expired) VALUES (1,1,0)`).Error; err != nil {
		t.Fatal(err)
	}

	assertTimestampGenerated(t, db, "items", "created_at", "id = 1")
	assertTimestampGenerated(t, db, "items", "updated_at", "id = 1")
	assertTimestampGenerated(t, db, "itemfavi", "created_at", "user_id = 1 AND item_id = 1")
	assertTimestampGenerated(t, db, "itemfavi", "updated_at", "user_id = 1 AND item_id = 1")
}

func TestMigrateDerivesIsPrimaryFromReferences(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"isPrimary", "is_primary", "primaryId", "primary_id"} {
		if db.Migrator().HasColumn("items", column) {
			t.Fatalf("computed field %s must not be persisted as an items column", column)
		}
	}
	if err := db.Exec(`INSERT INTO items(id, name) VALUES (1, 'default')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO items(id, name) VALUES (2, 'secondary')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO items_reference(item_id, reference_id) VALUES (1, 2)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewItemRepository(db)
	for id, want := range map[string]int64{"1": 0, "2": 1} {
		item, err := repo.Get(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if item.IsPrimary != want {
			t.Fatalf("item %s isPrimary = %v, want %v", id, item.IsPrimary, want)
		}
		if item.PrimaryID != 2 {
			t.Fatalf("item %s primaryId = %d, want 2", id, item.PrimaryID)
		}
	}
}

func assertTimestampDefault(t *testing.T, db *gorm.DB, table string, column string) {
	t.Helper()
	var defaultValue sql.NullString
	if err := db.Raw(`SELECT dflt_value FROM pragma_table_info(?) WHERE name = ?`, table, column).
		Scan(&defaultValue).Error; err != nil {
		t.Fatal(err)
	}
	if !defaultValue.Valid || !strings.Contains(strings.ToUpper(defaultValue.String), "CURRENT_TIMESTAMP") {
		t.Fatalf("%s.%s default = %q, want CURRENT_TIMESTAMP", table, column, defaultValue.String)
	}
	if strings.Contains(defaultValue.String, `"`) {
		t.Fatalf("%s.%s default = %q, want unquoted CURRENT_TIMESTAMP expression", table, column, defaultValue.String)
	}
}

func TestMigrateDropsLegacyPrimaryColumnAndPreservesReferencesAndFTS(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`ALTER TABLE items ADD COLUMN isPrimary BOOLEAN DEFAULT 1`,
		`INSERT INTO items(id,name,isPrimary) VALUES (1,'legacy primary',0),(2,'legacy reference',1)`,
		`INSERT INTO items_reference(item_id,reference_id) VALUES (1,2)`,
		`PRAGMA user_version = 10`,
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
	if db.Migrator().HasColumn("items", "isPrimary") {
		t.Fatal("legacy isPrimary column was not removed")
	}
	repo := repository.NewItemRepository(db)
	for id, want := range map[string]int64{"1": 0, "2": 1} {
		item, err := repo.Get(id, 0)
		if err != nil || item.IsPrimary != want || item.PrimaryID != 2 {
			t.Fatalf("item %s: isPrimary=%d primaryId=%d, err=%v, want %d/2", id, item.IsPrimary, item.PrimaryID, err, want)
		}
	}
	for _, stmt := range []string{
		`UPDATE items SET name='updated searchable' WHERE id=1`,
		`INSERT INTO items(id,name) VALUES (3,'inserted searchable')`,
		`DELETE FROM items WHERE id=3`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	res, err := repo.List(model.ItemQuery{Keyword: []string{"searchable"}, Page: 1, PageSize: 20})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != 1 {
		t.Fatalf("FTS after migration: result=%+v err=%v", res, err)
	}
}

func assertTimestampGenerated(t *testing.T, db *gorm.DB, table string, column string, where string) {
	t.Helper()
	var timestamp sql.NullString
	if err := db.Raw("SELECT " + column + " FROM " + table + " WHERE " + where).Scan(&timestamp).Error; err != nil {
		t.Fatal(err)
	}
	if !timestamp.Valid || timestamp.String == "" || strings.EqualFold(timestamp.String, "CURRENT_TIMESTAMP") {
		t.Fatalf("%s.%s generated timestamp = %q, want actual timestamp", table, column, timestamp.String)
	}
}

// TestMigrateAddsTimestampColumnsToLegacyTables guards the startup path against a
// database created before items/itemfavi had created_at/updated_at. AutoMigrate
// alone emits `ALTER TABLE ... ADD created_at ... DEFAULT (CURRENT_TIMESTAMP)`,
// which SQLite rejects ("Cannot add a column with non-constant default").
// ensureLegacyTimestampColumns must add the columns first as plain TEXT so the
// migration succeeds; AutoMigrate then rebuilds the table to attach the default,
// preserving existing rows. The DDL below mirrors the real production schema
// (quoted identifiers, one column per line) as emitted by an older GORM.
func TestMigrateAddsTimestampColumnsToLegacyTables(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()

	// Legacy items: only id..type, no timestamp columns (matches an old test.db).
	stmts := []string{
		`CREATE TABLE "items" (
  "id" INTEGER,
  "base" TEXT,
  "category" TEXT,
  "subcategory" TEXT,
  "name" TEXT,
  "title" TEXT,
  "date" TEXT,
  "thumbnail" TEXT,
  "roll" TEXT,
  "trailer" TEXT,
  "tag" TEXT,
  "tag2" TEXT,
  "tag3" TEXT,
  "extra" TEXT,
  "content" TEXT,
  "images" TEXT,
  "type" integer,
  PRIMARY KEY ("id")
)`,
		`INSERT INTO items(id,name,title,content,tag,tag2,tag3) VALUES (7,'n','t','c','','','')`,
		`CREATE TABLE "itemfavi" (
  "id" integer PRIMARY KEY AUTOINCREMENT,
  "user_id" integer,
  "item_id" integer,
  "expired" integer
)`,
		`INSERT INTO itemfavi(user_id,item_id,expired) VALUES (1,7,0)`,
	}
	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Regression: used to fail with "Cannot add a column with non-constant default".
	if err := setUserVersion(db, 9); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate over legacy schema: %v", err)
	}

	// items converges fully: columns present with the CURRENT_TIMESTAMP default.
	assertTimestampDefault(t, db, "items", "created_at")
	assertTimestampDefault(t, db, "items", "updated_at")
	// itemfavi at minimum gains the columns (the app writes both from Go).
	for _, col := range []string{"created_at", "updated_at"} {
		has, err := hasColumn(db, "itemfavi", col)
		if err != nil {
			t.Fatal(err)
		}
		if !has {
			t.Fatalf("expected itemfavi.%s to exist after migration", col)
		}
	}
	if !db.Migrator().HasIndex(&model.Itemfavi{}, "idx_itemfavi_user_item") {
		t.Fatal("expected itemfavi unique index after migrating a legacy table")
	}

	// The rebuild that attaches the default must preserve existing row data.
	var name string
	if err := db.Raw("SELECT name FROM items WHERE id = 7").Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if name != "n" {
		t.Fatalf("legacy item row lost after migration: name = %q", name)
	}
	item, err := repository.NewItemRepository(db).Get("7", 0)
	if err != nil {
		t.Fatal(err)
	}
	if item.IsPrimary != 1 {
		t.Fatalf("legacy item isPrimary = %d, want 1", item.IsPrimary)
	}
	if version, err := userVersion(db); err != nil || version != schemaVersion {
		t.Fatalf("schema version = %d, err = %v, want %d", version, err, schemaVersion)
	}
}

func TestOpenEnablesWAL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wal.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()

	var mode string
	if err := db.Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

func TestMigrateCreatesItemFilterIndexes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "idx.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	m := db.Migrator()
	for _, field := range []string{"Base", "Category", "Subcategory", "Date", "Type"} {
		if !m.HasIndex(&model.Item{}, field) {
			t.Fatalf("expected an index covering items.%s", field)
		}
	}
}

func TestMigrateThenSeedRoleQuery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO role(id,date,title,name,images,remark,base)
		VALUES(1,NULL,'4k=stream',';4k;stream;','4k@4k.jpg;stream@stream.jpg','remark','role')`).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewRoleRepository(db)
	roles, err := repo.ListForTagNames([]string{"4k"})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 1 {
		t.Fatalf("expected 1 role, got %d", len(roles))
	}
}

// TestMigrateItemsFTSBackfillsPreexistingRows guards the production path: an
// items table that already holds rows BEFORE the FTS index is created. The index
// must be backfilled so keyword/tag MATCH finds those rows. (Regression: the
// backfill used to be gated on a SELECT against the external-content FTS table,
// which always reported rows and so skipped the backfill, leaving MATCH empty.)
func TestMigrateItemsFTSBackfillsPreexistingRows(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(filepath.Join(dir, "backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sqlDB, _ := db.DB()
		sqlDB.Close()
	}()

	// Mirror the real schema: id is a table-constraint primary key, table made
	// outside GORM, and rows exist before any FTS objects.
	if err := db.Exec(`CREATE TABLE items (
		id INTEGER, base TEXT, category TEXT, subcategory TEXT, name TEXT,
		created_at TEXT, updated_at TEXT, title TEXT, date TEXT, thumbnail TEXT,
		roll TEXT, trailer TEXT, tag TEXT, tag2 TEXT, tag3 TEXT, extra TEXT,
		content TEXT, images TEXT, type INTEGER, favi INTEGER,
		PRIMARY KEY(id))`).Error; err != nil {
		t.Fatal(err)
	}
	seed := []string{
		`INSERT INTO items(id,name,title,content,tag,tag2,tag3) VALUES (1,'n','Hello World','body text',';alpha;beta;','','')`,
		`INSERT INTO items(id,name,title,content,tag,tag2,tag3) VALUES (2,'n','蓝色天空','晴朗的天空',';风景;','','')`,
	}
	for _, s := range seed {
		if err := db.Exec(s).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := MigrateItemsFTS(db); err != nil {
		t.Fatal(err)
	}

	match := func(q string) int64 {
		var n int64
		if err := db.Raw(`SELECT count(*) FROM items WHERE id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)`, q).Scan(&n).Error; err != nil {
			t.Fatalf("match %q: %v", q, err)
		}
		return n
	}
	if got := match(`"World"`); got != 1 {
		t.Errorf(`keyword "World" not backfilled: got %d want 1`, got)
	}
	if got := match(`"蓝色天"`); got != 1 {
		t.Errorf("cjk keyword not backfilled: got %d want 1", got)
	}
	if got := match(`{tag tag2 tag3} : ";alpha;"`); got != 1 {
		t.Errorf("tag not backfilled: got %d want 1", got)
	}

	// Idempotent: a second migration must neither wipe nor duplicate the index.
	if err := MigrateItemsFTS(db); err != nil {
		t.Fatal(err)
	}
	if got := match(`"World"`); got != 1 {
		t.Errorf("after second migrate: got %d want 1", got)
	}
}
