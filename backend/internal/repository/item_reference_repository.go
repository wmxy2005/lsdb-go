package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
)

var (
	ErrReferenceConflict       = errors.New("this item already has a reference association")
	ErrReferenceChanged        = errors.New("reference data changed; refresh and try again")
	ErrReferenceSourceNotFound = errors.New("reference source item does not exist")
)

type ReferenceItem struct {
	MatchItem
	Subcategory string   `json:"subcategory"`
	Thumbnail   *string  `json:"thumbnail"`
	Tag         string   `json:"-"`
	Tags        []string `json:"tags" gorm:"-"`
}

type ReferenceRecord struct {
	ItemID        int64          `json:"item_id"`
	ReferenceID   int64          `json:"reference_id"`
	Item          *ReferenceItem `json:"item"`
	ReferenceItem *ReferenceItem `json:"reference_item"`
}

type ReferenceDeleteRecord struct {
	ItemID              int64 `json:"item_id"`
	OriginalReferenceID int64 `json:"original_reference_id"`
}

type referenceRow struct {
	ItemID, ReferenceID                                 int64
	SourceID, TargetID                                  *int64
	SourceBase, SourceCategory, SourceName, SourceTitle string
	TargetBase, TargetCategory, TargetName, TargetTitle string
	SourceSubcategory, TargetSubcategory                string
	SourceThumbnail, TargetThumbnail                    *string
	SourceTag, TargetTag                                string
}

func (row referenceRow) record() ReferenceRecord {
	record := ReferenceRecord{ItemID: row.ItemID, ReferenceID: row.ReferenceID}
	if row.SourceID != nil {
		record.Item = &ReferenceItem{
			MatchItem:   MatchItem{ID: *row.SourceID, Base: row.SourceBase, Category: row.SourceCategory, Name: row.SourceName, Title: row.SourceTitle},
			Subcategory: row.SourceSubcategory, Thumbnail: row.SourceThumbnail,
			Tag: row.SourceTag,
		}
	}
	if row.TargetID != nil {
		record.ReferenceItem = &ReferenceItem{
			MatchItem:   MatchItem{ID: *row.TargetID, Base: row.TargetBase, Category: row.TargetCategory, Name: row.TargetName, Title: row.TargetTitle},
			Subcategory: row.TargetSubcategory, Thumbnail: row.TargetThumbnail,
			Tag: row.TargetTag,
		}
	}
	return record
}

type ItemReferenceRepository struct{ db *gorm.DB }

func NewItemReferenceRepository(db *gorm.DB) *ItemReferenceRepository {
	return &ItemReferenceRepository{db: db}
}

func (r *ItemReferenceRepository) query() *gorm.DB {
	return r.db.Table("items_reference AS r").
		Joins("LEFT JOIN items AS s ON s.id=r.item_id").
		Joins("LEFT JOIN items AS t ON t.id=r.reference_id")
}

func referenceSelect(query *gorm.DB) *gorm.DB {
	return query.Select(`r.item_id,r.reference_id,s.id AS source_id,t.id AS target_id,
		s.base AS source_base,s.category AS source_category,s.name AS source_name,s.title AS source_title,
		t.base AS target_base,t.category AS target_category,t.name AS target_name,t.title AS target_title,
		s.subcategory AS source_subcategory,s.thumbnail AS source_thumbnail,s.tag AS source_tag,
		t.subcategory AS target_subcategory,t.thumbnail AS target_thumbnail,t.tag AS target_tag`)
}

func referenceSearch(query *gorm.DB, keyword string) *gorm.DB {
	if keyword == "" {
		return query
	}
	pattern := "%" + strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword) + "%"
	return query.Where(`CAST(r.item_id AS TEXT) LIKE ? ESCAPE '\' OR CAST(r.reference_id AS TEXT) LIKE ? ESCAPE '\'
		OR s.name LIKE ? ESCAPE '\' OR s.title LIKE ? ESCAPE '\' OR t.name LIKE ? ESCAPE '\' OR t.title LIKE ? ESCAPE '\'`,
		pattern, pattern, pattern, pattern, pattern, pattern)
}

func (r *ItemReferenceRepository) List(keyword string, page, pageSize int) ([]ReferenceRecord, int64, error) {
	list := []ReferenceRecord{}
	if !r.db.Migrator().HasTable("items_reference") {
		return list, 0, nil
	}
	var total int64
	if err := referenceSearch(r.query(), keyword).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []referenceRow
	if err := referenceSelect(referenceSearch(r.query(), keyword)).Order("r.item_id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		list = append(list, row.record())
	}
	return list, total, nil
}

