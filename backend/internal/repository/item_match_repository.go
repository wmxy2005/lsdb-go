package repository

import (
	"context"
	"errors"
	"lsdb-go/backend/internal/model"
	"strconv"
	"strings"
	"time"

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
	ID          int64          `json:"id"`
	ItemID      *int64         `json:"itemId"`
	Folder      *string        `json:"folder"`
	FilesInside *int64         `json:"filesInside"`
	ModifiedAt  *string        `json:"modifiedAt"`
	Item        *ReferenceItem `json:"item"`
}

type MatchSnapshot struct {
	ItemID *int64  `json:"itemId"`
	Folder *string `json:"folder"`
}

type MatchDeleteRecord struct {
	ID       int64         `json:"id"`
	Original MatchSnapshot `json:"original"`
}

type MatchPair struct {
	ItemID   int64                     `json:"itemId"`
	Folder   string                    `json:"folder"`
	Manual   bool                      `json:"manual,omitempty"`
	Metadata model.MatchFolderMetadata `json:"-"`
}

type MatchImportResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

type ItemMatchRepository struct{ db *gorm.DB }

type MatchFolderRef struct {
	ID     int64
	Folder *string
}

func (r *ItemMatchRepository) FolderRefs() ([]MatchFolderRef, error) {
	refs := []MatchFolderRef{}
	if !r.db.Migrator().HasTable("items_match") {
		return refs, nil
	}
	err := r.db.Table("items_match").Select("rowid AS id,folder").Order("rowid").Scan(&refs).Error
	return refs, err
}

// Only unchanged folder associations receive the collected snapshot.
func (r *ItemMatchRepository) RefreshMetadata(ctx context.Context, refs []MatchFolderRef, metadata map[string]model.MatchFolderMetadata) error {
	if len(refs) == 0 {
		return ctx.Err()
	}
	return r.db.WithContext(ctx).Transaction(func(db *gorm.DB) error {
		if err := ensureItemsMatchTable(db); err != nil {
			return err
		}
		touched := []int64{}
		for _, ref := range refs {
			if ref.Folder == nil {
				continue
			}
			stats := metadata[MatchFolderKey(*ref.Folder)]
			if !stats.Valid() {
				continue
			}
			result := db.Table("items_match").Where("rowid=? AND folder IS ?", ref.ID, ref.Folder).Updates(stats.Fields())
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected > 0 {
				touched = append(touched, ref.ID)
			}
		}
		if len(touched) > 0 {
			return db.Exec("UPDATE items SET updated_at=? WHERE id IN (SELECT item_id FROM items_match WHERE rowid IN ?)", time.Now().Format("2006-01-02 15:04:05"), touched).Error
		}
		return nil
	})
}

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

func (r *ItemMatchRepository) Items() ([]ReferenceItem, error) {
	items := []ReferenceItem{}
	err := r.db.Table("items").Select("id,base,category,subcategory,name,title,thumbnail,tag").Where("id > 0").Order("id").Scan(&items).Error
	return items, err
}

func (r *ItemMatchRepository) recordsQuery() *gorm.DB {
	countColumn := "NULL"
	modifiedColumn := "NULL"
	if r.db.Migrator().HasColumn("items_match", "files_inside") {
		countColumn = "m.files_inside"
	}
	if r.db.Migrator().HasColumn("items_match", "folder_modified_at") {
		modifiedColumn = "m.folder_modified_at"
	}
	return r.db.Table("items_match AS m").Joins("LEFT JOIN items AS i ON i.id=m.item_id").Select(
		"m.rowid AS id,m.item_id,m.folder," + countColumn + " AS files_inside," + modifiedColumn + " AS modified_at,i.id AS target_id,i.base,i.category,i.subcategory,i.name,i.title,i.thumbnail,i.tag")
}

type matchRecordRow struct {
	ID                          int64
	ItemID                      *int64
	Folder                      *string
	FilesInside                 *int64
	ModifiedAt                  *string
	TargetID                    *int64
	Base, Category, Name, Title string
	Subcategory, Tag            string
	Thumbnail                   *string
}

