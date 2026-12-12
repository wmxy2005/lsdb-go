package repository

import (
	"errors"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

var (
	ErrMatchChanged      = errors.New("match data changed; refresh and try again")
	ErrMatchConflict     = errors.New("this item already has the folder association")
	ErrMatchItemNotFound = errors.New("matched item does not exist")
)

type MatchItem struct {
	ID       int64  `json:"id"`
	Base     string `json:"base"`
	Category string `json:"category"`
	Name     string `json:"name"`
	Title    string `json:"title"`
}

type MatchRecord struct {
	ID          int64      `json:"id"`
	ItemID      *int64     `json:"itemId"`
	Folder      *string    `json:"folder"`
	FilesInside *int64     `json:"filesInside"`
	Item        *MatchItem `json:"item"`
}

type MatchSnapshot struct {
	ItemID *int64  `json:"itemId"`
	Folder *string `json:"folder"`
}

type MatchPair struct {
	ItemID int64  `json:"itemId"`
	Folder string `json:"folder"`
}

type MatchImportResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

type ItemMatchRepository struct{ db *gorm.DB }

func NewItemMatchRepository(db *gorm.DB) *ItemMatchRepository { return &ItemMatchRepository{db: db} }

// MatchFolderKey also works on legacy values without rejecting their content.
// Existing names must exclude scans even if their item no longer exists.
func MatchFolderKey(folder string) string {
	return strings.ToLower(strings.Trim(strings.ReplaceAll(strings.TrimSpace(folder), "\\", "/"), "/"))
}

func (r *ItemMatchRepository) FolderKeys() (map[string]bool, error) {
	keys := map[string]bool{}
	if !r.db.Migrator().HasTable("items_match") {
		return keys, nil
	}
	var folders []*string
	if err := r.db.Table("items_match").Distinct("folder").Pluck("folder", &folders).Error; err != nil {
		return nil, err
	}
	for _, folder := range folders {
		if folder != nil {
			keys[MatchFolderKey(*folder)] = true
		}
	}
	return keys, nil
}

func (r *ItemMatchRepository) Items() ([]MatchItem, error) {
	items := []MatchItem{}
	err := r.db.Table("items").Select("id,base,category,name,title").Where("id > 0").Order("id").Scan(&items).Error
	return items, err
}

func (r *ItemMatchRepository) recordsQuery() *gorm.DB {
	countColumn := "NULL"
	if r.db.Migrator().HasColumn("items_match", "files_inside") {
		countColumn = "m.files_inside"
	}
	return r.db.Table("items_match AS m").Joins("LEFT JOIN items AS i ON i.id=m.item_id").Select(
		"m.rowid AS id,m.item_id,m.folder," + countColumn + " AS files_inside,i.id AS target_id,i.base,i.category,i.name,i.title")
}

type matchRecordRow struct {
	ID                          int64
	ItemID                      *int64
	Folder                      *string
	FilesInside                 *int64
	TargetID                    *int64
	Base, Category, Name, Title string
}

func (row matchRecordRow) record() MatchRecord {
	record := MatchRecord{ID: row.ID, ItemID: row.ItemID, Folder: row.Folder, FilesInside: row.FilesInside}
	if row.TargetID != nil {
		record.Item = &MatchItem{ID: *row.TargetID, Base: row.Base, Category: row.Category, Name: row.Name, Title: row.Title}
	}
	return record
}

func (r *ItemMatchRepository) List(keyword string, page, pageSize int) ([]MatchRecord, int64, error) {
	list := []MatchRecord{}
	if !r.db.Migrator().HasTable("items_match") {
		return list, 0, nil
	}
	query := r.db.Table("items_match AS m").Joins("LEFT JOIN items AS i ON i.id=m.item_id")
	query = matchSearch(query, keyword)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	selectQuery := matchSearch(r.recordsQuery(), keyword)
	var rows []matchRecordRow
	if err := selectQuery.Order("m.rowid DESC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		list = append(list, row.record())
	}
	return list, total, nil
}

func matchSearch(query *gorm.DB, keyword string) *gorm.DB {
	if keyword == "" {
		return query
	}
	pattern := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword) + "%"
	return query.Where(`m.folder LIKE ? ESCAPE '\' OR i.name LIKE ? ESCAPE '\' OR i.title LIKE ? ESCAPE '\' OR CAST(m.item_id AS TEXT) LIKE ? ESCAPE '\'`, pattern, pattern, pattern, pattern)
}

