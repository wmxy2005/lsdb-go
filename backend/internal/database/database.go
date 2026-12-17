package database

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/model"
)

// sqlitePragmas are applied to every pooled connection via the DSN.
// WAL enables concurrent readers alongside a single writer; busy_timeout
// makes writers wait for the lock instead of failing with "database is
// locked"; the rest trade a little durability/RAM for throughput.
const sqlitePragmas = "_pragma=journal_mode(WAL)" +
	"&_pragma=busy_timeout(5000)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_pragma=cache_size(-65536)" + // 64MB page cache (negative = KiB)
	"&_pragma=temp_store(MEMORY)" +
	"&_pragma=foreign_keys(ON)"

func Open(path string) (*gorm.DB, error) {
	inMemory := isInMemory(path)
	dsn := path
	if !inMemory {
		dsn = withPragmas(path)
	}
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if inMemory {
		// Each new connection to an in-memory DB is a *separate* database,
		// so the pool must stay at a single connection.
		sqlDB.SetMaxOpenConns(1)
		return db, nil
	}
	// WAL allows many concurrent readers; writes still serialize and wait
	// out the lock via busy_timeout.
	n := runtime.NumCPU()
	if n < 4 {
		n = 4
	}
	sqlDB.SetMaxOpenConns(n)
	sqlDB.SetMaxIdleConns(n)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

func withPragmas(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + sqlitePragmas
}

func isInMemory(path string) bool {
	return strings.Contains(path, ":memory:") ||
		strings.Contains(strings.ToLower(path), "mode=memory")
}

// schemaVersion marks the schema/migration state persisted in the SQLite
// database header via PRAGMA user_version. When a database already reports this
// version, Migrate skips AutoMigrate and the FTS/legacy steps. Association column
// checks remain lightweight because the optional match table can be reimported.
//
// IMPORTANT: bump this by 1 whenever the models passed to AutoMigrate, the
// itemsFTSDDL, or ensureLegacyTimestampColumns change — otherwise the new
// migration will be skipped on databases already stamped with the old version.
const schemaVersion = 19

func Migrate(db *gorm.DB) error {
	current, err := userVersion(db)
	if err != nil {
		return err
	}
	if current == schemaVersion {
		// The optional match table may have been reimported by an external tool.
		return normalizeAssociationColumns(db)
	}
	if current >= 12 && current < schemaVersion {
		return migrateAssociationSchema(db)
	}
	if err := ensureLegacyTimestampColumns(db); err != nil {
		return err
	}
	// The visit_stats counter table was dropped in schema v4: aggregated visit
	// statistics are now computed from visit_logs directly.
	if err := db.Exec("DROP TABLE IF EXISTS visit_stats").Error; err != nil {
		return err
	}
	// v5 replaced the two single-column visit_logs indexes with composite ones;
	// AutoMigrate adds the new indexes but never drops the obsolete ones.
	for _, idx := range []string{"idx_visit_logs_user_id", "idx_visit_logs_kind"} {
		if err := db.Exec("DROP INDEX IF EXISTS " + idx).Error; err != nil {
			return err
		}
	}
	// v6 dedupes visit_logs to one row per (user, kind, value, day) under a
	// unique index. Existing rows must gain visited_date and same-day
	// duplicates must be removed BEFORE AutoMigrate creates that index, or
	// index creation fails.
	if err := ensureVisitLogsDailyDedup(db); err != nil {
		return err
	}
	// v11 derives primary status from references instead of storing it on items.
	hasPrimary, err := hasColumn(db, "items", "isPrimary")
	if err != nil {
		return err
	}
	if hasPrimary {
		// Native DROP COLUMN preserves the FTS triggers and existing row IDs.
		if err := db.Exec(`ALTER TABLE items DROP COLUMN "isPrimary"`).Error; err != nil {
			return err
		}
	}
	if err := migrateScheduleResults(db); err != nil {
		return err
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.Item{},
		&model.Role{},
		&model.Itemfavi{},
		&model.Setting{},
		&model.VisitLog{},
		&model.CmdSchedule{},
	); err != nil {
		return err
	}
	if err := MigrateItemsFTS(db); err != nil {
		return err
	}
	return migrateAssociationSchema(db)
}

// migrateItemsReference creates one direct reference per item. v12 upgrades the
// former composite primary key, retaining the same minimum reference ID that
// the item API selected before this uniqueness constraint was introduced.
func migrateItemsReference(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		const columns = `(
			item_id INTEGER NOT NULL PRIMARY KEY REFERENCES items(id),
			reference_id INTEGER NOT NULL REFERENCES items(id)
		)`
		if !tx.Migrator().HasTable("items_reference") {
			if err := tx.Exec("CREATE TABLE items_reference " + columns).Error; err != nil {
				return err
			}
		} else {
			var primaryColumns []string
			if err := tx.Raw(`SELECT name FROM pragma_table_info('items_reference') WHERE pk > 0 ORDER BY pk`).Scan(&primaryColumns).Error; err != nil {
				return err
			}
			if len(primaryColumns) != 1 || primaryColumns[0] != "item_id" {
				if err := tx.Exec("CREATE TABLE items_reference_v13 " + columns).Error; err != nil {
					return err
				}
				if err := tx.Exec(`INSERT INTO items_reference_v13(item_id, reference_id)
					SELECT item_id, MIN(reference_id) FROM items_reference GROUP BY item_id`).Error; err != nil {
					return err
				}
				if err := tx.Exec("DROP TABLE items_reference").Error; err != nil {
					return err
				}
				if err := tx.Exec("ALTER TABLE items_reference_v13 RENAME TO items_reference").Error; err != nil {
					return err
				}
			}
		}
		return tx.Exec(`CREATE INDEX IF NOT EXISTS idx_items_reference_reference_id ON items_reference(reference_id)`).Error
	})
}

