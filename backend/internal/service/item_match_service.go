package service

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

var ErrInvalidMatchRequest = errors.New("invalid match request")
var ErrMatchChanged = repository.ErrMatchChanged
var ErrMatchConflict = repository.ErrMatchConflict
var ErrMatchItemNotFound = repository.ErrMatchItemNotFound
var ErrMatchFamilyInvalid = repository.ErrMatchFamilyInvalid
var ErrMatchFamilyConflict = repository.ErrMatchFamilyConflict
var ErrMatchFolderUnavailable = errors.New("matched folder is unavailable")

type ScannedMatchFolder struct {
	Folder      string           `json:"folder"`
	Sources     []string         `json:"sources"`
	ModifiedAt  time.Time        `json:"modifiedAt"`
	FilesInside int64            `json:"filesInside"`
	Candidates  []MatchCandidate `json:"candidates"`
}
type MatchScanWarning struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}
type MatchScanResult struct {
	Folders  []ScannedMatchFolder `json:"folders"`
	Warnings []MatchScanWarning   `json:"warnings"`
	Skipped  int                  `json:"skipped"`
}
type ItemMatchService struct {
	matches  *repository.ItemMatchRepository
	config   *ConfigService
	commands *CommandService
}

func NewItemMatchService(matches *repository.ItemMatchRepository, config *ConfigService, commands *CommandService) *ItemMatchService {
	return &ItemMatchService{matches: matches, config: config, commands: commands}
}

func (s *ItemMatchService) OpenFolder(ctx context.Context, folder string) (string, error) {
	normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize()
	if err != nil {
		return "", err
	}
	paths, err := s.config.ItemsMatchPaths()
	if err != nil {
		return "", err
	}
	for _, root := range paths {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_, directory, err := matchedVideoFolder(root, normalized.Values[0])
		if err != nil {
			continue
		}
		if _, err := s.commands.openMatchedDirectory(directory); err != nil {
			return "", err
		}
		return directory, nil
	}
	return "", ErrMatchFolderUnavailable
}

func (s *ItemMatchService) Scan(ctx context.Context) (MatchScanResult, error) {
	result := MatchScanResult{Folders: []ScannedMatchFolder{}, Warnings: []MatchScanWarning{}}
	paths, err := s.config.ItemsMatchPaths()
	if err != nil {
		return result, err
	}
	existing, err := s.matches.FolderKeys()
	if err != nil {
		return result, err
	}
	refs, err := s.matches.FolderRefs()
	if err != nil {
		return result, err
	}
	items, err := s.matches.Items()
	if err != nil {
		return result, err
	}
	matchItems := make([]repository.MatchItem, len(items))
	summaries := make(map[int64]repository.ReferenceItem, len(items))
	for i := range items {
		populateItemSummaryTags(&items[i])
		matchItems[i] = items[i].MatchItem
		summaries[items[i].ID] = items[i]
	}
	matcher := newItemMatcher(matchItems)
	indices := map[string]int{}
	skipped := map[string]bool{}
	seenRoots := map[string]bool{}
	topSources := map[string][]matchFolderSource{}
	topNames := map[string]string{}
	topOrder := []string{}
	for _, root := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		absolute, err := filepath.Abs(root)
		if err != nil {
			result.Warnings = append(result.Warnings, MatchScanWarning{root, "unavailable"})
			continue
		}
		rootKey := strings.ToLower(filepath.Clean(absolute))
		if seenRoots[rootKey] {
			continue
		}
		seenRoots[rootKey] = true
		entries, err := os.ReadDir(absolute)
		if err != nil {
			result.Warnings = append(result.Warnings, MatchScanWarning{root, "unavailable"})
			continue
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if !entry.IsDir() {
				continue
			}
			folder := entry.Name()
			key := repository.MatchFolderKey(folder)
			if existing[key] {
				skipped[key] = true
			}
			if _, _, err := matchedVideoFolder(absolute, folder); err != nil {
				log.Printf("match scan: folder unavailable: %v", err)
				result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, folder), Message: "unavailable"})
				continue
			}
			if _, found := topSources[key]; !found {
				topOrder = append(topOrder, key)
				topNames[key] = folder
			}
			topSources[key] = append(topSources[key], matchFolderSource{Root: root, Folder: folder})
			if existing[key] {
				continue
			}
			if index, ok := indices[key]; ok {
				result.Folders[index].Sources = append(result.Folders[index].Sources, root)
				continue
			}
			indices[key] = len(result.Folders)
			candidates := matcher.Candidates(folder)
			for i := range candidates {
				item := summaries[candidates[i].ID]
				candidates[i].Subcategory = item.Subcategory
				candidates[i].Thumbnail = item.Thumbnail
				candidates[i].Tags = item.Tags
			}
			result.Folders = append(result.Folders, ScannedMatchFolder{Folder: folder, Sources: []string{root}, Candidates: candidates})
		}
	}
	cache := map[string]MatchFolderStats{}
	nestedSources := map[string][]matchFolderSource{}
	collect := func(folder string, sources []matchFolderSource, discover bool) (MatchFolderStats, error) {
		key := repository.MatchFolderKey(folder)
		if stats, ok := cache[key]; ok {
			return stats, nil
		}
		stats, err := collectMatchFolderSources(ctx, sources, folder, discover)
		if err != nil {
			if ctx.Err() != nil {
				return stats, ctx.Err()
			}
			stats.Warnings = append(stats.Warnings, MatchScanWarning{Path: folder, Message: "unavailable"})
		}
		cache[key] = stats
		result.Warnings = append(result.Warnings, stats.Warnings...)
		return stats, nil
	}
	for _, key := range topOrder {
		stats, err := collect(topNames[key], topSources[key], true)
		if err != nil {
			return result, err
		}
		if !stats.Valid() {
			continue
		}
		for _, directory := range stats.directories {
			directoryKey := repository.MatchFolderKey(directory.Folder)
			if existing[directoryKey] {
				nestedSources[directoryKey] = append(nestedSources[directoryKey], directory)
			}
		}
	}
	folders := make([]ScannedMatchFolder, 0, len(result.Folders))
	for _, folder := range result.Folders {
		stats := cache[repository.MatchFolderKey(folder.Folder)]
		if !stats.Valid() {
			continue
		}
		folder.FilesInside = *stats.FilesInside
		folder.ModifiedAt, err = time.Parse(time.RFC3339Nano, *stats.ModifiedAt)
		if err != nil {
			return result, err
		}
		folder.Sources = stats.Sources
		folders = append(folders, folder)
	}
	result.Folders = folders
	metadata := map[string]model.MatchFolderMetadata{}
	for _, ref := range refs {
		if ref.Folder == nil {
			continue
		}
		key := repository.MatchFolderKey(*ref.Folder)
		if _, found := cache[key]; !found && len(nestedSources[key]) == 0 {
			continue
		}
		stats, err := collect(*ref.Folder, nestedSources[key], false)
		if err != nil {
			return result, err
		}
		metadata[key] = stats.MatchFolderMetadata
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := s.matches.RefreshMetadata(ctx, refs, metadata); err != nil {
		return result, err
	}
	result.Skipped = len(skipped)
	sort.Slice(result.Folders, func(i, j int) bool { return videoNameLess(result.Folders[i].Folder, result.Folders[j].Folder) })
	return result, nil
}

