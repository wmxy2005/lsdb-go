package database

import (
	"fmt"

	"gorm.io/gorm"
)

func migrateAssociationSchema(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := migrateScheduleResults(tx); err != nil {
			return err
		}
		if err := normalizeAssociationColumns(tx); err != nil {
			return err
		}
		if err := migrateItemsReference(tx); err != nil {
			return err
		}
		return setUserVersion(tx, schemaVersion)
	})
}

// Native column renames and removal of obsolete match flags preserve rows,
// retained field values, foreign keys, and unrelated index expressions.
// No rows from the externally populated match table are deduplicated.
func normalizeAssociationColumns(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		type rename struct{ table, old, new string }
		var pending []rename
		for _, column := range []rename{
			{"items_match", "itemId", "item_id"},
			{"items_reference", "itemId", "item_id"},
			{"items_reference", "referenceId", "reference_id"},
		} {
			old, err := hasColumn(tx, column.table, column.old)
			if err != nil {
				return err
			}
			new, err := hasColumn(tx, column.table, column.new)
			if err != nil {
				return err
			}
			if old && new {
				return fmt.Errorf("%s contains both %s and %s; cannot safely rename", column.table, column.old, column.new)
			}
			if old {
				pending = append(pending, column)
			}
		}
		for _, column := range pending {
			if err := tx.Exec(fmt.Sprintf(`ALTER TABLE "%s" RENAME COLUMN "%s" TO "%s"`, column.table, column.old, column.new)).Error; err != nil {
				return err
			}
		}
		for _, column := range []string{"is_primary", "isPrimary"} {
			exists, err := hasColumn(tx, "items_match", column)
			if err != nil {
				return err
			}
			if exists {
				if err := tx.Exec(fmt.Sprintf(`ALTER TABLE items_match DROP COLUMN "%s"`, column)).Error; err != nil {
					return err
				}
			}
		}
		if tx.Migrator().HasTable("items_match") {
			for _, column := range []struct{ name, ddl string }{
				{"files_inside", "INTEGER"},
				{"folder_modified_at", "TEXT"},
			} {
				exists, err := hasColumn(tx, "items_match", column.name)
				if err != nil {
					return err
				}
				if !exists {
					if err := tx.Exec("ALTER TABLE items_match ADD COLUMN " + column.name + " " + column.ddl).Error; err != nil {
						return err
					}
				}
			}
		}
		for _, index := range []struct{ table, column, old, new string }{
			{"items_match", "item_id", "idx_folder_match_itemId", "idx_items_match_item_id"},
			{"items_reference", "reference_id", "idx_items_reference_referenceId", "idx_items_reference_reference_id"},
		} {
			if !tx.Migrator().HasTable(index.table) {
				continue
			}
			var owner string
			if err := tx.Raw(`SELECT tbl_name FROM sqlite_master WHERE type='index' AND name=?`, index.old).Scan(&owner).Error; err != nil {
				return err
			}
			if owner != "" && owner != index.table {
				return fmt.Errorf("index %s belongs to another table", index.old)
			}
			var unique int
			if err := tx.Raw(`SELECT "unique" FROM pragma_index_list(?) WHERE name=?`, index.table, index.new).Scan(&unique).Error; err != nil {
				return err
			}
			var columns []string
			if err := tx.Raw(`SELECT name FROM pragma_index_info(?) ORDER BY seqno`, index.new).Scan(&columns).Error; err != nil {
				return err
			}
			if unique != 0 || len(columns) > 0 && (len(columns) != 1 || columns[0] != index.column) {
				return fmt.Errorf("unexpected index definition: %s", index.new)
			}
			if err := tx.Exec(fmt.Sprintf(`DROP INDEX IF EXISTS "%s"`, index.old)).Error; err != nil {
				return err
			}
			if err := tx.Exec(fmt.Sprintf(`CREATE INDEX IF NOT EXISTS "%s" ON "%s"("%s")`, index.new, index.table, index.column)).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
