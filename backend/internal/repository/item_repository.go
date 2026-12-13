package repository

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"lsdb-go/backend/internal/model"
)

type ItemRepository struct{ db *gorm.DB }

var ErrReferenceItemNotFound = errors.New("reference item not found")
var ErrReferenceSelfTarget = errors.New("cannot reference the current item")

func NewItemRepository(db *gorm.DB) *ItemRepository { return &ItemRepository{db: db} }

func (r *ItemRepository) List(q model.ItemQuery) (model.ItemListResult, error) {
	matchExpression := r.matchExpression()
	primaryExpression, primaryIDExpression := r.primaryExpressions()
	tx := r.db.Table("items AS a").
		Joins("LEFT JOIN itemfavi AS b ON a.id = b.item_id AND b.user_id = ? AND b.expired = 0", q.UserID).
		Where("a.id > 0")
	tx = applyFilters(r.db, tx, q)
	if q.Favi {
		tx = tx.Where("b.id IS NOT NULL")
	}
	if q.Matched {
		tx = tx.Where(matchExpression + " = 1")
	}
	if q.Primary {
		tx = tx.Where(primaryExpression + " = 1")
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return model.ItemListResult{}, err
	}

	offset := (q.Page - 1) * q.PageSize
	var items []model.Item
	err := tx.Select(itemSelect(matchExpression, primaryExpression, primaryIDExpression)).
		Order(sortClause(q.Sort, q.Favi)).
		Limit(q.PageSize).
		Offset(offset).
		Scan(&items).Error
	if err != nil {
		return model.ItemListResult{}, err
	}
	return model.ItemListResult{Items: items, Total: total}, nil
}

func (r *ItemRepository) Get(id string, userID int64) (model.Item, error) {
	primaryExpression, primaryIDExpression := r.primaryExpressions()
	var item model.Item
	err := r.db.Table("items AS a").
		Joins("LEFT JOIN itemfavi AS b ON a.id = b.item_id AND b.user_id = ? AND b.expired = 0", userID).
		Select(itemSelect(r.matchExpression(), primaryExpression, primaryIDExpression)).
		Where("a.id = ?", id).
		Scan(&item).Error
	if err != nil {
		return model.Item{}, err
	}
	if item.ID == 0 {
		return model.Item{}, gorm.ErrRecordNotFound
	}
	return item, nil
}

func (r *ItemRepository) matchExpression() string {
	// Older and fresh databases may not have the externally populated match table.
	if r.db.Migrator().HasTable("items_match") {
		return "EXISTS (SELECT 1 FROM items_match AS m WHERE m.item_id = a.id)"
	}
	return "0"
}

// MatchFolders returns all folders associated with this item, including secondary
// matches. The externally populated table is optional on new databases.
func (r *ItemRepository) MatchFolders(itemID int64) ([]string, error) {
	folders := []string{}
	if !r.db.Migrator().HasTable("items_match") {
		return folders, nil
	}
	err := r.db.Table("items_match").Where("item_id = ?", itemID).
		Where("EXISTS (SELECT 1 FROM items WHERE items.id = items_match.item_id)").
		Distinct("folder").Order("folder").Pluck("folder", &folders).Error
	return folders, err
}

func (r *ItemRepository) primaryExpressions() (string, string) {
	if r.db.Migrator().HasTable("items_reference") {
		return "NOT EXISTS (SELECT 1 FROM items_reference AS ref WHERE ref.item_id = a.id)",
			"COALESCE((SELECT MIN(ref.reference_id) FROM items_reference AS ref WHERE ref.item_id = a.id), a.id)"
	}
	return "1", "a.id"
}

func itemSelect(matchExpression, primaryExpression, primaryIDExpression string) string {
	return "a.*, b.id AS favi, " + matchExpression + " AS is_matched, " + primaryExpression + " AS is_primary, " + primaryIDExpression + " AS primary_id"
}