func (s *ItemMatchService) Import(ctx context.Context, pairs []repository.MatchPair) (repository.MatchImportResult, error) {
	if len(pairs) == 0 {
		return repository.MatchImportResult{}, ErrInvalidMatchRequest
	}
	for i, pair := range pairs {
		normalized, err := (model.MatchFoldersField{Present: true, Values: []string{pair.Folder}}).Normalize()
		if err != nil {
			return repository.MatchImportResult{}, err
		}
		if pair.ItemID <= 0 || strings.Contains(normalized.Values[0], "/") {
			return repository.MatchImportResult{}, ErrInvalidMatchRequest
		}
		pairs[i].Folder = normalized.Values[0]
	}
	paths, err := s.config.ItemsMatchPaths()
	if err != nil {
		return repository.MatchImportResult{}, err
	}
	existing, err := s.matches.FolderKeys()
	if err != nil {
		return repository.MatchImportResult{}, err
	}
	metadata := map[string]model.MatchFolderMetadata{}
	for i := range pairs {
		key := repository.MatchFolderKey(pairs[i].Folder)
		if existing[key] {
			continue
		}
		stats, ok := metadata[key]
		if !ok {
			collected, err := collectMatchFolderStats(ctx, paths, pairs[i].Folder)
			if err != nil {
				return repository.MatchImportResult{}, err
			}
			if !collected.Valid() {
				return repository.MatchImportResult{}, ErrMatchChanged
			}
			stats = collected.MatchFolderMetadata
			metadata[key] = stats
		}
		pairs[i].Metadata = stats
	}
	if err := ctx.Err(); err != nil {
		return repository.MatchImportResult{}, err
	}
	return s.matches.Import(pairs, func(pair repository.MatchPair, item repository.MatchItem) bool {
		if ctx.Err() != nil {
			return false
		}
		if !pair.Metadata.Valid() {
			return false
		}
		if pair.Manual {
			return true
		}
		for _, candidate := range newItemMatcher([]repository.MatchItem{item}).Candidates(pair.Folder) {
			if candidate.ID == pair.ItemID {
				return true
			}
		}
		return false
	})
}

func (s *ItemMatchService) List(keyword string, page, pageSize int) (map[string]any, error) {
	list, total, err := s.matches.List(strings.TrimSpace(keyword), page, pageSize)
	for i := range list {
		populateItemSummaryTags(list[i].Item)
	}
	return map[string]any{"list": list, "total": total, "page": page, "pageSize": pageSize}, err
}
func (s *ItemMatchService) Update(id, itemID int64, folder string, original repository.MatchSnapshot) (repository.MatchRecord, error) {
	if id <= 0 || itemID <= 0 {
		return repository.MatchRecord{}, ErrInvalidMatchRequest
	}
	normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize()
	if err != nil {
		return repository.MatchRecord{}, err
	}
	stats, err := s.FolderStats(context.Background(), normalized.Values[0])
	if err != nil {
		return repository.MatchRecord{}, err
	}
	record, err := s.matches.Update(id, itemID, normalized.Values[0], original, stats.MatchFolderMetadata)
	populateItemSummaryTags(record.Item)
	return record, err
}
func (s *ItemMatchService) Delete(id int64, original repository.MatchSnapshot) error {
	if id <= 0 {
		return ErrInvalidMatchRequest
	}
	return s.matches.Delete(id, original)
}

func (s *ItemMatchService) DeleteBatch(records []repository.MatchDeleteRecord) (int, error) {
	if len(records) == 0 {
		return 0, ErrInvalidMatchRequest
	}
	seen := make(map[int64]bool, len(records))
	for _, record := range records {
		if record.ID <= 0 || seen[record.ID] {
			return 0, ErrInvalidMatchRequest
		}
		seen[record.ID] = true
	}
	if err := s.matches.DeleteBatch(records); err != nil {
		return 0, err
	}
	return len(records), nil
}