func (row matchRecordRow) record() MatchRecord {
	record := MatchRecord{ID: row.ID, ItemID: row.ItemID, Folder: row.Folder, FilesInside: row.FilesInside, ModifiedAt: row.ModifiedAt}
	if row.TargetID != nil {
		record.Item = &ReferenceItem{
			MatchItem:   MatchItem{ID: *row.TargetID, Base: row.Base, Category: row.Category, Name: row.Name, Title: row.Title},
			Subcategory: row.Subcategory, Thumbnail: row.Thumbnail, Tag: row.Tag,
		}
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

func (r *ItemMatchRepository) Update(id, itemID int64, folder string, snapshot MatchSnapshot, metadata model.MatchFolderMetadata) (MatchRecord, error) {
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
		graph, err := loadItemFamilyGraph(db)
		if err != nil {
			return err
		}
		targetRoot, err := graph.root(itemID)
		if err != nil {
			return err
		}
		var sourceRoot int64
		sourceFolders := familyFolders{}
		if snapshot.ItemID != nil && graph.items[*snapshot.ItemID] {
			sourceRoot, err = graph.root(*snapshot.ItemID)
			if err != nil {
				return err
			}
			sourceFolders, err = readFamilyFolders(db, *snapshot.ItemID)
			if err != nil {
				return err
			}
		}
		targetFolders := sourceFolders
		if sourceRoot != targetRoot {
			targetFolders, err = readFamilyFolders(db, itemID)
			if err != nil {
				return err
			}
		}
		oldKey := ""
		if snapshot.Folder != nil {
			oldKey = familyFolderKey(*snapshot.Folder)
		}
		key := familyFolderKey(folder)
		original, err := tx.Get(id)
		if err != nil {
			return err
		}
		if !metadata.Valid() && oldKey == key {
			metadata = model.MatchFolderMetadata{FilesInside: original.FilesInside, ModifiedAt: original.ModifiedAt}
		}
		var other []struct {
			ID     int64
			Folder string
		}
		if err := db.Table("items_match").Select("rowid AS id,folder").Where("item_id=? AND rowid<>?", itemID, id).Scan(&other).Error; err != nil {
			return err
		}
		for _, row := range other {
			if familyFolderKey(row.Folder) == key {
				if sourceRoot != targetRoot || oldKey != key {
					return ErrMatchConflict
				}
				// Moving within a synchronized family merges its generated copy,
				// while the edited record retains its original row ID.
				if snapshot.ItemID != nil && *snapshot.ItemID != itemID {
					if err := db.Exec("DELETE FROM items_match WHERE rowid=?", row.ID).Error; err != nil {
						return err
					}
				}
			}
		}
		if err := ensureItemsMatchTable(db); err != nil {
			return err
		}
		fields := map[string]any{"item_id": itemID, "folder": folder}
		for key, value := range metadata.Fields() {
			fields[key] = value
		}
		if err := db.Table("items_match").Where("rowid=?", id).Updates(fields).Error; err != nil {
			return err
		}
		delete(sourceFolders, oldKey)
		targetFolders[key] = familyFolder{folder, metadata}
		if sourceRoot != 0 && sourceRoot != targetRoot {
			if err := writeFamilyFolders(db, graph.descendants(sourceRoot), sourceFolders); err != nil {
				return err
			}
		}
		if err := writeFamilyFolders(db, graph.descendants(targetRoot), targetFolders); err != nil {
			return err
		}
		result, err = tx.Get(id)
		return err
	})
	return result, err
}

func (r *ItemMatchRepository) Delete(id int64, snapshot MatchSnapshot) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		return deleteFamilyMatchRecords(db, []MatchDeleteRecord{{ID: id, Original: snapshot}}, false)
	})
}

func (r *ItemMatchRepository) DeleteBatch(records []MatchDeleteRecord) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		return deleteFamilyMatchRecords(db, records, true)
	})
}

func deleteFamilyMatchRecords(db *gorm.DB, records []MatchDeleteRecord, bulk bool) error {
	tx := NewItemMatchRepository(db)
	batch, err := newFamilyFolderBatch(db)
	if err != nil {
		return err
	}
	for _, record := range records {
		if err := tx.checkSnapshot(record.ID, record.Original); err != nil {
			if bulk && errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrMatchChanged
			}
			return err
		}
		if record.Original.ItemID == nil || !batch.graph.items[*record.Original.ItemID] || record.Original.Folder == nil || MatchFolderKey(*record.Original.Folder) == "" {
			continue
		}
		folders, err := batch.source(db, *record.Original.ItemID)
		if err != nil {
			return err
		}
		delete(folders, familyFolderKey(*record.Original.Folder))
	}
	// All selected rows still exist here; propagation runs only after deletion.
	for _, record := range records {
		result := db.Exec("DELETE FROM items_match WHERE rowid=? AND item_id IS ? AND folder IS ?", record.ID, record.Original.ItemID, record.Original.Folder)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrMatchChanged
		}
	}
	return batch.sync(db)
}

// The exclusion set is captured before any inserts so a batch may attach one
// new folder to several items. Counts describe requested candidates, not copies.
func (r *ItemMatchRepository) Import(pairs []MatchPair, accept func(MatchPair, MatchItem) bool) (MatchImportResult, error) {
	result := MatchImportResult{}
	err := r.db.Transaction(func(db *gorm.DB) error {
		tx := NewItemMatchRepository(db)
		existing, err := tx.FolderKeys()
		if err != nil {
			return err
		}
		batch, err := newFamilyFolderBatch(db)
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
			folders, err := batch.source(db, pair.ItemID)
			if err != nil {
				return err
			}
			folders[key] = familyFolder{pair.Folder, pair.Metadata}
			seen[pairKey] = true
			result.Added++
		}
		return batch.sync(db)
	})
	if err != nil {
		return MatchImportResult{}, err
	}
	return result, nil
}