func (r *ItemRepository) Create(req model.ItemWrite) (int64, error) {
	matchFolders, err := req.MatchFolders.Normalize()
	if err != nil {
		return 0, err
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	fields := map[string]any{
		"base":        derefStr(req.Base),
		"category":    derefStr(req.Category),
		"subcategory": derefStr(req.Subcategory),
		"name":        derefStr(req.Name),
		"created_at":  now,
		"updated_at":  now,
		"title":       derefStr(req.Title),
		"date":        req.Date,
		"thumbnail":   req.Thumbnail,
		"roll":        req.Roll,
		"trailer":     req.Trailer,
		"tag":         strOrEmpty(req.TagValue()),
		"tag2":        strOrEmpty(req.Tag2Value()),
		"tag3":        strOrEmpty(req.Tag3Value()),
		"extra":       req.Extra,
		"content":     derefStr(req.Content),
		"images":      strOrEmpty(req.ImagesValue()),
		"type":        req.Type,
	}
	var id int64
	err = r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("items").Create(fields).Error; err != nil {
			return err
		}
		if err := tx.Raw("SELECT last_insert_rowid()").Scan(&id).Error; err != nil {
			return err
		}
		if err := validateReference(tx, req.ReferenceID, id); err != nil {
			return err
		}
		if err := writeReference(tx, id, req.ReferenceID); err != nil {
			return err
		}
		return writeMatchFolders(tx, id, matchFolders, req.MatchFolderStats)
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (r *ItemRepository) Update(id string, req model.ItemWrite) error {
	itemID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return gorm.ErrRecordNotFound
	}
	matchFolders, err := req.MatchFolders.Normalize()
	if err != nil {
		return err
	}
	tag := req.TagValue()
	tag2 := req.Tag2Value()
	tag3 := req.Tag3Value()
	images := req.ImagesValue()
	fields := map[string]any{
		"updated_at": time.Now().Format("2006-01-02 15:04:05"),
	}
	addField := func(name string, v any, ok bool) {
		if ok {
			fields[name] = v
		}
	}
	addField("base", derefStr(req.Base), req.Base != nil)
	addField("category", derefStr(req.Category), req.Category != nil)
	addField("subcategory", derefStr(req.Subcategory), req.Subcategory != nil)
	addField("name", derefStr(req.Name), req.Name != nil)
	addField("title", derefStr(req.Title), req.Title != nil)
	addField("date", req.Date, req.Date != nil)
	addField("thumbnail", req.Thumbnail, req.Thumbnail != nil)
	addField("roll", req.Roll, req.Roll != nil)
	addField("trailer", req.Trailer, req.Trailer != nil)
	addField("tag", strOrEmpty(tag), tag != nil)
	addField("tag2", strOrEmpty(tag2), tag2 != nil)
	addField("tag3", strOrEmpty(tag3), tag3 != nil)
	addField("extra", req.Extra, req.Extra != nil)
	addField("content", derefStr(req.Content), req.Content != nil)
	addField("images", strOrEmpty(images), images != nil)
	addField("type", req.Type, req.Type != nil)
	if len(fields) == 1 && !req.ReferenceID.Present && !matchFolders.Present {
		return gorm.ErrRecordNotFound
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := validateReference(tx, req.ReferenceID, itemID); err != nil {
			return err
		}
		result := tx.Table("items").Where("id = ?", id).Updates(fields)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := writeReference(tx, itemID, req.ReferenceID); err != nil {
			return err
		}
		return writeMatchFolders(tx, itemID, matchFolders, req.MatchFolderStats)
	})
}

func writeMatchFolders(db *gorm.DB, itemID int64, folders model.MatchFoldersField, metadata map[string]model.MatchFolderMetadata) error {
	if !folders.Present {
		return nil
	}
	if err := writeItemMatchFolders(db, itemID, folders, metadata); err != nil {
		return err
	}
	return syncItemFolders(db, itemID)
}

