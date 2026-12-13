package repository

import (
	"errors"
	"sort"
	"time"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
)

var (
	ErrMatchFamilyInvalid  = errors.New("item reference chain is cyclic or its primary item is missing; repair the reference and try again")
	ErrMatchFamilyConflict = errors.New("selected items in the same family have different folder lists; synchronize one item first")
	ErrReferenceCycle      = errors.New("item reference would create a cycle")
)

// The direct-reference fields exposed by item queries remain unchanged. Folder
// writes use the entire tree rooted at the ultimate primary item.
type itemFamilyGraph struct {
	items    map[int64]bool
	parents  map[int64]int64
	children map[int64][]int64
}

func loadItemFamilyGraph(db *gorm.DB) (*itemFamilyGraph, error) {
	g := &itemFamilyGraph{items: map[int64]bool{}, parents: map[int64]int64{}, children: map[int64][]int64{}}
	var ids []int64
	if err := db.Table("items").Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		g.items[id] = true
	}
	if db.Migrator().HasTable("items_reference") {
		var refs []struct {
			ItemID      int64
			ReferenceID int64
		}
		// MIN also handles the old composite-key reference schema.
		if err := db.Table("items_reference").Select("item_id, MIN(reference_id) AS reference_id").Group("item_id").Scan(&refs).Error; err != nil {
			return nil, err
		}
		for _, ref := range refs {
			g.parents[ref.ItemID] = ref.ReferenceID
			if g.items[ref.ItemID] {
				g.children[ref.ReferenceID] = append(g.children[ref.ReferenceID], ref.ItemID)
			}
		}
	}
	return g, nil
}

func (g *itemFamilyGraph) root(id int64) (int64, error) {
	seen := map[int64]bool{}
	for {
		if !g.items[id] || seen[id] {
			return 0, ErrMatchFamilyInvalid
		}
		seen[id] = true
		parent, ok := g.parents[id]
		if !ok {
			return id, nil
		}
		id = parent
	}
}

func (g *itemFamilyGraph) descendants(id int64) []int64 {
	queue := []int64{id}
	seen := map[int64]bool{}
	ids := []int64{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current] || !g.items[current] {
			continue
		}
		seen[current] = true
		ids = append(ids, current)
		queue = append(queue, g.children[current]...)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

type familyFolder struct {
	Folder   string
	Metadata model.MatchFolderMetadata
}
type familyFolders map[string]familyFolder

func familyFolderKey(folder string) string {
	if normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize(); err == nil {
		return MatchFolderKey(normalized.Values[0])
	}
	return MatchFolderKey(folder)
}

func readFamilyFolders(db *gorm.DB, itemID int64) (familyFolders, error) {
	folders := familyFolders{}
	if !db.Migrator().HasTable("items_match") {
		return folders, nil
	}
	counts, modified := "NULL", "NULL"
	if db.Migrator().HasColumn("items_match", "files_inside") {
		counts = "files_inside"
	}
	if db.Migrator().HasColumn("items_match", "folder_modified_at") {
		modified = "folder_modified_at"
	}
	var rows []struct {
		Folder      *string
		FilesInside *int64
		ModifiedAt  *string
	}
	if err := db.Table("items_match").Select("folder,"+counts+" AS files_inside,"+modified+" AS modified_at").Where("item_id=?", itemID).Order("rowid").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Folder == nil || MatchFolderKey(*row.Folder) == "" {
			continue
		}
		key := familyFolderKey(*row.Folder)
		if _, found := folders[key]; found {
			continue
		}
		folder := *row.Folder
		if normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize(); err == nil {
			folder = normalized.Values[0]
		}
		folders[key] = familyFolder{folder, model.MatchFolderMetadata{FilesInside: row.FilesInside, ModifiedAt: row.ModifiedAt}}
	}
	return folders, nil
}

