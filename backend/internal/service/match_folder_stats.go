package service

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"lsdb-go/backend/internal/model"
)

type MatchFolderStats struct {
	model.MatchFolderMetadata
	Folder      string             `json:"folder"`
	Sources     []string           `json:"sources"`
	Warnings    []MatchScanWarning `json:"warnings"`
	directories []matchFolderSource
}

type matchFolderSource struct{ Root, Folder string }

func matchDiskPathKey(path string) string {
	key := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key
}

// Each operation shares this collector for preview, scan and persisted metadata.
// Missing roots are ignored when another source is readable; an incomplete walk
// invalidates the whole snapshot so a partial count never overwrites old data.
func collectMatchFolderStats(ctx context.Context, roots []string, folder string) (MatchFolderStats, error) {
	sources := make([]matchFolderSource, 0, len(roots))
	for _, root := range roots {
		sources = append(sources, matchFolderSource{Root: root})
	}
	return collectMatchFolderSources(ctx, sources, folder, false)
}

// Scans supply only discovered sources, while previews and saves resolve all roots.
func collectMatchFolderSources(ctx context.Context, sources []matchFolderSource, folder string, discover bool) (MatchFolderStats, error) {
	result := MatchFolderStats{Folder: folder, Sources: []string{}, Warnings: []MatchScanWarning{}}
	normalized, err := (model.MatchFoldersField{Present: true, Values: []string{folder}}).Normalize()
	if err != nil {
		return result, err
	}
	result.Folder = normalized.Values[0]
	if err := ctx.Err(); err != nil {
		return result, err
	}
	seenFolders, files := map[string]bool{}, map[string]bool{}
	var latest time.Time
	incomplete := false
	for _, source := range sources {
		root, sourceFolder := source.Root, source.Folder
		if sourceFolder == "" {
			sourceFolder = result.Folder
		}
		if strings.TrimSpace(root) == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		_, directory, err := matchedVideoFolder(root, sourceFolder)
		if err != nil {
			if !os.IsNotExist(err) {
				result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, sourceFolder), Message: "unavailable"})
				incomplete = true
			}
			continue
		}
		key := matchDiskPathKey(directory)
		if seenFolders[key] {
			continue
		}
		seenFolders[key] = true
		err = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return walkErr
			}
			if discover && entry.IsDir() {
				relative, err := filepath.Rel(directory, path)
				if err != nil {
					return err
				}
				result.directories = append(result.directories, matchFolderSource{Root: root, Folder: filepath.ToSlash(filepath.Join(sourceFolder, relative))})
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				files[matchDiskPathKey(path)] = true
			}
			return nil
		})
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		var info os.FileInfo
		if err == nil {
			info, err = os.Stat(directory)
		}
		if err != nil || !info.IsDir() {
			result.Warnings = append(result.Warnings, MatchScanWarning{Path: filepath.Join(root, sourceFolder), Message: "unavailable"})
			incomplete = true
			continue
		}
		result.Sources = append(result.Sources, root)
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	if len(result.Sources) == 0 && len(result.Warnings) == 0 {
		result.Warnings = append(result.Warnings, MatchScanWarning{Path: result.Folder, Message: "unavailable"})
	}
	if len(result.Sources) > 0 && !incomplete {
		count, modifiedAt := int64(len(files)), latest.UTC().Format(time.RFC3339Nano)
		result.FilesInside, result.ModifiedAt = &count, &modifiedAt
	}
	return result, nil
}

func (s *ItemMatchService) FolderStats(ctx context.Context, folder string) (MatchFolderStats, error) {
	roots, err := s.config.ItemsMatchPaths()
	if err != nil {
		return MatchFolderStats{}, err
	}
	return collectMatchFolderStats(ctx, roots, folder)
}

func (s *ItemService) prepareMatchFolderStats(req *model.ItemWrite) error {
	var err error
	req.MatchFolders, err = req.MatchFolders.Normalize()
	if err != nil || !req.MatchFolders.Present || len(req.MatchFolders.Values) == 0 {
		return err
	}
	roots, err := s.videos.config.ItemsMatchPaths()
	if err != nil {
		return err
	}
	req.MatchFolderStats = map[string]model.MatchFolderMetadata{}
	for _, folder := range req.MatchFolders.Values {
		stats, err := collectMatchFolderStats(context.Background(), roots, folder)
		if err != nil {
			return err
		}
		req.MatchFolderStats[folder] = stats.MatchFolderMetadata
	}
	return nil
}