// Apply the explicit item draft first, preserving stored statistics when offline.
func writeItemMatchFolders(db *gorm.DB, itemID int64, folders model.MatchFoldersField, metadata map[string]model.MatchFolderMetadata) error {
	if !folders.Present {
		return nil
	}
	if !db.Migrator().HasTable("items_match") && len(folders.Values) == 0 {
		return nil
	}
	if err := ensureItemsMatchTable(db); err != nil {
		return err
	}
	// Canonicalize retained imported names in place so separator/whitespace
	// normalization does not discard their files_inside values.
	selected := map[string]bool{}
	for _, folder := range folders.Values {
		selected[folder] = true
	}
	if len(selected) > 0 {
		var existing []string
		if err := db.Table("items_match").Where("item_id = ?", itemID).Distinct("folder").Pluck("folder", &existing).Error; err != nil {
			return err
		}
		for _, folder := range existing {
			normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize()
			if err == nil && normalized.Values[0] != folder && selected[normalized.Values[0]] {
				if err := db.Exec("UPDATE items_match SET folder=? WHERE item_id=? AND folder=?", normalized.Values[0], itemID, folder).Error; err != nil {
					return err
				}
			}
		}
	}
	deleteQuery := db.Table("items_match").Where("item_id = ?", itemID)
	if len(folders.Values) > 0 {
		deleteQuery = deleteQuery.Where("folder NOT IN ? OR folder IS NULL", folders.Values)
	}
	if err := deleteQuery.Delete(nil).Error; err != nil {
		return err
	}
	for _, folder := range folders.Values {
		stats := metadata[folder]
		if err := db.Exec("INSERT INTO items_match(item_id,folder,files_inside,folder_modified_at) SELECT ?,?,?,?"+
			" WHERE NOT EXISTS (SELECT 1 FROM items_match WHERE item_id=? AND folder=?)",
			itemID, folder, stats.FilesInside, stats.ModifiedAt, itemID, folder).Error; err != nil {
			return err
		}
		if stats.Valid() {
			if err := db.Table("items_match").Where("item_id=? AND folder=?", itemID, folder).Updates(stats.Fields()).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureItemsMatchTable(db *gorm.DB) error {
	if db.Migrator().HasTable("items_match") {
		for _, column := range []struct{ name, ddl string }{{"files_inside", "INTEGER"}, {"folder_modified_at", "TEXT"}} {
			if !db.Migrator().HasColumn("items_match", column.name) {
				if err := db.Exec("ALTER TABLE items_match ADD COLUMN " + column.name + " " + column.ddl).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := db.Exec(`CREATE TABLE items_match(item_id INTEGER NOT NULL,folder TEXT NOT NULL,files_inside INTEGER DEFAULT 0,folder_modified_at TEXT)`).Error; err != nil {
		return err
	}
	return db.Exec(`CREATE INDEX idx_items_match_item_id ON items_match(item_id)`).Error
}

func (r *ItemRepository) ValidateReference(reference model.ReferenceField, itemID int64) error {
	return validateReference(r.db, reference, itemID)
}

func validateReference(db *gorm.DB, reference model.ReferenceField, itemID int64) error {
	if !reference.Present || reference.Value == nil {
		return nil
	}
	if *reference.Value <= 0 {
		return model.ErrInvalidReferenceID
	}
	if *reference.Value == itemID {
		return ErrReferenceSelfTarget
	}
	var exists bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM items WHERE id = ?)", *reference.Value).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return ErrReferenceItemNotFound
	}
	graph, err := loadItemFamilyGraph(db)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for target := *reference.Value; ; {
		if target == itemID {
			return ErrReferenceCycle
		}
		if seen[target] || !graph.items[target] {
			return ErrMatchFamilyInvalid
		}
		seen[target] = true
		parent, found := graph.parents[target]
		if !found {
			break
		}
		target = parent
	}
	return nil
}

func writeReference(db *gorm.DB, itemID int64, reference model.ReferenceField) error {
	if !reference.Present {
		return nil
	}
	ids := []int64{itemID}
	if reference.Value != nil {
		ids = append(ids, *reference.Value)
	}
	snapshot, err := captureReferenceFamilies(db, ids...)
	if err != nil {
		return err
	}
	if reference.Value == nil {
		err = db.Exec("DELETE FROM items_reference WHERE item_id = ?", itemID).Error
	} else {
		err = db.Exec(`INSERT INTO items_reference(item_id,reference_id) VALUES (?,?)
			ON CONFLICT(item_id) DO UPDATE SET reference_id=excluded.reference_id`, itemID, *reference.Value).Error
	}
	if err != nil {
		return err
	}
	return snapshot.sync(db)
}

// Delete removes the item row (the items_ad trigger keeps the FTS index in sync)
// and any favorite rows referencing it.
func (r *ItemRepository) Delete(id string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		itemID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return gorm.ErrRecordNotFound
		}
		snapshot, err := captureReferenceFamilies(tx, itemID)
		if err != nil {
			return err
		}
		if tx.Migrator().HasTable("items_match") {
			if err := tx.Exec("DELETE FROM items_match WHERE item_id = ?", id).Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasTable("items_reference") {
			if err := tx.Exec("DELETE FROM items_reference WHERE item_id = ? OR reference_id = ?", id, id).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("DELETE FROM itemfavi WHERE item_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM items WHERE id = ?", id).Error; err != nil {
			return err
		}
		return snapshot.sync(tx)
	})
}

// applyFilters applies scalar and text-group filters from q to tx.
// baseDB is used to create sub-condition groups for OR mode.
func applyFilters(baseDB *gorm.DB, tx *gorm.DB, q model.ItemQuery) *gorm.DB {
	if q.Base != "" {
		tx = tx.Where("a.base = ?", q.Base)
	}
	if q.DateFrom != "" {
		tx = tx.Where("a.date >= ?", q.DateFrom)
	}
	if q.DateTo != "" {
		tx = tx.Where("a.date <= ?", q.DateTo)
	}
	if q.Type != "" {
		tx = tx.Where("a.type = ?", q.Type)
	}

	type cond struct {
		sql  string
		args []any
	}
	var textConds []cond
	if len(q.Category) > 0 {
		placeholders := strings.Repeat("?,", len(q.Category))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(q.Category))
		for i, v := range q.Category {
			args[i] = v
		}
		textConds = append(textConds, cond{fmt.Sprintf("a.category IN (%s)", placeholders), args})
	}
	if len(q.Subcategory) > 0 {
		placeholders := strings.Repeat("?,", len(q.Subcategory))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(q.Subcategory))
		for i, v := range q.Subcategory {
			args[i] = v
		}
		textConds = append(textConds, cond{fmt.Sprintf("a.subcategory IN (%s)", placeholders), args})
	}
	for _, v := range q.Tag {
		// Exact tag membership via FTS: match the wrapped token ;v; restricted to
		// the tag columns. The ;..; wrapper is always >=3 chars, so trigram always
		// applies — no length fallback needed. Same result as LIKE '%;v;%'.
		textConds = append(textConds, cond{"a.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)", []any{ftsTagQuery(v)}})
	}
	for _, v := range q.Keyword {
		// Trigram FTS needs >=3 characters; shorter terms fall back to a LIKE scan.
		if utf8.RuneCountInString(v) >= 3 {
			textConds = append(textConds, cond{"a.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?)", []any{ftsMatchQuery(v)}})
			continue
		}
		pat := "%" + v + "%"
		textConds = append(textConds, cond{"(a.name LIKE ? OR a.title LIKE ? OR a.content LIKE ? OR a.extra LIKE ? OR a.tag LIKE ? OR a.tag2 LIKE ? OR a.tag3 LIKE ?)", []any{pat, pat, pat, pat, pat, pat, pat}})
	}

	if len(textConds) == 0 {
		return tx
	}

	if strings.EqualFold(strings.TrimSpace(q.MatchMode), "or") {
		grp := baseDB.Where(textConds[0].sql, textConds[0].args...)
		for _, c := range textConds[1:] {
			grp = grp.Or(c.sql, c.args...)
		}
		tx = tx.Where(grp)
	} else {
		for _, c := range textConds {
			tx = tx.Where(c.sql, c.args...)
		}
	}
	return tx
}

func sortClause(sort string, isFavi bool) string {
	switch sort {
	case "date":
		if isFavi {
			return `b.updated_at DESC, a.date DESC, a.id DESC`
		}
		return `a.date DESC, a.id DESC`
	case "dateAsc":
		if isFavi {
			return `b.updated_at ASC, a.date ASC, a.id ASC`
		}
		return `a.date ASC, a.id ASC`
	case "idAsc":
		if isFavi {
			return `b.id ASC, a.id ASC`
		}
		return `a.id ASC`
	default:
		if isFavi {
			return `b.id DESC, a.id ASC`
		}
		return `a.id DESC`
	}
}

// ftsMatchQuery wraps a term as an FTS5 string literal so the trigram matcher
// treats punctuation and query operators (", *, OR, NEAR, ...) as literal text,
// preserving plain substring search semantics.
func ftsMatchQuery(v string) string {
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}

// ftsTagQuery builds a column-restricted FTS5 query matching the wrapped token
// ;v; only within the tag columns, reproducing LIKE '%;v;%' exact membership.
func ftsTagQuery(v string) string {
	return `{tag tag2 tag3} : ` + ftsMatchQuery(";"+v+";")
}

func derefStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func strOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
