package service

import (
	"context"
	"errors"
	"os"
	"path"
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
	skipped := map[string]bool{}
	seenRoots := map[string]bool{}
	sources := map[string][]matchFolderSource{}
	names := map[string]string{}
	order := []string{}
	hasVideo := map[string]bool{}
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
		rootKey := matchDiskPathKey(absolute)
		if seenRoots[rootKey] {
			continue
		}
		seenRoots[rootKey] = true
		entries, err := os.ReadDir(absolute)
		if err != nil {
			result.Warnings = append(result.Warnings, MatchScanWarning{root, "unavailable"})
			continue
		}
		var scanDirectory func(string) error
		scanDirectory = func(folder string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := repository.MatchFolderKey(folder)
			if existing[key] {
				skipped[key] = true
			}
			_, directory, err := matchedVideoFolder(absolute, folder)
			if err != nil {
				result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, folder), Message: "unavailable"})
				return nil
			}
			children, err := os.ReadDir(directory)
			if err != nil {
				result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, folder), Message: "unavailable"})
				return nil
			}
			if _, found := sources[key]; !found {
				order = append(order, key)
				names[key] = folder
			}
			sources[key] = append(sources[key], matchFolderSource{Root: root, Folder: folder})
			for _, child := range children {
				if err := ctx.Err(); err != nil {
					return err
				}
				if child.Type()&os.ModeSymlink != 0 {
					continue
				}
				if child.IsDir() {
					if err := scanDirectory(folder + "/" + child.Name()); err != nil {
						return err
					}
					continue
				}
				if mediaFileType(child.Name()) != "video" {
					continue
				}
				info, err := child.Info()
				if err != nil {
					result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, folder, child.Name()), Message: "unavailable"})
					continue
				}
				if info.Mode().IsRegular() {
					hasVideo[key] = true
				}
			}
			return nil
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if err := scanDirectory(entry.Name()); err != nil {
				return result, err
			}
		}
	}
	cache := map[string]MatchFolderStats{}
	collect := func(folder string) (MatchFolderStats, error) {
		key := repository.MatchFolderKey(folder)
		if stats, ok := cache[key]; ok {
			return stats, nil
		}
		stats, err := collectMatchFolderSources(ctx, sources[key], folder)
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
	for _, key := range order {
		if existing[key] || !hasVideo[key] {
			continue
		}
		folder := names[key]
		stats, err := collect(folder)
		if err != nil {
			return result, err
		}
		if !stats.Valid() {
			continue
		}
		modifiedAt, err := time.Parse(time.RFC3339Nano, *stats.ModifiedAt)
		if err != nil {
			return result, err
		}
		candidates := matcher.Candidates(path.Base(folder))
		for i := range candidates {
			item := summaries[candidates[i].ID]
			candidates[i].Subcategory = item.Subcategory
			candidates[i].Thumbnail = item.Thumbnail
			candidates[i].Tags = item.Tags
		}
		result.Folders = append(result.Folders, ScannedMatchFolder{
			Folder: folder, Sources: stats.Sources, ModifiedAt: modifiedAt,
			FilesInside: *stats.FilesInside, Candidates: candidates,
		})
	}
	metadata := map[string]model.MatchFolderMetadata{}
	for _, ref := range refs {
		if ref.Folder == nil {
			continue
		}
		key := repository.MatchFolderKey(*ref.Folder)
		if len(sources[key]) == 0 {
			continue
		}
		stats, err := collect(*ref.Folder)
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
		if pair.ItemID <= 0 {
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
		for _, candidate := range newItemMatcher([]repository.MatchItem{item}).Candidates(path.Base(pair.Folder)) {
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
