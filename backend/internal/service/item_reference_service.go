package service

import (
	"errors"
	"strings"

	"lsdb-go/backend/internal/repository"
)

var (
	ErrInvalidReferenceRequest = errors.New("invalid reference request")
	ErrReferenceConflict       = repository.ErrReferenceConflict
	ErrReferenceChanged        = repository.ErrReferenceChanged
	ErrReferenceSourceNotFound = repository.ErrReferenceSourceNotFound
	ErrReferenceCycle          = repository.ErrReferenceCycle
)

type ItemReferenceService struct {
	references *repository.ItemReferenceRepository
}

func NewItemReferenceService(references *repository.ItemReferenceRepository) *ItemReferenceService {
	return &ItemReferenceService{references: references}
}

func (s *ItemReferenceService) List(keyword string, page, pageSize int) (map[string]any, error) {
	if page < 1 || pageSize < 1 || pageSize > 200 || page-1 > int(^uint(0)>>1)/pageSize {
		return nil, ErrInvalidReferenceRequest
	}
	list, total, err := s.references.List(strings.TrimSpace(keyword), page, pageSize)
	for i := range list {
		list[i] = populateReferenceTags(list[i])
	}
	return map[string]any{"list": list, "total": total, "page": page, "pageSize": pageSize}, err
}

func populateReferenceTags(record repository.ReferenceRecord) repository.ReferenceRecord {
	for _, item := range []*repository.ReferenceItem{record.Item, record.ReferenceItem} {
		populateItemSummaryTags(item)
	}
	return record
}

func populateItemSummaryTags(item *repository.ReferenceItem) {
	if item != nil {
		item.Tags = SplitTags(item.Tag)
		if item.Tags == nil {
			item.Tags = []string{}
		}
	}
}

func (s *ItemReferenceService) Create(itemID, referenceID int64) (repository.ReferenceRecord, error) {
	if itemID <= 0 || referenceID <= 0 {
		return repository.ReferenceRecord{}, ErrInvalidReferenceRequest
	}
	record, err := s.references.Create(itemID, referenceID)
	return populateReferenceTags(record), err
}

func (s *ItemReferenceService) Update(itemID, referenceID, originalReferenceID int64) (repository.ReferenceRecord, error) {
	if itemID <= 0 || referenceID <= 0 || originalReferenceID <= 0 {
		return repository.ReferenceRecord{}, ErrInvalidReferenceRequest
	}
	record, err := s.references.Update(itemID, referenceID, originalReferenceID)
	return populateReferenceTags(record), err
}

func (s *ItemReferenceService) Delete(itemID, originalReferenceID int64) error {
	if itemID <= 0 || originalReferenceID <= 0 {
		return ErrInvalidReferenceRequest
	}
	return s.references.Delete(itemID, originalReferenceID)
}

func (s *ItemReferenceService) DeleteBatch(records []repository.ReferenceDeleteRecord) (int, error) {
	if len(records) == 0 {
		return 0, ErrInvalidReferenceRequest
	}
	seen := make(map[int64]bool, len(records))
	for _, record := range records {
		if record.ItemID <= 0 || record.OriginalReferenceID <= 0 || seen[record.ItemID] {
			return 0, ErrInvalidReferenceRequest
		}
		seen[record.ItemID] = true
	}
	if err := s.references.DeleteBatch(records); err != nil {
		return 0, err
	}
	return len(records), nil
}
