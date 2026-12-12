package service

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"lsdb-go/backend/internal/repository"
)

var ErrInvalidMatchedVideoPath = errors.New("invalid matched video path")

type VideoFile struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type MatchedVideoService struct {
	items  *repository.ItemRepository
	config *ConfigService
}

func NewMatchedVideoService(items *repository.ItemRepository, config *ConfigService) *MatchedVideoService {
	return &MatchedVideoService{items: items, config: config}
}

// List scans only this item's matched folders, never the entire configured root.
// Reading config on each request lets external DB edits take effect immediately.
func (s *MatchedVideoService) List(itemID int64) ([]VideoFile, error) {
	folders, err := s.items.MatchFolders(itemID)
	if err != nil {
		return nil, err
	}
	return s.listForFolders(itemID, folders)
}

func (s *MatchedVideoService) listForFolders(itemID int64, folders []string) ([]VideoFile, error) {
	videos := []VideoFile{}
	if len(folders) == 0 {
		return videos, nil
	}
	roots, err := s.config.ItemsMatchPaths()
	if err != nil {
		return nil, err
	}
	sort.Slice(folders, func(i, j int) bool { return videoNameLess(folders[i], folders[j]) })
	seen := map[string]bool{}
	for rootIndex, root := range roots {
		for _, folder := range folders {
			rootReal, folderReal, err := matchedVideoFolder(root, folder)
			if err != nil {
				continue
			}
			type candidate struct{ name, path string }
			files := []candidate{}
			// WalkDir does not follow directory symlinks. File symlinks are
			// accepted only when their target stays in this matched folder.
			_ = filepath.WalkDir(folderReal, func(path string, entry fs.DirEntry, walkErr error) error {
				if walkErr != nil || entry.IsDir() || mediaFileType(entry.Name()) != "video" {
					return nil
				}
				real, err := matchedVideoFile(rootReal, folderReal, path)
				if err != nil {
					return nil
				}
				rel, err := filepath.Rel(folderReal, path)
				if err == nil {
					files = append(files, candidate{filepath.ToSlash(rel), real})
				}
				return nil
			})
			sort.Slice(files, func(i, j int) bool { return videoNameLess(files[i].name, files[j].name) })
			for _, file := range files {
				key := file.path
				if runtime.GOOS == "windows" {
					key = strings.ToLower(key)
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				query := url.Values{
					"itemId":   {strconv.FormatInt(itemID, 10)},
					"root":     {strconv.Itoa(rootIndex)},
					"folder":   {folder},
					"filename": {file.name},
				}
				videos = append(videos, VideoFile{
					Name: strings.ReplaceAll(folder, "\\", "/") + "/" + file.name,
					URL:  "/api/matched-video?" + query.Encode(),
				})
			}
		}
	}
	return videos, nil
}

// Resolve revalidates the current config and association for every playback
// request. URLs grant no access to arbitrary roots or unrelated item folders.
func (s *MatchedVideoService) Resolve(itemID int64, rootIndex int, folder, filename string) (string, error) {
	if itemID <= 0 || rootIndex < 0 || !safeVideoRelativePath(folder) ||
		!safeVideoRelativePath(filename) || mediaFileType(filename) != "video" {
		return "", ErrInvalidMatchedVideoPath
	}
	folders, err := s.items.MatchFolders(itemID)
	if err != nil {
		return "", err
	}
	matched := false
	for _, candidate := range folders {
		if candidate == folder {
			matched = true
			break
		}
	}
	if !matched {
		return "", os.ErrNotExist
	}
	roots, err := s.config.ItemsMatchPaths()
	if err != nil {
		return "", err
	}
	if rootIndex >= len(roots) {
		return "", os.ErrNotExist
	}
	rootReal, folderReal, err := matchedVideoFolder(roots[rootIndex], folder)
	if err != nil {
		return "", err
	}
	return matchedVideoFile(rootReal, folderReal, filepath.Join(folderReal, filepath.FromSlash(strings.ReplaceAll(filename, "\\", "/"))))
}

func safeVideoRelativePath(path string) bool {
	path = strings.ReplaceAll(path, "\\", "/")
	return path != "" && path != "." && !strings.ContainsAny(path, ":\x00") &&
		!strings.HasPrefix(path, "/") && !hasParentSegment(path) && filepath.Clean(path) != "."
}

func matchedVideoFolder(root, folder string) (string, string, error) {
	if strings.TrimSpace(root) == "" || !safeVideoRelativePath(folder) {
		return "", "", ErrInvalidMatchedVideoPath
	}
	rootAbs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return "", "", err
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", "", err
	}
	rootInfo, err := os.Stat(rootReal)
	if err != nil {
		return "", "", err
	}
	if !rootInfo.IsDir() {
		return "", "", os.ErrNotExist
	}
	folderReal, err := filepath.EvalSymlinks(filepath.Join(rootReal, filepath.FromSlash(strings.ReplaceAll(folder, "\\", "/"))))
	if err != nil {
		return "", "", err
	}
	if !videoPathWithin(rootReal, folderReal) || folderReal == rootReal {
		return "", "", ErrInvalidMatchedVideoPath
	}
	info, err := os.Stat(folderReal)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", os.ErrNotExist
	}
	return rootReal, folderReal, nil
}

func matchedVideoFile(rootReal, folderReal, path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !videoPathWithin(rootReal, real) || !videoPathWithin(folderReal, real) {
		return "", ErrInvalidMatchedVideoPath
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", os.ErrNotExist
	}
	return real, nil
}

func videoPathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && !filepath.IsAbs(rel) && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func videoNameLess(a, b string) bool {
	lowerA, lowerB := strings.ToLower(a), strings.ToLower(b)
	if lowerA == lowerB {
		return a < b
	}
	return lowerA < lowerB
}