// userVersion reads the SQLite PRAGMA user_version (0 on a database that has
// never been stamped). It is stored in the file header, so any pooled
// connection observes the same value.
func userVersion(db *gorm.DB) (int, error) {
	var v int
	err := db.Raw("PRAGMA user_version").Scan(&v).Error
	return v, err
}

// setUserVersion stamps the schema version into the database header. v is an
// internal constant (not user input); PRAGMA does not accept bind parameters,
// so it is interpolated directly.
func setUserVersion(db *gorm.DB, v int) error {
	return db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v)).Error
}

// ensureLegacyTimestampColumns adds created_at/updated_at to tables that predate
// them. The Item/Itemfavi models declare those columns with
// default:(CURRENT_TIMESTAMP); left to AutoMigrate on an existing table, GORM
// emits `ALTER TABLE ... ADD created_at ... DEFAULT (CURRENT_TIMESTAMP)`, which
// SQLite rejects with "Cannot add a column with non-constant default" — ADD
// COLUMN only accepts a constant default. Adding the columns first as plain
// nullable TEXT sidesteps that: AutoMigrate then reconciles the default by
// rebuilding the table via CREATE TABLE (which does allow the expression) once,
// after which the schema matches and no rebuild recurs. Fresh databases skip
// this entirely — the table doesn't exist yet, so CREATE TABLE gives them the
// columns and default directly.
func ensureLegacyTimestampColumns(db *gorm.DB) error {
	// Only tables whose models carry a non-constant timestamp default need this.
	legacy := []struct {
		table string
		cols  []string
	}{
		{"items", []string{"created_at", "updated_at"}},
		{"itemfavi", []string{"created_at", "updated_at"}},
	}
	for _, t := range legacy {
		if !db.Migrator().HasTable(t.table) {
			continue // fresh DB: CREATE TABLE handles it
		}
		for _, col := range t.cols {
			has, err := hasColumn(db, t.table, col)
			if err != nil {
				return err
			}
			if has {
				continue
			}
			// table/col are fixed internal identifiers (not user input), so
			// interpolation here is safe.
			if err := db.Exec("ALTER TABLE " + t.table + " ADD COLUMN " + col + " TEXT").Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// hasColumn reports whether table already has the named column.
func hasColumn(db *gorm.DB, table, col string) (bool, error) {
	var n int64
	err := db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, col).Scan(&n).Error
	return n > 0, err
}

// ensureVisitLogsDailyDedup prepares an existing visit_logs table for the
// (user_id, kind, value, visited_date) unique index introduced in schema v6:
// it adds the visited_date column, backfills it from visited_at, and removes
// same-day duplicates (keeping the newest row of each group). Fresh databases
// skip this — CREATE TABLE builds the final schema directly.
func ensureVisitLogsDailyDedup(db *gorm.DB) error {
	if !db.Migrator().HasTable("visit_logs") {
		return nil
	}
	has, err := hasColumn(db, "visit_logs", "visited_date")
	if err != nil {
		return err
	}
	if !has {
		if err := db.Exec("ALTER TABLE visit_logs ADD COLUMN visited_date TEXT NOT NULL DEFAULT ''").Error; err != nil {
			return err
		}
	}
	if err := db.Exec("UPDATE visit_logs SET visited_date = substr(visited_at, 1, 10) WHERE visited_date = ''").Error; err != nil {
		return err
	}
	return db.Exec(`DELETE FROM visit_logs WHERE id NOT IN (
		SELECT MAX(id) FROM visit_logs GROUP BY user_id, kind, value, visited_date
	)`).Error
}

// itemsFTSDDL builds the trigram FTS5 index over the items text columns plus
// the triggers that keep it in sync. content='items' makes it an external-content
// index (stores the index, not a second copy of the text); the trigram tokenizer
// gives substring matching (including CJK), matching the old LIKE '%term%' search.
var itemsFTSDDL = []string{
	`CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
		name, title, content, extra, tag, tag2, tag3,
		content='items', content_rowid='id', tokenize='trigram'
	)`,
	`CREATE TRIGGER IF NOT EXISTS items_ai AFTER INSERT ON items BEGIN
		INSERT INTO items_fts(rowid, name, title, content, extra, tag, tag2, tag3)
		VALUES (new.id, new.name, new.title, new.content, new.extra, new.tag, new.tag2, new.tag3);
	END`,
	`CREATE TRIGGER IF NOT EXISTS items_ad AFTER DELETE ON items BEGIN
		INSERT INTO items_fts(items_fts, rowid, name, title, content, extra, tag, tag2, tag3)
		VALUES ('delete', old.id, old.name, old.title, old.content, old.extra, old.tag, old.tag2, old.tag3);
	END`,
	`CREATE TRIGGER IF NOT EXISTS items_au AFTER UPDATE ON items BEGIN
		INSERT INTO items_fts(items_fts, rowid, name, title, content, extra, tag, tag2, tag3)
		VALUES ('delete', old.id, old.name, old.title, old.content, old.extra, old.tag, old.tag2, old.tag3);
		INSERT INTO items_fts(rowid, name, title, content, extra, tag, tag2, tag3)
		VALUES (new.id, new.name, new.title, new.content, new.extra, new.tag, new.tag2, new.tag3);
	END`,
}

// MigrateItemsFTS creates the items_fts trigram index and sync triggers, then
// backfills the index once from existing rows. Idempotent: safe to call on every
// startup. The one-time backfill only runs when items exist but the index has no
// documents yet.
func MigrateItemsFTS(db *gorm.DB) error {
	for _, stmt := range itemsFTSDDL {
		if err := db.Exec(stmt).Error; err != nil {
			return err
		}
	}
	itemsExist, err := anyRows(db, "items")
	if err != nil {
		return err
	}
	if !itemsExist {
		return nil
	}
	// Is the index actually populated? A plain "SELECT ... FROM items_fts" reads
	// the external content table, so it reports rows even when the index is empty
	// — useless as a signal. The %_docsize shadow table holds one row per indexed
	// document and is the reliable check (also self-heals an empty index left by
	// an earlier failed/skipped backfill).
	var indexed int64
	if err := db.Raw("SELECT count(*) FROM items_fts_docsize").Scan(&indexed).Error; err != nil {
		return err
	}
	if indexed > 0 {
		return nil // already populated; triggers keep it in sync from here
	}
	// Backfill existing rows exactly the way the AFTER INSERT trigger does.
	// NOTE: do NOT use FTS5 'rebuild' — with this driver's external-content
	// tables it inserts rows but indexes no terms, so MATCH finds nothing.
	return db.Exec(`INSERT INTO items_fts(rowid, name, title, content, extra, tag, tag2, tag3)
		SELECT id, name, title, content, extra, tag, tag2, tag3 FROM items`).Error
}

// anyRows cheaply reports whether table holds at least one row. table is a fixed
// internal identifier (not user input), so interpolation here is safe.
func anyRows(db *gorm.DB, table string) (bool, error) {
	var n int64
	err := db.Raw("SELECT count(*) FROM (SELECT 1 FROM " + table + " LIMIT 1)").Scan(&n).Error
	return n > 0, err
}