func (r *ItemReferenceRepository) Get(itemID int64) (ReferenceRecord, error) {
	var row referenceRow
	if err := referenceSelect(r.query()).Where("r.item_id=?", itemID).Scan(&row).Error; err != nil {
		return ReferenceRecord{}, err
	}
	if row.ItemID == 0 {
		return ReferenceRecord{}, gorm.ErrRecordNotFound
	}
	return row.record(), nil
}

func validateReferencePair(db *gorm.DB, itemID, referenceID int64) error {
	var exists bool
	if err := db.Raw("SELECT EXISTS(SELECT 1 FROM items WHERE id=?)", itemID).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return ErrReferenceSourceNotFound
	}
	return validateReference(db, model.ReferenceField{Present: true, Value: &referenceID}, itemID)
}

func (r *ItemReferenceRepository) Create(itemID, referenceID int64) (ReferenceRecord, error) {
	var record ReferenceRecord
	err := r.db.Transaction(func(db *gorm.DB) error {
		if err := validateReferencePair(db, itemID, referenceID); err != nil {
			return err
		}
		snapshot, err := captureReferenceFamilies(db, itemID, referenceID)
		if err != nil {
			return err
		}
		if err := db.Exec("INSERT INTO items_reference(item_id,reference_id) VALUES (?,?)", itemID, referenceID).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique constraint failed") {
				return ErrReferenceConflict
			}
			return err
		}
		if err := snapshot.sync(db); err != nil {
			return err
		}
		record, err = NewItemReferenceRepository(db).Get(itemID)
		return err
	})
	return record, err
}

// Classify a failed conditional write without replacing another editor's changes.
func referenceWriteMiss(db *gorm.DB, itemID int64) error {
	var exists bool
	if err := db.Raw("SELECT EXISTS(SELECT 1 FROM items_reference WHERE item_id=?)", itemID).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return gorm.ErrRecordNotFound
	}
	return ErrReferenceChanged
}

func (r *ItemReferenceRepository) Update(itemID, referenceID, originalReferenceID int64) (ReferenceRecord, error) {
	var record ReferenceRecord
	err := r.db.Transaction(func(db *gorm.DB) error {
		current, err := NewItemReferenceRepository(db).Get(itemID)
		if err != nil {
			return err
		}
		if current.ReferenceID != originalReferenceID {
			return ErrReferenceChanged
		}
		if err := validateReferencePair(db, itemID, referenceID); err != nil {
			return err
		}
		snapshot, err := captureReferenceFamilies(db, itemID, referenceID)
		if err != nil {
			return err
		}
		result := db.Exec("UPDATE items_reference SET reference_id=? WHERE item_id=? AND reference_id=?", referenceID, itemID, originalReferenceID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return referenceWriteMiss(db, itemID)
		}
		if err := snapshot.sync(db); err != nil {
			return err
		}
		record, err = NewItemReferenceRepository(db).Get(itemID)
		return err
	})
	return record, err
}

func (r *ItemReferenceRepository) Delete(itemID, originalReferenceID int64) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		snapshot, err := captureReferenceFamilies(db, itemID)
		if err != nil {
			return err
		}
		if err := deleteReference(db, itemID, originalReferenceID); err != nil {
			return err
		}
		return snapshot.sync(db)
	})
}

func deleteReference(db *gorm.DB, itemID, originalReferenceID int64) error {
	result := db.Exec("DELETE FROM items_reference WHERE item_id=? AND reference_id=?", itemID, originalReferenceID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return referenceWriteMiss(db, itemID)
	}
	return nil
}

func (r *ItemReferenceRepository) DeleteBatch(records []ReferenceDeleteRecord) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		ids := make([]int64, 0, len(records))
		for _, record := range records {
			current, err := NewItemReferenceRepository(db).Get(record.ItemID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReferenceChanged
			}
			if err != nil {
				return err
			}
			if current.ReferenceID != record.OriginalReferenceID {
				return ErrReferenceChanged
			}
			ids = append(ids, record.ItemID)
		}
		snapshot, err := captureReferenceFamilies(db, ids...)
		if err != nil {
			return err
		}
		for _, record := range records {
			if err := deleteReference(db, record.ItemID, record.OriginalReferenceID); err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrReferenceChanged
				}
				return err
			}
		}
		return snapshot.sync(db)
	})
}
