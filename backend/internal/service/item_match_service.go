package service

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

var ErrInvalidMatchRequest = errors.New("invalid match request")
var ErrMatchChanged = repository.ErrMatchChanged
var ErrMatchConflict = repository.ErrMatchConflict
var ErrMatchItemNotFound = repository.ErrMatchItemNotFound
var ErrMatchFolderUnavailable = errors.New("matched folder is unavailable")

type ScannedMatchFolder struct {
	Folder     string           `json:"folder"`
	Sources    []string         `json:"sources"`
	Candidates []MatchCandidate `json:"candidates"`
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
	items, err := s.matches.Items()
	if err != nil {
		return result, err
	}
	matcher := newItemMatcher(items)
	indices := map[string]int{}
	skipped := map[string]bool{}
	seenRoots := map[string]bool{}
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
				continue
			}
			if _, _, err := matchedVideoFolder(absolute, folder); err != nil {
				log.Printf("match scan: folder unavailable: %v", err)
				result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, folder), Message: "unavailable"})
				continue
			}
			if index, ok := indices[key]; ok {
				result.Folders[index].Sources = append(result.Folders[index].Sources, root)
				continue
			}
			indices[key] = len(result.Folders)
			result.Folders = append(result.Folders, ScannedMatchFolder{Folder: folder, Sources: []string{root}, Candidates: matcher.Candidates(folder)})
		}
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
	return s.matches.Import(pairs, func(pair repository.MatchPair, item repository.MatchItem) bool {
		if ctx.Err() != nil {
			return false
		}
		available := false
		for _, root := range paths {
			if _, _, err := matchedVideoFolder(root, pair.Folder); err == nil {
				available = true
				break
			}
		}
		if !available {
			return false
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
	return s.matches.Update(id, itemID, normalized.Values[0], original)
}
func (s *ItemMatchService) Delete(id int64, original repository.MatchSnapshot) error {
	if id <= 0 {
		return ErrInvalidMatchRequest
	}
	return s.matches.Delete(id, original)
}