// Legacy duplicate rows retain their identities. Invalid legacy rows stay
// manageable through their existing row-level deletion API.
func writeFamilyFolders(db *gorm.DB, ids []int64, folders familyFolders) error {
	if len(ids) == 0 {
		return nil
	}
	if len(folders) > 0 || db.Migrator().HasTable("items_match") {
		if err := ensureItemsMatchTable(db); err != nil {
			return err
		}
		keys := make([]string, 0, len(folders))
		for key := range folders {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, itemID := range ids {
			var rows []struct {
				ID     int64
				Folder *string
			}
			if err := db.Table("items_match").Select("rowid AS id,folder").Where("item_id=?", itemID).Order("rowid").Scan(&rows).Error; err != nil {
				return err
			}
			found := map[string]bool{}
			for _, row := range rows {
				if row.Folder == nil || MatchFolderKey(*row.Folder) == "" {
					continue
				}
				key := familyFolderKey(*row.Folder)
				folder, retained := folders[key]
				if !retained {
					if err := db.Exec("DELETE FROM items_match WHERE rowid=?", row.ID).Error; err != nil {
						return err
					}
					continue
				}
				fields := folder.Metadata.Fields()
				fields["folder"] = folder.Folder
				if err := db.Table("items_match").Where("rowid=?", row.ID).Updates(fields).Error; err != nil {
					return err
				}
				found[key] = true
			}
			for _, key := range keys {
				if found[key] {
					continue
				}
				folder := folders[key]
				fields := folder.Metadata.Fields()
				fields["item_id"], fields["folder"] = itemID, folder.Folder
				if err := db.Table("items_match").Create(fields).Error; err != nil {
					return err
				}
			}
		}
	}
	return db.Table("items").Where("id IN ?", ids).Update("updated_at", time.Now().Format("2006-01-02 15:04:05")).Error
}

func syncFamilyFolders(db *gorm.DB, g *itemFamilyGraph, itemID int64, folders familyFolders) error {
	root, err := g.root(itemID)
	if err != nil {
		return err
	}
	return writeFamilyFolders(db, g.descendants(root), folders)
}

func syncItemFolders(db *gorm.DB, itemID int64) error {
	g, err := loadItemFamilyGraph(db)
	if err != nil {
		return err
	}
	folders, err := readFamilyFolders(db, itemID)
	if err != nil {
		return err
	}
	return syncFamilyFolders(db, g, itemID, folders)
}

// Capture primary folder sets before changing references. After splitting a
// tree, each new primary inherits its former primary's snapshot.
type referenceFamilySnapshot map[int64]familyFolders

func captureReferenceFamilies(db *gorm.DB, itemIDs ...int64) (referenceFamilySnapshot, error) {
	g, err := loadItemFamilyGraph(db)
	if err != nil {
		return nil, err
	}
	snapshot := referenceFamilySnapshot{}
	cache := map[int64]familyFolders{}
	for _, itemID := range itemIDs {
		if !g.items[itemID] {
			continue
		}
		root, rootErr := g.root(itemID)
		if rootErr != nil {
			root = itemID
		}
		for _, id := range g.descendants(root) {
			source, err := g.root(id)
			if err != nil {
				source = id
			}
			folders, found := cache[source]
			if !found {
				folders, err = readFamilyFolders(db, source)
				if err != nil {
					return nil, err
				}
				cache[source] = folders
			}
			snapshot[id] = folders
		}
	}
	return snapshot, nil
}

func (snapshot referenceFamilySnapshot) sync(db *gorm.DB) error {
	g, err := loadItemFamilyGraph(db)
	if err != nil {
		return err
	}
	roots := map[int64]bool{}
	for id := range snapshot {
		if !g.items[id] {
			continue
		}
		root, err := g.root(id)
		if err != nil {
			return err
		}
		roots[root] = true
	}
	ids := make([]int64, 0, len(roots))
	for root := range roots {
		ids = append(ids, root)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, root := range ids {
		folders, found := snapshot[root]
		if !found {
			folders, err = readFamilyFolders(db, root)
			if err != nil {
				return err
			}
		}
		if err := writeFamilyFolders(db, g.descendants(root), folders); err != nil {
			return err
		}
	}
	return nil
}

// Batch writes derive their base from each selected item, before mutating any
// row. Different bases within one family cannot safely be combined.
type familyFolderBatch struct {
	graph   *itemFamilyGraph
	bases   map[int64]familyFolders
	changes map[int64]familyFolders
}

func newFamilyFolderBatch(db *gorm.DB) (*familyFolderBatch, error) {
	g, err := loadItemFamilyGraph(db)
	if err != nil {
		return nil, err
	}
	return &familyFolderBatch{g, map[int64]familyFolders{}, map[int64]familyFolders{}}, nil
}

func sameFamilyFolders(a, b familyFolders) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}

func (batch *familyFolderBatch) source(db *gorm.DB, itemID int64) (familyFolders, error) {
	root, err := batch.graph.root(itemID)
	if err != nil {
		return nil, err
	}
	folders, err := readFamilyFolders(db, itemID)
	if err != nil {
		return nil, err
	}
	if base, found := batch.bases[root]; found {
		if !sameFamilyFolders(base, folders) {
			return nil, ErrMatchFamilyConflict
		}
		return batch.changes[root], nil
	}
	batch.bases[root] = folders
	changes := familyFolders{}
	for key, folder := range folders {
		changes[key] = folder
	}
	batch.changes[root] = changes
	return changes, nil
}

func (batch *familyFolderBatch) sync(db *gorm.DB) error {
	roots := make([]int64, 0, len(batch.changes))
	for root := range batch.changes {
		roots = append(roots, root)
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i] < roots[j] })
	for _, root := range roots {
		if err := writeFamilyFolders(db, batch.graph.descendants(root), batch.changes[root]); err != nil {
			return err
		}
	}
	return nil
}