func (r *ItemMatchRepository) Get(id int64) (MatchRecord, error) {
	if !r.db.Migrator().HasTable("items_match") {
		return MatchRecord{}, gorm.ErrRecordNotFound
	}
	var row matchRecordRow
	if err := r.recordsQuery().Where("m.rowid=?", id).Scan(&row).Error; err != nil {
		return MatchRecord{}, err
	}
	if row.ID == 0 {
		return MatchRecord{}, gorm.ErrRecordNotFound
	}
	return row.record(), nil
}

func (r *ItemMatchRepository) checkSnapshot(id int64, snapshot MatchSnapshot) error {
	if !r.db.Migrator().HasTable("items_match") {
		return gorm.ErrRecordNotFound
	}
	var found int64
	if err := r.db.Table("items_match").Where("rowid=? AND item_id IS ? AND folder IS ?", id, snapshot.ItemID, snapshot.Folder).Count(&found).Error; err != nil {
		return err
	}
	if found > 0 {
		return nil
	}
	if err := r.db.Table("items_match").Where("rowid=?", id).Count(&found).Error; err != nil {
		return err
	}
	if found == 0 {
		return gorm.ErrRecordNotFound
	}
	return ErrMatchChanged
}

func (r *ItemMatchRepository) Update(id, itemID int64, folder string, snapshot MatchSnapshot) (MatchRecord, error) {
	var result MatchRecord
	err := r.db.Transaction(func(db *gorm.DB) error {
		tx := NewItemMatchRepository(db)
		if err := tx.checkSnapshot(id, snapshot); err != nil {
			return err
		}
		var exists bool
		if err := db.Raw("SELECT EXISTS(SELECT 1 FROM items WHERE id=?)", itemID).Scan(&exists).Error; err != nil {
			return err
		}
		if !exists {
			return ErrMatchItemNotFound
		}
		var other []struct {
			ID     int64
			Folder string
		}
		if err := db.Table("items_match").Select("rowid AS id,folder").Where("item_id=? AND rowid<>?", itemID, id).Scan(&other).Error; err != nil {
			return err
		}
		for _, row := range other {
			if MatchFolderKey(row.Folder) == MatchFolderKey(folder) {
				return ErrMatchConflict
			}
		}
		if err := db.Table("items_match").Where("rowid=?", id).Updates(map[string]any{"item_id": itemID, "folder": folder}).Error; err != nil {
			return err
		}
		var err error
		result, err = tx.Get(id)
		return err
	})
	return result, err
}

func (r *ItemMatchRepository) Delete(id int64, snapshot MatchSnapshot) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		if err := NewItemMatchRepository(db).checkSnapshot(id, snapshot); err != nil {
			return err
		}
		return db.Exec("DELETE FROM items_match WHERE rowid=?", id).Error
	})
}

// The exclusion set is captured before any inserts so a batch may attach one
// new folder to several items. Neither existing associations nor counts change.
func (r *ItemMatchRepository) Import(pairs []MatchPair, accept func(MatchPair, MatchItem) bool) (MatchImportResult, error) {
	result := MatchImportResult{}
	err := r.db.Transaction(func(db *gorm.DB) error {
		tx := NewItemMatchRepository(db)
		existing, err := tx.FolderKeys()
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, pair := range pairs {
			key := MatchFolderKey(pair.Folder)
			pairKey := key + "\x00" + strconv.FormatInt(pair.ItemID, 10)
			if existing[key] || seen[pairKey] {
				result.Skipped++
				continue
			}
			var item MatchItem
			if err := db.Table("items").Select("id,base,category,name,title").Where("id=?", pair.ItemID).Scan(&item).Error; err != nil {
				return err
			}
			if item.ID == 0 || !accept(pair, item) {
				return ErrMatchChanged
			}
			if err := ensureItemsMatchTable(db); err != nil {
				return err
			}
			fields := map[string]any{"item_id": pair.ItemID, "folder": pair.Folder}
			if db.Migrator().HasColumn("items_match", "files_inside") {
				fields["files_inside"] = 0
			}
			if err := db.Table("items_match").Create(fields).Error; err != nil {
				return err
			}
			seen[pairKey] = true
			result.Added++
		}
		return nil
	})
	if err != nil {
		return MatchImportResult{}, err
	}
	return result, nil
}
